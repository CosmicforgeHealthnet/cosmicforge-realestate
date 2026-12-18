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

func TestManagedDelivery(t *testing.T)      { exerciseManagedDelivery(t, "") }
func TestManagedWarrantyClaim(t *testing.T) { exerciseManagedDelivery(t, "WARRANTY") }
func TestManagedReturnClaim(t *testing.T)   { exerciseManagedDelivery(t, "RETURN") }
func exerciseManagedDelivery(t *testing.T, kind string) {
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
		source := func(method, path string, body any, want int) map[string]any {
			t.Helper()
			return expect(k.Service(platform.IndividualOwnerService, ids.ID{}, method, base+path, ids.New().String(), body), want)
		}
		dispatch := domainkit.ManagedDispatch{Source: "OWNER", Command: g.Command}
		expect(k.Service(platform.BusinessOperationsService, ids.ID{}, "POST", base, ids.New().String(), dispatch), 409)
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
	}, materialPaymentDouble(t))
}

func materialPaymentDouble(t *testing.T) http.Handler {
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
			out = map[string]any{"policy_id": policy, "policy_key": "VENDOR_GOODS", "version": "goods-test-v1", "active": true, "effective_from": time.Now().UTC().Add(-time.Hour), "currency": "NGN", "jurisdiction": "NG", "contract_type": "READY_STOCK", "product": "GOODS", "schedules": []string{"ONE_TIME"}, "component_taxes": rule("PAYER", 100), "component_fees": rule("BENEFICIARY", 200)}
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
