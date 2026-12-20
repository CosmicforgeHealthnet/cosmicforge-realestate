package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func TestElectronicPOS(t *testing.T) {
	var backing, review atomic.Value
	var approve atomic.Bool
	var reviews atomic.Int32
	wallet, identity := ids.New(), ids.New()
	finance := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == "GET" && strings.HasPrefix(r.URL.Path, "/internal/v1/pos-backing/") {
			_ = json.NewEncoder(w).Encode(map[string]any{"data": backing.Load()})
			return
		}
		if r.URL.Path == "/internal/v1/cases/by-source" {
			if !approve.Load() {
				_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]string{"state": "OPEN"}})
			} else {
				_ = json.NewEncoder(w).Encode(map[string]any{"data": review.Load()})
			}
			return
		}
		var b map[string]any
		if e := json.NewDecoder(r.Body).Decode(&b); e != nil {
			t.Error(e)
			return
		}
		switch r.URL.Path {
		case "/internal/v1/wallets/ensure":
			if b["role"] != "VENDOR" {
				t.Error("wrong earnings account")
			}
			b["state"], b["wallet_id"], b["identity_id"] = "ACTIVE", wallet, identity
		case "/internal/v1/financial-attestations":
			b["state"], b["expires_at"], b["attestation_id"] = "ATTESTED", time.Now().UTC().Add(24*time.Hour), ids.New()
		case "/internal/v1/beneficiary-authorities":
			if b["max_minor"] != 100.0 || b["business_ref"] != "pos:"+b["authority_id"].(string) || b["wallet_id"] != wallet.String() {
				t.Errorf("wrong authority %v", b)
			}
		case "/internal/v1/cases":
			if b["kind"] != "FINANCIAL_REMEDY" || b["amount_minor"] != 105.0 || b["currency"] != "NGN" {
				t.Errorf("wrong remedy %v", b)
			}
			reviews.Add(1)
			b["id"] = ids.New()
			b["state"], b["outcome"], b["source_service"], b["proposed_by"], b["decided_by"] = "DECIDED", "APPROVED", string(platform.ArtisanService), ids.New(), ids.New()
			review.Store(b)
		default:
			t.Errorf("unexpected operation %s", r.URL.Path)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": b})
	})
	admin := httptest.NewServer(finance)
	defer admin.Close()
	t.Setenv("ADMIN_SERVICE_URL", admin.URL)
	exerciseCommerce(t, func(t *testing.T, k *domaintest.Kit, owner, other, warehouse ids.ID, item domainkit.CommerceLine) {
		ctx := t.Context()
		exec := func(sql string, args ...any) {
			t.Helper()
			if _, e := k.RT.Pool.Exec(ctx, sql, args...); e != nil {
				t.Fatal(e)
			}
		}
		expect := func(r domaintest.Response, want int) map[string]any {
			t.Helper()
			if r.Status != want {
				t.Fatalf("expected %d, got %d: %s", want, r.Status, r.Raw)
			}
			return r.Data()
		}
		session, device, buyer := ids.New(), ids.New(), ids.New()
		exec("INSERT INTO auth_sessions(id,account_id,created_at,last_refreshed_at,expires_at,provider_step_up_at) VALUES($1,$2,now(),now(),now()+interval '1 hour',now())", session, owner)
		actor := k.Account("register@example.test")
		exec("UPDATE domain_accounts SET email_verified_at=now() WHERE id=$1", actor)
		exec(`INSERT INTO provider_staff(id,workspace_id,invited_by,invitee_email,permissions,warehouse_id,account_id,state,notification_recipient,accepted_at)
 SELECT $1,workspace_id,$2,'register@example.test',ARRAY['VENDOR_CASHIER'],id,$3,'ACTIVE',$4,now() FROM vendor_warehouses WHERE id=$5`, ids.New(), owner, actor, ids.New(), warehouse)
		const base = "/vendor/pos/"
		manager := func(path string, b any) domaintest.Response {
			return k.ActorSession(owner, session, "POST", base+path, ids.New().String(), b)
		}
		cash := func(path string, b any) domaintest.Response {
			return k.Actor(actor, "POST", base+path, ids.New().String(), b)
		}
		get := func(w ids.ID, path string) domaintest.Response { return k.Actor(w, "GET", base+path, "", nil) }
		register := expect(manager("registers", map[string]any{"warehouse_id": warehouse, "label": "Online"}), 201)["id"].(string)
		start := map[string]any{"register_id": register, "device_id": device, "opening_minor": 500}
		shift := expect(cash("shifts", start), 201)["id"].(string)
		closePath := "shifts/" + shift + "/close"
		count := map[string]int{"counted_minor": 500}
		var lot ids.ID
		if e := k.RT.Pool.QueryRow(ctx, "SELECT id FROM vendor_stock_lots WHERE sku_id=$1 AND batch='a'", item.Variant).Scan(&lot); e != nil {
			t.Fatal(e)
		}
		line := map[string]any{"lot_id": lot, "product_id": item.Product, "product_version": 1, "variant_id": item.Variant, "quantity": "1", "unit": "BAG", "subtotal_minor": 100}
		cart := map[string]any{"local_id": ids.New(), "device_id": device, "shift_id": shift, "currency": "NGN", "mode": "ELECTRONIC", "occurred_at": time.Now().UTC(), "lines": []any{line}, "amount_minor": 100}
		offer := map[string]any{"cart": cart, "buyer_ref": buyer}
		expect(cash("sync", cart), 400)
		if k.App.ActorAlias != platform.VendorArtisanAPIPrefix {
			t.Fatal("canonical Provider prefix missing")
		}
		saleKey := ids.New().String()
		c := expect(k.Actor(actor, "POST", base+"electronic", saleKey, offer), 201)
		replay := expect(k.ActorAliasSession(actor, ids.Nil, "POST", base+"electronic", saleKey, offer), 201)
		if !reflect.DeepEqual(c, replay) {
			t.Fatal("canonical sale replay lost the original charge")
		}
		id := ids.MustParse(c["payment_id"].(string))
		path := "electronic/" + id.String()
		receipt := "receipts/" + id.String()
		expect(get(other, path), 404)
		expect(get(owner, receipt), 404)
		expect(cash(closePath, count), 409)
		expect(cash("electronic", offer), 200)
		offer["buyer_ref"] = ids.New()
		expect(k.ActorAliasSession(actor, ids.Nil, "POST", base+"electronic", saleKey, offer), 409)
		expect(cash("electronic", offer), 409)
		offer["buyer_ref"] = buyer
		cart["mode"] = "CASH"
		expect(cash("sales", cart), 409)
		cart["local_id"] = ids.New()
		expect(cash("sales", cart), 409)
		var hold ids.ID
		if e := k.RT.Pool.QueryRow(ctx, "SELECT reservation_id FROM vendor_pos_charge_holds WHERE charge_id=$1", id).Scan(&hold); e != nil {
			t.Fatal(e)
		}
		expect(k.Actor(owner, "POST", "/vendor/reservations/"+hold.String()+"/release", ids.New().String(), nil), 404)
		buyerCall := func(who ids.ID, m string, b any) domaintest.Response {
			key := ""
			if m == "POST" {
				key = ids.New().String()
			}
			return k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: who}, m, "/vendor-artisan/pos-charges/"+id.String(), key, b)
		}
		expect(buyerCall(buyer, "GET", nil), 404)
		appr := map[string]any{"agreement_digest": c["agreement_digest"]}
		expect(cash(path+"/earnings", appr), 403)
		expect(manager(path+"/earnings", appr), 200)
		expect(buyerCall(ids.New(), "GET", nil), 404)
		expect(buyerCall(buyer, "GET", nil), 200)
		terms := strings.Repeat("a", 64)
		d := domainkit.POSBacking{Quote: id, Buyer: buyer, Agreement: c["agreement_digest"].(string), Terms: terms, Amount: 105, Goods: 100, Tax: 5, Fee: 3, Currency: "NGN", State: "READY"}
		backing.Store(d)
		in := domainkit.BookingConsent{Payment: id, Amount: 100, Terms: terms, Authorize: true}
		expect(buyerCall(buyer, "POST", in), 409)
		in.Amount = 105
		expect(buyerCall(buyer, "POST", in), 200)
		sweep := func() {
			t.Helper()
			exec("UPDATE vendor_pos_charges SET next_check=now() WHERE id=$1", id)
			if e := k.App.Sweep(ctx); e != nil {
				t.Fatal(e)
			}
		}
		stock := func(want int) {
			t.Helper()
			check := expect(k.Actor(owner, "GET", "/vendor/inventory/"+lot.String()+"/reconciliation", "", nil), 200)
			if check["balanced"] != true {
				t.Fatal(check)
			}
			var n int
			if e := k.RT.Pool.QueryRow(ctx, "SELECT on_hand::int FROM vendor_stock_lots WHERE id=$1", lot).Scan(&n); e != nil || n != want {
				t.Fatal(n, e)
			}
		}
		intent, alloc := ids.New(), ids.New()
		d.Intent, d.Allocation, d.State = &intent, &alloc, "VERIFIED_SUCCESS"
		backing.Store(d)
		sweep()
		stock(1)
		expect(get(owner, receipt), 404)
		d.Funded, d.Protected = true, true
		d.Lines = []domainkit.BookingLine{{ID: ids.New(), Amount: 97, Released: 25}}
		backing.Store(d)
		sweep()
		sweep()
		stock(0)
		r := expect(get(actor, receipt), 200)
		if r["included_tax_minor"] != 5.0 || r["mode"] != "ELECTRONIC" || r["amount_minor"] != 105.0 || r["number"] != 1.0 || r["payment_state"] != "SETTLED" {
			t.Fatal(r)
		}
		var cashMinor, verified, fee int
		if e := k.RT.Pool.QueryRow(ctx, `SELECT cash_minor,verified_minor,fee_minor FROM provider_commercial_sources WHERE source='POS' AND source_id=$1 AND payment_ref=$1 AND eligible`, id).Scan(&cashMinor, &verified, &fee); e != nil || cashMinor != 0 || verified != 105 || fee != 3 {
			t.Fatal(cashMinor, verified, fee, e)
		}
		if c := expect(cash(closePath, count), 200); c["state"] != "CLOSED" {
			t.Fatal(c)
		}
		invoice := func(path string, data any, status int) map[string]any {
			t.Helper()
			return expect(k.ActorSession(owner, session, "POST", "/finance/invoices"+path, ids.New().String(), data), status)
		}
		document := invoice("", map[string]any{"workspace_id": c["workspace_id"], "source": "POS", "source_id": id, "due_at": time.Now().UTC().Add(time.Hour)}, 201)["id"].(string)
		invoice("/"+document+"/issue", map[string]int{"version": 1, "amount_minor": 105}, 200)
		report := func() map[string]any {
			t.Helper()
			return expect(k.Actor(owner, "GET", "/dashboard?view=VENDOR&workspace_id="+c["workspace_id"].(string)+"&warehouse_id="+warehouse.String(), "", nil), 200)["metrics"].(map[string]any)
		}
		release := report()["releases"].(map[string]any)
		if release["released_minor"] != 25.0 || release["unreleased_minor"] != 72.0 || release["known_components"] != 1.0 || release["oldest_check"] == nil {
			t.Fatal("release mismatch", release)
		}
		issued := expect(k.Actor(owner, "GET", "/finance/invoices/"+document, "", nil), 200)
		if issued["release"].(map[string]any)["released_minor"] != 25.0 {
			t.Fatal("release missing from invoice", issued)
		}
		invoice("/"+document+"/credit-note", map[string]any{"version": 2, "reference": "REGISTER-CN", "reason": "Return of inspected goods", "amount_minor": 105, "tax_minor": 5}, 200)
		invoiceState := func(want string) {
			t.Helper()
			v := expect(k.Actor(owner, "GET", "/finance/invoices/"+document, "", nil), 200)
			if v["state"] != want {
				t.Fatal(v)
			}
		}
		invoiceState("REVIEW")
		next := expect(cash("shifts", start), 201)["id"].(string)
		adjustment := map[string]any{"amount_minor": 105, "reason": "Inspected returned item"}
		sale := "sales/" + id.String()
		expect(manager(sale+"/void", adjustment), 409)
		expect(cash(sale+"/return", adjustment), 403)
		returnKey := ids.New().String()
		refund := expect(k.ActorAliasSession(owner, session, "POST", base+sale+"/return", returnKey, adjustment), 202)
		replayReturn := func() {
			t.Helper()
			replayed := expect(k.ActorSession(owner, session, "POST", base+sale+"/return", returnKey, adjustment), 202)
			if !reflect.DeepEqual(refund, replayed) {
				t.Fatal("legacy return replay changed the original response")
			}
		}
		replayReturn()
		expect(manager(sale+"/return", adjustment), 409)
		sweep()
		sweep()
		if reviews.Load() != 1 {
			t.Fatalf("refund reviews: %d", reviews.Load())
		}
		stock(0)
		d.Refunded, d.Protected = 50, false
		backing.Store(d)
		sweep()
		stock(0)
		d.Refunded = 105
		backing.Store(d)
		sweep()
		stock(0)
		invoiceState("REVIEW")
		approve.Store(true)
		d.Refunded = 105
		backing.Store(d)
		sweep()
		sweep()
		stock(1)
		invoiceState("CREDITED")
		replayReturn()
		sweep()
		stock(1)
		var exact bool
		err := k.RT.Pool.QueryRow(ctx, `SELECT
			(SELECT count(*) FROM idempotency_records WHERE idempotency_key IN ($1,$2) AND status='COMPLETED')=2
			AND (SELECT count(*) FROM vendor_pos_charge_holds WHERE charge_id=$3)=1
			AND EXISTS(SELECT FROM vendor_pos_charges WHERE id=$3 AND intent_ref=$4 AND allocation_ref=$5
			    AND state='REFUNDED' AND refunded_minor=105 AND refund_action='RETURN')`,
			saleKey, returnKey, id, intent, alloc).Scan(&exact)
		if err != nil || !exact || reviews.Load() != 1 {
			t.Fatal("cross-prefix replay duplicated or changed register settlement", err)
		}
		r = expect(get(owner, receipt), 200)
		if r["state"] != "RETURN" || r["payment_state"] != "REFUNDED" || r["refunded_minor"] != 105.0 {
			t.Fatal(r)
		}
		// A later reversal leaves the already returned kit in stock and the
		// credit document intact, but reopens invoice reconciliation.
		d.Reversed = true
		d.Refunded = 0
		backing.Store(d)
		sweep()
		sweep()
		invoiceState("REVIEW")
		stock(1)
		balance := expect(k.Actor(owner, "GET", "/finance/invoices/"+document, "", nil), 200)
		if balance["release"] != nil || balance["verified_minor"] != 0.0 || balance["source_state"] != "PAYMENT_REVERSED" {
			t.Fatal("reversal not reflected on invoice", balance)
		}
		metrics := report()
		money := metrics["financial"].(map[string]any)
		if money["verified_minor"] != 0.0 || money["gross_minor"] != 0.0 || money["reversed_components"] != 1.0 || money["payment_reviews"] != 1.0 || metrics["releases"].(map[string]any)["released_minor"] != nil {
			t.Fatal("stale register balance", metrics)
		}
		cart["mode"], cart["shift_id"], cart["local_id"], cart["occurred_at"] = "ELECTRONIC", next, ids.New(), time.Now().UTC()
		expired := expect(cash("electronic", offer), 201)["payment_id"].(string)
		exec("UPDATE vendor_pos_charges SET expires_at=now()-interval '1 minute' WHERE id=$1", expired)
		exec("UPDATE vendor_stock_reservations SET expires_at=now()-interval '1 minute' WHERE id IN (SELECT reservation_id FROM vendor_pos_charge_holds WHERE charge_id=$1)", expired)
		if e := k.App.Sweep(ctx); e != nil {
			t.Fatal(e)
		}
		if x := expect(get(owner, "electronic/"+expired), 200); x["state"] != "EXPIRED" {
			t.Fatal(x)
		}
		stock(1)
		cart["local_id"] = ids.New()
		pending := expect(cash("electronic", offer), 201)
		failed := pending["payment_id"].(string)
		expect(manager("electronic/"+failed+"/earnings", map[string]any{"agreement_digest": pending["agreement_digest"]}), 200)
		id = ids.MustParse(failed)
		d = domainkit.POSBacking{Quote: id, Buyer: buyer, Agreement: pending["agreement_digest"].(string), Terms: terms, Amount: 105, Goods: 100, Tax: 5, Fee: 3, Currency: "NGN", State: "READY"}
		backing.Store(d)
		in.Payment = id
		expect(buyerCall(buyer, "POST", in), 200)
		d.State = "UNKNOWN_OUTCOME"
		failedIntent := ids.New()
		d.Intent = &failedIntent
		backing.Store(d)
		sweep()
		expect(cash("shifts/"+next+"/close", count), 409)
		d.State = "VERIFIED_FAILURE"
		backing.Store(d)
		sweep()
		expect(get(owner, "receipts/"+failed), 404)
		stock(1)
		if c := expect(cash("shifts/"+next+"/close", count), 200); c["state"] != "CLOSED" {
			t.Fatal(c)
		}
	}, finance)
}
