package integration

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestManagedWholesalePurchase(t *testing.T) { exerciseManagedDelivery(t, "WHOLESALE") }
func TestManagedDelivery(t *testing.T)          { exerciseManagedDelivery(t, "") }
func TestManagedWarrantyClaim(t *testing.T)     { exerciseManagedDelivery(t, "WARRANTY") }
func TestManagedReturnClaim(t *testing.T)       { exerciseManagedDelivery(t, "RETURN") }
func TestManagedSupplyRefund(t *testing.T)      { exerciseManagedDelivery(t, "REFUND") }
func exerciseManagedDelivery(t *testing.T, kind string) {
	wholesale := kind == "WHOLESALE"
	if wholesale {
		kind = ""
	}
	refund := kind == "REFUND"
	if refund {
		kind = "RETURN"
	}
	exerciseCommerce(t, func(t *testing.T, k *domaintest.Kit, seller, other, warehouse ids.ID, line domainkit.CommerceLine) {
		buyer := ids.New()
		g := domainkit.ManagedGrant{Command: ids.New(), Property: ids.New(), Actor: buyer, Manager: buyer, Approval: ids.New(), Action: domainkit.ManagedPurchase, Digest: strings.Repeat("c", 64), Terms: domainkit.ManagedTerms{SourceVersion: 1, Listing: line.Product, Revision: 1, Amount: 202, Tax: 2, Currency: "NGN", Deadline: time.Now().UTC().Add(10 * time.Minute), Variant: &line.Variant, Unit: "BAG", Quantity: "2"}}
		g.Assignment = g.Command
		const base = "/vendor-artisan/managed-supply"
		k.Owner.Reply = func(c domaintest.Call) (int, any) { return 200, g }
		expect := func(r domaintest.Response, want int) map[string]any {
			t.Helper()
			if r.Status != want {
				t.Fatalf("expected %d, received %d %s", want, r.Status, r.Raw)
			}
			if want >= 300 {
				return nil
			}
			return r.Data()
		}
		caller, org := platform.IndividualOwnerService, ids.New()
		if wholesale {
			caller = platform.BusinessOperationsService
		}
		source := func(method, path string, body any, want int) map[string]any {
			t.Helper()
			if wholesale && method == "GET" {
				path += "?organisation_id=" + org.String()
			}
			return expect(k.Service(caller, ids.ID{}, method, base+path, ids.New().String(), body), want)
		}
		dispatch := domainkit.ManagedDispatch{Source: "OWNER", Command: g.Command}
		expect(k.Service(platform.BusinessOperationsService, ids.ID{}, "POST", base, ids.New().String(), dispatch), 409)
		if wholesale {
			k.Business.Reply = func(c domaintest.Call) (int, any) {
				if c.Org != org || c.Path != domainkit.BusinessPrefix+"/managed-supply/"+g.Command.String() {
					t.Error("wrong corporate grant scope")
				}
				return 200, g
			}
			private := func(service platform.Service) domaintest.Response {
				return k.Service(service, ids.Nil, "GET", base+"/wholesale", ids.New().String(), nil)
			}
			expect(private(platform.IndividualOwnerService), 403)
			expect(private(platform.PropertyManagerService), 403)
			if len(expect(private(caller), 200)["items"].([]any)) != 0 {
				t.Fatal("retail listing in wholesale catalogue")
			}
			tag, e := k.RT.Pool.Exec(t.Context(), `UPDATE provider_role_applications a SET state='EVIDENCE_REQUIRED',details=jsonb_build_object('merchant_models',jsonb_build_array('WHOLESALE'))
 FROM provider_onboarding_flows f JOIN vendor_warehouses w ON w.workspace_id=f.workspace_id WHERE a.flow_id=f.id AND w.id=$1 AND a.role='VENDOR'`, warehouse)
			if e != nil || tag.RowsAffected() != 1 {
				t.Fatal("missing approved merchant", e)
			}
			terms := map[string]any{"product_version": 1, "expected_version": 0, "sku_id": line.Variant, "mode": "ALL_UNITS", "wholesale": true, "tiers": []any{map[string]int{"unit_price_minor": 100}}, "minimum_qty": "2"}
			book := expect(k.Actor(seller, "POST", "/vendor/products/"+line.Product.String()+"/prices", ids.New().String(), terms), 201)
			page := expect(private(caller), 200)["items"].([]any)
			if len(page) != 1 || page[0].(map[string]any)["wholesale_price_book_id"] != book["id"] || page[0].(map[string]any)["minimum_quantity"] != "2" {
				t.Fatal("wholesale price not discoverable")
			}
			pinned := ids.MustParse(book["id"].(string))
			g.Terms.WholesaleBook = &pinned
			expect(k.Service(platform.IndividualOwnerService, ids.Nil, "POST", base, ids.New().String(), dispatch), 409)
			dispatch.Source, dispatch.Organisation = "BUSINESS", &org
			wrong := ids.New()
			g.Terms.WholesaleBook = &wrong
			source("POST", "", dispatch, 409)
			g.Terms.WholesaleBook = nil
			source("POST", "", dispatch, 409)
			g.Terms.WholesaleBook = &pinned
			g.Terms.Quantity = "1"
			source("POST", "", dispatch, 422)
			g.Terms.Quantity = "2"
			g.Terms.Amount--
			source("POST", "", dispatch, 409)
			g.Terms.Amount++
		}
		initial := source("POST", "", dispatch, 201)["id"].(string)
		cancel := domainkit.SupplyDecision{Action: "CANCEL", ID: ids.New(), JobDecision: domainkit.JobDecision{Digest: g.Digest, Version: 1}}
		g.Decision = &cancel
		g.Terms.Listing = ids.New()
		source("POST", "/"+initial+"/decision", cancel, 409)
		g.Terms.Listing = line.Product
		source("POST", "/"+initial+"/decision", cancel, 200)
		source("POST", "/"+initial+"/decision", cancel, 409)
		g.Decision = nil
		g.Command, g.Approval = ids.New(), ids.New()
		g.Digest = strings.Repeat("a", 64)
		g.Assignment, dispatch.Command = g.Command, g.Command
		id := source("POST", "", dispatch, 201)["id"].(string)
		status := "/" + g.Command.String() + "/status"
		if source("GET", status, nil, 200)["state"] != "RESERVED" {
			t.Fatal("order not reserved")
		}
		var lot ids.ID
		if e := k.RT.Pool.QueryRow(t.Context(), "SELECT h.lot_id FROM managed_supply_requests s JOIN vendor_stock_reservations h ON s.reservation_id=h.id WHERE s.id=$1", id).Scan(&lot); e != nil {
			t.Fatal(e)
		}
		send := func(actor ids.ID, version int, quantity string, want int) {
			t.Helper()
			expect(k.Actor(actor, "POST", "/vendor/managed-supply/"+id+"/dispatch", ids.New().String(), map[string]any{"version": version, "reference": "TRACK-231", "quantity": quantity}), want)
		}
		send(other, 1, "1", 409)
		send(seller, 1, "3", 409)
		for part := 0; part < 2; part++ {
			version := part*2 + 1
			send(seller, version, "1", 200)
			send(seller, version, "1", 409)
			data := source("GET", status, nil, 200)
			digest := data["deliveries"].([]any)[0].(map[string]any)["digest"].(string)
			d := domainkit.SupplyDecision{Action: "ACCEPT", ID: ids.New(), JobDecision: domainkit.JobDecision{Digest: digest, Version: int64(version + 1)}}
			source("POST", "/"+id+"/decision", d, 409)
			g.Decision = &d
			source("POST", "/"+id+"/decision", d, 200)
			source("POST", "/"+id+"/decision", d, 409)
			g.Decision = nil
			if expect(k.Actor(seller, "GET", "/vendor/inventory/"+lot.String()+"/reconciliation", "", nil), 200)["balanced"] != true {
				t.Fatal("unbalanced inventory")
			}
		}
		if data := source("GET", status, nil, 200); data["state"] != "ACCEPTED" || len(data["deliveries"].([]any)) != 2 {
			t.Fatal(data)
		}
		session := ids.New()
		if _, e := k.RT.Pool.Exec(t.Context(), "INSERT INTO auth_sessions(id,account_id,created_at,last_refreshed_at,expires_at,provider_step_up_at) VALUES($1,$2,now(),now(),now()+interval '1 hour',now())", session, seller); e != nil {
			t.Fatal(e)
		}
		path := "/vendor/managed-supply/" + id + "/invoice"
		in := map[string]any{"version": 5}
		expect(k.Actor(seller, "POST", path, ids.New().String(), in), 403)
		invoice := expect(k.ActorSession(seller, session, "POST", path, ids.New().String(), in), 201)
		if wholesale && invoice["wholesale_price_book_id"] != g.Terms.WholesaleBook.String() {
			t.Fatal("invoice lost wholesale price authority")
		}
		if invoice["amount_minor"] != float64(202) || invoice["fee_minor"] != float64(4) || invoice["tax_minor"] != float64(2) {
			t.Fatal(invoice)
		}
		expect(k.ActorSession(seller, session, "POST", path, ids.New().String(), in), 409)
		if source("GET", status, nil, 200)["invoice"].(map[string]any)["digest"] != invoice["digest"] {
			t.Fatal("mismatched invoice readback")
		}
		if kind != "" {
			original := g
			receipt := source("GET", status, nil, 200)
			shipment := receipt["delivery_digest"].(string)
			originalID, err := ids.ParseV7(id)
			if err != nil {
				t.Fatal(err)
			}
			proof := domainkit.SupplyOrigin{Order: originalID, Assignment: original.Assignment, Digest: original.Digest}
			g.Action = domainkit.ManagedReturn
			g.Origin = &proof
			allocation := ids.New()
			if kind == "RETURN" {
				proof.ProtectedAllocation = &allocation
			}
			g.Terms = domainkit.ManagedTerms{SourceVersion: 1, Listing: line.Product, Revision: 6, Currency: "NGN", Deadline: time.Now().UTC().Add(10 * time.Minute), Original: &original.Command, Claim: kind, Scope: "Incorrect article supplied", Delivery: shipment}
			g.Command, g.Approval = ids.New(), ids.New()
			g.Assignment, dispatch.Command = g.Command, g.Command
			g.Digest = strings.Repeat("b", 64)
			g.Terms.Delivery = strings.Repeat("f", 64)
			source("POST", "", dispatch, 409)
			g.Terms.Delivery = shipment
			proof.Digest = strings.Repeat("e", 64)
			source("POST", "", dispatch, 409)
			proof.Digest = original.Digest
			g.Terms.Revision--
			source("POST", "", dispatch, 409)
			g.Terms.Revision++
			claim := source("POST", "", dispatch, 201)["id"].(string)
			source("POST", "", dispatch, 409)
			path := "/vendor/managed-supply/" + claim + "/claim"
			history := func(version int) domainkit.SupplyClaimEvent {
				t.Helper()
				v := source("GET", "/"+g.Command.String()+"/status", nil, 200)
				raw, _ := json.Marshal(v["claim_history"])
				var list []domainkit.SupplyClaimEvent
				if err := json.Unmarshal(raw, &list); err != nil || len(list) != version {
					t.Fatalf("history %s %v", raw, err)
				}
				prev := shipment
				for n, item := range list {
					if item.Request.String() != claim || item.Kind != kind || item.Version != int64(n+1) || item.Digest != item.ComputeDigest() || item.Previous != prev {
						t.Fatal("unbound claim evidence")
					}
					prev = item.Digest
				}
				return list[len(list)-1]
			}
			first := history(1)
			step := map[string]any{"action": "AUTHORIZE", "version": 1, "reason": "Inspection approved", "reference": "RMA-TEST-1", "digest": first.Digest}
			expect(k.Actor(seller, "POST", path, ids.New().String(), step), 403)
			otherSession := ids.New()
			if _, err := k.RT.Pool.Exec(t.Context(), "INSERT INTO auth_sessions(id,account_id,created_at,last_refreshed_at,expires_at,provider_step_up_at) VALUES($1,$2,now(),now(),now()+interval '1 hour',now())", otherSession, other); err != nil {
				t.Fatal(err)
			}
			expect(k.ActorSession(other, otherSession, "POST", path, ids.New().String(), step), 404)
			decide := func(want int) {
				t.Helper()
				expect(k.ActorSession(seller, session, "POST", path, ids.New().String(), step), want)
			}
			decide(200)
			decide(409)
			step["version"] = 2
			step["digest"] = history(2).Digest
			step["action"] = "ACCEPT"
			decide(409)
			step["action"] = "RECEIVED"
			if kind == "WARRANTY" {
				decide(409)
				step["action"] = "REPAIRED"
			}
			step["reference"] = "WORK-TEST-1"
			step["reason"] = "Physical remedy recorded"
			decide(200)
			offer := history(3)
			final := "CLAIM_CLOSED"
			d := domainkit.SupplyDecision{Action: "ACCEPT", ID: ids.New(), JobDecision: domainkit.JobDecision{Digest: offer.Digest, Version: 3}}
			if kind == "RETURN" {
				var waiting bool
				if err := k.RT.Pool.QueryRow(t.Context(), "SELECT reconcile_at IS NULL AND inspection IS NULL FROM managed_supply_returns WHERE return_id=$1", claim).Scan(&waiting); err != nil || !waiting {
					t.Fatal("financial remedy before receipt acknowledgement", err)
				}
			}
			if kind == "RETURN" && !refund {
				d.Action = "DISPUTE"
				d.Reason = "Return still outstanding"
				final = "CLAIM_DISPUTED"
			}
			decision := "/" + claim + "/decision"
			source("POST", decision, d, 409)
			g.Decision = &d
			d.Digest = first.Digest
			source("POST", decision, d, 409)
			d.Digest = offer.Digest
			source("POST", decision, d, 200)
			source("POST", decision, d, 409)
			if history(4).State != final {
				t.Fatal("source decision missing")
			}
			if v := source("GET", status, nil, 200); v["state"] != "ACCEPTED" || v["invoice"].(map[string]any)["digest"] != invoice["digest"] {
				t.Fatal("claim changed original invoice")
			}
			if refund {
				exerciseManagedSupplyRefund(t, k, claim, originalID, original.Command, allocation, line.Variant, invoice["digest"].(string), shipment)
				exerciseManagedPaymentOutcome(t, k, originalID, original.Command, allocation, seller, session)
			} else if kind == "RETURN" {
				var idle bool
				if err := k.RT.Pool.QueryRow(t.Context(), "SELECT reconcile_at IS NULL FROM managed_supply_returns WHERE return_id=$1", claim).Scan(&idle); err != nil || !idle {
					t.Fatal("disputed return requested money", err)
				}
			}
			if kind == "WARRANTY" {
				var discharged bool
				if err := k.RT.Pool.QueryRow(t.Context(), `SELECT EXISTS(SELECT FROM provider_before_supply_returns WHERE resource_id=$1 AND kind='MANAGED_SUPPLY')
 AND NOT EXISTS(SELECT FROM provider_open_commitments WHERE resource_id=$1 AND kind='MANAGED_SUPPLY')`, claim).Scan(&discharged); err != nil || !discharged {
					t.Fatal("closed warranty still prevents closure", err)
				}
			}
			if _, err := k.RT.Pool.Exec(t.Context(), "DELETE FROM managed_supply_claim_events WHERE request_id=$1", claim); err == nil {
				t.Fatal("claim evidence was mutable")
			}
			return
		}
		// Expiring the uncollected remainder must close only its own quantity.
		g.Command = ids.New()
		g.Assignment = g.Command
		g.Approval = ids.New()
		g.Digest = strings.Repeat("d", 64)
		g.Terms.Deadline = time.Now().UTC().Add(time.Minute)
		dispatch.Command = g.Command
		id = source("POST", "", dispatch, 201)["id"].(string)
		status = "/" + g.Command.String() + "/status"
		send(seller, 1, "1", 200)
		if e := k.RT.Pool.QueryRow(t.Context(), "UPDATE vendor_stock_reservations SET expires_at=now()-interval '1 second' WHERE id=(SELECT reservation_id FROM managed_supply_requests WHERE id=$1) RETURNING lot_id", id).Scan(&lot); e != nil {
			t.Fatal(e)
		}
		if e := k.App.Sweep(t.Context()); e != nil {
			t.Fatal(e)
		}
		if expect(k.Actor(seller, "GET", "/vendor/inventory/"+lot.String()+"/reconciliation", "", nil), 200)["balanced"] != true {
			t.Fatal("expired remainder double counted")
		}
		data := source("GET", status, nil, 200)
		if data["state"] != "DISPATCHED" {
			t.Fatal("unreviewed delivery lost on hold expiry")
		}
		digest := data["deliveries"].([]any)[0].(map[string]any)["digest"].(string)
		d := domainkit.SupplyDecision{Action: "ACCEPT", ID: ids.New(), JobDecision: domainkit.JobDecision{Digest: digest, Version: 2}}
		g.Decision = &d
		source("POST", "/"+id+"/decision", d, 200)
		if source("GET", status, nil, 200)["state"] != "EXPIRED" {
			t.Fatal("uncollected remainder remained available")
		}
	}, materialInvoiceDouble(t, wholesale))
}

