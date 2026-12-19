package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestCommercialInvoices(t *testing.T) {
	ctx := t.Context()
	var account atomic.Value
	var transfers atomic.Int32
	var held atomic.Int64
	order, wallet, line, payout, approval, destination := ids.New(), ids.New(), ids.New(), ids.New(), ids.New(), ids.New()
	payment := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		var data map[string]any
		switch r.URL.Path {
		case "/internal/v1/provider-wallets/" + order.String():
			data = map[string]any{"wallet_id": wallet, "authority_id": order, "account_id": account.Load(), "role": "VENDOR_COMPANY", "currency": "NGN", "state": "ACTIVE", "lines": []any{map[string]any{"line_id": line, "amount_minor": 960, "state": "AVAILABLE", "withheld_minor": held.Load(), "disputed_minor": 275, "refunded_minor": 50}}}
		case "/internal/v1/provider-withdrawals/" + order.String():
			var body map[string]any
			if e := json.NewDecoder(r.Body).Decode(&body); e != nil || body["wallet_id"] != wallet.String() || body["payout_account_id"] != destination.String() || body["approval_id"] != approval.String() || body["amount_minor"] != 500.0 || r.Header.Get("Idempotency-Key") != "provider-"+approval.String() {
				t.Errorf("payment payload %v %v", body, e)
			}
			transfers.Add(1)
			data = map[string]any{"payout_id": payout, "line_id": line, "amount_minor": 500, "currency": "NGN", "state": "UNKNOWN_OUTCOME", "recipient_ref": "private-bank-ref"}
		default:
			t.Errorf("unexpected outgoing request %s", r.URL.Path)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
	}))
	defer payment.Close()
	t.Setenv("PAYMENT_SERVICE_URL", payment.URL)
	k := domaintest.New(t, platform.ArtisanService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App { rt.Cfg.Loader = config.New(); return usecases.New(rt) })
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := k.RT.Pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	expect := func(r domaintest.Response, want int) map[string]any {
		t.Helper()
		if r.Status != want {
			t.Fatalf("expected %d, got %d: %s", want, r.Status, r.Raw)
		}
		return r.Data()
	}
	owner, employee, other := k.Account("company@example.test"), k.Account("member@example.test"), k.Account("other@example.test")
	exec("UPDATE domain_accounts SET email_verified_at=now() WHERE id<>$1", employee)
	session := ids.New()
	exec("INSERT INTO auth_sessions(id,account_id,created_at,last_refreshed_at,expires_at,provider_step_up_at) VALUES($1,$2,now(),now(),now()+interval '1 hour',now()-interval '11 minutes')", session, owner)
	roles := []string{"VENDOR", "ARTISAN"}
	draft := expect(k.Actor(owner, "POST", "/onboarding", ids.New().String(), map[string]any{"legal_type": "BUSINESS", "roles": roles}), 201)
	workspace := draft["workspace_id"].(string)

	legal, proof := ids.New(), ids.New()
	exec(`INSERT INTO provider_workspace_verification_cases(id,workspace_id,requirement_key,subject_id,opened_by,verification_id,evidence_media_ids)
 VALUES($1,$2,'BUSINESS_REGISTRATION',$2,$3,$4,ARRAY[$5]::uuid[])`, legal, workspace, owner, proof, ids.New())
	for _, name := range roles {
		role, c, v := ids.New(), ids.New(), ids.New()
		category := strings.ToLower(name) + "/test"
		exec("INSERT INTO provider_role_grants(id,workspace_id,role,state) VALUES($1,$2,$3,'ACTIVE')", role, workspace, name)
		exec(`INSERT INTO provider_category_verification_cases(id,workspace_id,application_flow_id,provider_role,category_key,opened_by,verification_id,evidence_media_ids)
 VALUES($1,$2,$3,$4,$5,$6,$7,ARRAY[$8]::uuid[])`, c, workspace, draft["id"], name, category, owner, v, ids.New())
		exec(`INSERT INTO provider_eligibility_reviews(category_case_id,legal_case_id,admin_case_id,legal_verification_id,category_verification_id,state,admin_version,expires_at)
 VALUES($1,$2,$3,$4,$5,'APPROVED',1,now()+interval '1 hour')`, c, legal, ids.New(), proof, v)
		exec("INSERT INTO provider_category_grants(role_id,workspace_id,role,category_key,state,category_case_id) VALUES($1,$2,$3,$4,'ACTIVE',$5)", role, workspace, name, category, c)
	}
	warehouse, elsewhere := ids.New(), ids.New()
	for _, id := range []ids.ID{warehouse, elsewhere} {
		exec("INSERT INTO vendor_warehouses(id,workspace_id,name,region,address) VALUES($1,$2,$3,'NG-LA','Test address')", id, workspace, id.String())
	}
	exec("INSERT INTO vendor_pickup_windows(id,warehouse_id,public_point,starts_at,ends_at,capacity,created_by) VALUES($1,$2,'Counter',now(),now()+interval '1 day',3,$3)", ids.New(), elsewhere, owner)
	manage := func(path string, body any) domaintest.Response {
		return k.ActorSession(owner, session, "POST", path, ids.New().String(), body)
	}

	get := func(path string) domaintest.Response { return k.Actor(owner, "GET", "/finance/"+path, "", nil) }
	create := func(source string, id ids.ID) domaintest.Response {
		return manage("/finance/invoices", map[string]any{"workspace_id": workspace, "source": source, "source_id": id, "due_at": time.Now().UTC().Add(-time.Hour)})
	}
	hold, quote := ids.New(), ids.New()
	exec(`INSERT INTO vendor_commerce_quotes(id,buyer_ref,checkout_ref,digest,snapshot,expires_at)
 VALUES($1,$2,$3,repeat('a',64),'{}',now()+interval '1 hour')`, quote, ids.New(), ids.New())
	exec("INSERT INTO vendor_checkout_holds(quote_id,id,state) VALUES($1,$2,'PAYMENT_PENDING')", quote, hold)
	exec(`INSERT INTO vendor_seller_orders(id,hold_id,workspace_id,acceptance_ref,terms_digest,policy_ref,policy_version,pickup,expires_at,state)
 VALUES($1,$2,$3,$4,repeat('b',64),$5,'1','{}',now()+interval '1 hour','PAYMENT_PENDING')`, order, hold, workspace, ids.New(), ids.New())
	exec(`INSERT INTO vendor_order_lines(id,order_id,sku_id,snapshot,tax_minor,fee_minor)
 VALUES($1,$2,$3,'{"subtotal_minor":1000,"discount_minor":100}',75,40)`, ids.New(), order, ids.New())
	exec(`INSERT INTO vendor_payment_operations(hold_id,quote_ref,terms_digest,amount_minor,expires_at,payment_state,reconcile_at)
 VALUES($1,$2,repeat('b',64),1075,now()+interval '1 hour','VERIFIED_FAILURE',NULL)`, hold, ids.New())
	expect(create("GOODS", ids.New()), 404)
	id := expect(create("GOODS", order), 201)["id"].(string)
	expect(create("GOODS", order), 409)
	path := "/finance/invoices/" + id
	expect(k.Actor(other, "GET", path, "", nil), 404)
	issue := map[string]any{"version": 1, "amount_minor": 1075}
	expect(manage(path+"/issue", issue), 403)
	exec("UPDATE auth_sessions SET provider_step_up_at=now() WHERE id=$1", session)
	outstanding := func(role string) []any {
		t.Helper()
		r := k.ActorSession(owner, session, "GET", "/"+role+"/customers?workspace_id="+workspace+"&source=INVOICE", "", nil)
		rows := expect(r, 200)["items"].([]any)
		for _, key := range []string{"buyer_ref", "payment_ref", "issuer", "acceptance_ref", "account_id", "intent_ref", "allocation_ref"} {
			if strings.Contains(string(r.Raw), key) {
				t.Fatal("exposed finance or buyer identity", key)
			}
		}
		return rows
	}
	if len(outstanding("vendor")) != 0 {
		t.Fatal("draft invoice visible")
	}
	expect(manage(path+"/issue", map[string]int{"version": 1, "amount_minor": 1000}), 409)
	expect(manage(path+"/issue", issue), 200)
	expect(manage(path+"/issue", issue), 409)
	for range 2 {
		if e := k.App.Sweep(ctx); e != nil {
			t.Fatal(e)
		}
	}
	var notices int
	if e := k.RT.Pool.QueryRow(ctx, `SELECT count(*) FROM outbox_events WHERE aggregate_id=$1 AND event_type='artisan.obligation.changed.v1'`, id).Scan(&notices); e != nil || notices != 1 {
		t.Fatalf("reminders %v %v", notices, e)
	}
	due := outstanding("vendor")
	if len(due) != 1 || len(outstanding("artisan")) != 0 {
		t.Fatal("incorrect receivable scope")
	}
	entry := due[0].(map[string]any)
	if entry["invoice_id"] != id || entry["transaction_id"] != order.String() || entry["outstanding_minor"] != 1075.0 || entry["state"] != "OVERDUE" {
		t.Fatal("incorrect invoice summary", entry)
	}
	result := expect(get("invoices/"+id), 200)
	if result["state"] != "OVERDUE" || result["outstanding_minor"] != 1075.0 || result["discount_minor"] != 100.0 || result["fee_minor"] != 40.0 {
		t.Fatal(result)
	}
	exec(`UPDATE vendor_payment_operations SET payment_state='VERIFIED_SUCCESS',intent_ref=$1 WHERE hold_id=$2`, ids.New(), hold)
	if v := expect(get("invoices/"+id), 200); v["verified_minor"] != 0.0 {
		t.Fatal("unallocated payment counted", v)
	}
	if len(outstanding("vendor")) != 1 {
		t.Fatal("unallocated payment closed receivable")
	}
	exec("UPDATE vendor_payment_operations SET allocation_ref=$1 WHERE hold_id=$2", ids.New(), hold)
	if v := expect(get("invoices/"+id), 200); v["state"] != "COLLECTED" || v["outstanding_minor"] != 0.0 {
		t.Fatal(v)
	}
	if len(outstanding("vendor")) != 0 {
		t.Fatal("paid invoice outstanding")
	}
	exec("INSERT INTO vendor_order_authorities(order_id,wallet_ref,verification_ref,attestation_ref,approved_by) VALUES($1,$2,$3,$4,$5)", order, wallet, proof, ids.New(), owner)
	read := "/finance/wallet-readback?workspace_id=" + workspace + "&authority_id="
	expect(k.Actor(owner, "GET", read+order.String(), "", nil), 403)
	expect(k.ActorSession(owner, session, "GET", read+ids.New().String(), "", nil), 404)
	account.Store(workspace)
	held.Store(274)
	expect(k.ActorSession(owner, session, "GET", read+order.String(), "", nil), 503)
	held.Store(275)
	statement := expect(k.ActorSession(owner, session, "GET", read+order.String(), "", nil), 200)
	current := statement["lines"].([]any)[0].(map[string]any)
	if current["withheld_minor"] != 275.0 || current["disputed_minor"] != 275.0 || current["refunded_minor"] != 50.0 {
		t.Fatal("payment amounts", current)
	}
	request := map[string]any{"workspace_id": workspace, "authority_id": order, "line_id": line, "approval_id": approval, "payout_account_id": destination, "amount_minor": 500}
	const payouts = "/finance/payout-requests"
	expect(k.Actor(owner, "POST", payouts, ids.New().String(), request), 403)
	account.Store(ids.New().String())
	expect(manage(payouts, request), 503)
	account.Store(workspace)
	request["line_id"] = ids.New()
	expect(manage(payouts, request), 409)
	request["line_id"] = line
	requestKey := ids.New().String()
	for range 2 {
		r := k.ActorSession(owner, session, "POST", payouts, requestKey, request)
		if v := expect(r, 200); v["state"] != "UNKNOWN_OUTCOME" || v["payout_id"] != payout.String() || strings.Contains(string(r.Raw), "private-bank-ref") {
			t.Fatal(v)
		}
	}
	if transfers.Load() != 1 {
		t.Fatalf("withdrawal count %d", transfers.Load())
	}
	credit := map[string]any{"version": 2, "reference": "CN-12", "reason": "Damaged packaging", "amount_minor": 125, "tax_minor": 76}
	expect(manage(path+"/credit-note", credit), 409)
	credit["tax_minor"] = 5
	results := make(chan domaintest.Response, 20)
	for range 20 {
		go func() { results <- manage(path+"/credit-note", credit) }()
	}
	won := 0
	for range 20 {
		r := <-results
		if r.Status == 200 {
			won++
		} else {
			expect(r, 409)
		}
	}
	if won != 1 {
		t.Fatalf("posted %d credits", won)
	}
	credit["version"] = 3
	credit["reference"] = "CN-13"
	credit["amount_minor"] = 951
	expect(manage(path+"/credit-note", credit), 409)
	if v := expect(get("invoices/"+id), 200); v["state"] != "REVIEW" || v["refunded_minor"] != 0.0 || v["credit_minor"] != 125.0 {
		t.Fatal("credit confused with refund", v)
	}
	register, shift, device, receipt := ids.New(), ids.New(), ids.New(), ids.New()
	exec("INSERT INTO vendor_pos_registers(id,warehouse_id,label,created_by) VALUES($1,$2,'Till 1',$3)", register, warehouse, owner)
	exec("INSERT INTO vendor_pos_shifts(id,register_id,cashier,device_id,opening_minor) VALUES($1,$2,$3,$4,0)", shift, register, owner, device)
	exec(`INSERT INTO vendor_pos_receipts(id,shift_id,register_id,device_id,local_id,digest,number,mode,occurred_at,amount_minor,currency,lines,discount_minor)
 VALUES($1,$2,$3,$4,$5,'d',1,'CASH',now(),1000,'NGN','[{"sku":"A"}]',0)`, receipt, shift, register, device, ids.New())
	pos := expect(create("POS", receipt), 201)["id"].(string)
	expect(manage("/finance/invoices/"+pos+"/issue", map[string]int{"version": 1, "amount_minor": 1000}), 200)
	if v := expect(get("invoices/"+pos), 200); v["cash_minor"] != 1000.0 || v["verified_minor"] != 0.0 || v["state"] != "CASH_RECORDED" {
		t.Fatal(v)
	}
	expense := map[string]any{"workspace_id": workspace, "invoice_id": pos, "role": "VENDOR", "category": "DELIVERY", "reference": "EXT-123", "detail": "Courier fee", "amount_minor": 250, "currency": "NGN", "occurred_at": time.Now().UTC(), "warehouse_id": elsewhere}
	expect(manage("/finance/expenses", expense), 409)
	expense["warehouse_id"] = warehouse
	expense["currency"] = "USD"
	expect(manage("/finance/expenses", expense), 400)
	expense["currency"] = "NGN"
	expect(manage("/finance/expenses", expense), 201)
	expect(manage("/finance/expenses", expense), 409)
	for _, view := range []string{"statements", "earnings", "invoices", "expenses"} {
		r := get(view + "?workspace_id=" + workspace + "&role=VENDOR&warehouse_id=" + warehouse.String())
		expect(r, 200)
		if len(r.Items()) != 1 {
			t.Fatalf("incorrect %s branch scope %s", view, r.Raw)
		}
	}
	if len(get("reconciliation?workspace_id="+workspace).Items()) != 1 {
		t.Fatal("missing reconciliation exception")
	}
	if len(get("statements?workspace_id="+workspace+"&role=ARTISAN").Items()) != 0 {
		t.Fatal("cross role exposure")
	}
	export := expect(manage("/finance/statement-exports", map[string]any{"workspace_id": workspace, "role": "VENDOR", "from": time.Now().UTC().Add(-time.Hour), "until": time.Now().UTC().Add(time.Hour)}), 201)["id"].(string)
	download := func() map[string]any {
		return expect(k.ActorSession(owner, session, "GET", "/finance/statement-exports/"+export, "", nil), 200)
	}
	if v := download(); v["state"] != "PENDING" {
		t.Fatal(v)
	}
	if e := k.App.Sweep(ctx); e != nil {
		t.Fatal(e)
	}
	if v := download(); len(v["documents"].([]any)) != 2 || len(v["expenses"].([]any)) != 1 {
		t.Fatal(v)
	}
	exec("UPDATE provider_statement_exports SET valid_until=now() WHERE id=$1", export)
	expect(k.ActorSession(owner, session, "GET", "/finance/statement-exports/"+export, "", nil), 404)
	expect(k.Actor(other, "GET", "/finance/invoices?workspace_id="+workspace, "", nil), 404)
}