func materialInvoiceDouble(t *testing.T, wholesale bool) http.Handler {
	identity, wallet, policy := ids.New(), ids.New(), ids.New()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.Header.Get("Authorization") == "" {
			t.Error("unsigned supplier payment")
		}
		var in map[string]any
		if e := json.NewDecoder(r.Body).Decode(&in); e != nil {
			t.Error(e)
		}
		var out any
		switch r.URL.Path {
		case "/internal/v1/financial-policies/resolve":
			rule := func(bearer string, rate int) []any {
				return []any{map[string]any{"component": "GOODS", "base": "COMPONENT_GROSS", "bearer": bearer, "rate": map[string]any{"bps": rate, "rounding": "DOWN"}}}
			}
			key, contract := "VENDOR_GOODS", "READY_STOCK"
			if wholesale {
				key, contract = "VENDOR_WHOLESALE", "WHOLESALE"
			}
			if in["policy_key"] != key || in["contract_type"] != contract {
				t.Error("wrong invoice policy")
			}
			out = map[string]any{"policy_id": policy, "policy_key": key, "version": "goods-test-v1", "active": true, "effective_from": time.Now().UTC().Add(-time.Hour), "currency": "NGN", "jurisdiction": "NG", "contract_type": contract, "product": "GOODS", "schedules": []string{"ONE_TIME"}, "component_taxes": rule("PAYER", 100), "component_fees": rule("BENEFICIARY", 200)}
		case "/internal/v1/wallets/ensure":
			if in["role"] != "VENDOR" {
				t.Error("wrong role")
			}
			out = map[string]any{"identity_id": identity, "wallet_id": wallet, "domain": "artisan", "state": "ACTIVE", "currency": "NGN", "legal_entity": "cosmicforge-ng"}
		case "/internal/v1/financial-attestations":
			out = map[string]any{"financial_identity_id": identity, "attestation_id": ids.New(), "verification_id": in["verification_id"], "state": "ATTESTED", "expires_at": time.Now().UTC().Add(48 * time.Hour)}
		case "/internal/v1/beneficiary-authorities":
			if in["max_minor"] != float64(196) || in["wallet_id"] != wallet.String() || in["business_ref"] != "property-supply:"+in["authority_id"].(string) {
				t.Error("incorrect vendor authority")
			}
			out = in
		default:
			t.Error(r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": out})
	})
}
