package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestOwnerSupplyInvoice(t *testing.T)       { exerciseOwnerSupplyInvoice(t, "WARRANTY") }
func TestOwnerReturnAuthorization(t *testing.T) { exerciseOwnerSupplyInvoice(t, "RETURN") }
func exerciseOwnerSupplyInvoice(t *testing.T, kind string) {
	h := newHarness(t)
	o := h.register(true)
	h.secure(o)
	h.verifyIdentity(o)
	p := h.createProperty(o, "7 Supply Court")
	h.verifyProperty(o, p.ID)
	revision := h.count("SELECT version FROM ownership_records WHERE property_id=$1 AND is_primary", p.ID)
	variant := ids.New()
	body := domainkit.SupplyInput{Action: domainkit.ManagedPurchase, Property: p.ID, Terms: domainkit.ManagedTerms{SourceVersion: int64(revision), Listing: ids.New(), Revision: 1, Currency: "NGN", Deadline: h.clock.now().Add(time.Hour), Amount: 10100, Tax: 100, Quantity: "1", Unit: "BAG", Variant: &variant}}
	r := h.post(o, "/supply/orders", body)
	h.expect(r, 201, "")
	var pending domainkit.SupplyOrder
	r.data(t, &pending)
	path := "/supply/orders/" + pending.ID.String()
	h.expect(h.post(o, path+"/authorize", domainkit.SupplyReview{Version: 1, Action: "AUTHORIZE", Digest: pending.Digest}), 200, "")
	sellerOrder, wallet, intent := ids.New(), ids.New(), ids.New()
	invoice := domainkit.SupplyInvoice{Order: sellerOrder, Command: pending.ID, SourceDigest: pending.Digest, Delivery: strings.Repeat("a", 64), Amount: 10100, Fee: 200, Tax: 100, Currency: "NGN", Policy: ids.New(), Revision: "test-v1", Expires: h.clock.now().UTC().Add(time.Hour)}
	invoice.Digest = invoice.ComputeDigest()
	status := domainkit.SupplyStatus{ManagedResult: domainkit.ManagedResult{Command: pending.ID, ID: sellerOrder, State: "ACCEPTED", Version: 4}, Digest: pending.Digest, Invoice: &invoice, Deliveries: []domainkit.SupplyDelivery{{ID: ids.New(), Quantity: "1", Digest: invoice.Delivery, Decision: "ACCEPT"}}}
	var mu sync.Mutex
	var locked map[string]any
	var charges, submissions int
	allocation := ids.New()
	mode := "unfunded"
	line := func(kind, component string, authority ids.ID, amount int64) map[string]any {
		return map[string]any{"line_id": ids.New(), "authority_id": authority, "kind": kind, "component_ref": component, "currency": "NGN", "amount_minor": amount}
	}
	platformID := ids.New()
	lines := []any{line("BENEFICIARY", "goods", sellerOrder, 9800), line("PLATFORM", "goods", platformID, 200), line("TAX", "tax", platformID, 100)}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Header.Get("Authorization") == "" {
			t.Error("unsigned supplier or payment call")
		}
		var in map[string]any
		if r.Method == "POST" {
			if e := json.NewDecoder(r.Body).Decode(&in); e != nil {
				t.Error(e)
			}
		}
		var result any
		switch r.Method + " " + r.URL.Path {
		case "POST " + domainkit.SupplyPrefix, "GET " + domainkit.SupplyPrefix + "/" + pending.ID.String() + "/status":
			snapshot := status
			snapshot.Deliveries = append([]domainkit.SupplyDelivery(nil), status.Deliveries...)
			switch mode {
			case "missing invoice":
				snapshot.Invoice = nil
			case "new invoice":
				replacement := invoice
				replacement.Policy = ids.New()
				replacement.Digest = replacement.ComputeDigest()
				snapshot.Invoice = &replacement
			case "changed delivery":
				snapshot.Deliveries[0].ID = ids.New()
			case "excess":
				snapshot.Deliveries[0].Quantity = "2"
			case "repeated dispatch":
				snapshot.Deliveries = append(snapshot.Deliveries, snapshot.Deliveries[0])
			}
			result = snapshot
		case "POST /internal/v1/wallets/ensure":
			if in["role"] != "OWNER" || in["domain"] != "individual-owner" {
				t.Error("wrong role")
			}
			result = map[string]any{"wallet_id": wallet, "state": "ACTIVE", "domain": "individual-owner", "currency": "NGN", "legal_entity": "cosmicforge-ng"}
		case "POST /internal/v1/locked-quotes":
			if in["quote_id"] != pending.ID.String() || in["amount_minor"] != float64(10100) || in["agreement_version"] != invoice.Delivery || in["quote_version"] != invoice.Digest || len(in["components"].([]any)) != 2 {
				t.Error("wrong locked quote")
			}
			locked = in
			result = in
		case "POST /internal/v1/payment-intents":
			charges++
			if in["category"] != "VENDOR_GOODS" || in["locked_quote_id"] != pending.ID.String() || in["evidence_ref"] != invoice.Digest {
				t.Error("wrong intent")
			}
			result = map[string]any{"intent_id": intent, "wallet_id": wallet, "state": "PENDING", "amount_minor": 10100, "currency": "NGN"}
		case "GET /internal/v1/locked-quotes/" + pending.ID.String() + "/receipt":
			receipt := map[string]any{"quote": locked, "intent_id": intent, "collection_state": "VERIFIED_SUCCESS", "settlement_state": "PENDING", "funding_confirmed": mode != "unfunded"}
			switch mode {
			case "failed":
				receipt["collection_state"] = "FAILED"
			case "review":
				receipt["remedy_review_required"] = true
			case "pending refund":
				receipt["refund_pending_minor"] = 1
			case "refunded":
				receipt["refunded_minor"] = 1
			case "reversed":
				receipt["reversed_minor"] = 1
			}
			if submissions > 0 && mode != "lost" {
				a := map[string]any{"allocation_id": allocation, "intent_id": intent, "quote_id": pending.ID, "policy_id": invoice.Policy, "currency": "NGN", "version": 1, "lines": lines}
				switch mode {
				case "other quote":
					a["quote_id"] = ids.New()
				case "other policy":
					a["policy_id"] = ids.New()
				case "stale":
					a["allocation_id"] = ids.New()
				case "gap":
					a["version"] = 2
				case "short":
					a["lines"] = lines[:2]
				}
				receipt["allocations"] = []any{a}
			}
			result = receipt
		case "POST /internal/v1/allocations":
			submissions++
			items, _ := in["lines"].([]any)
			if mode != "funded" || len(items) != 1 || in["intent_id"] != intent.String() || in["version"] != float64(1) || r.Header.Get("Idempotency-Key") != "supply-allocation-"+intent.String() {
				t.Error("unexpected allocation request")
			} else if item, ok := items[0].(map[string]any); !ok || item["kind"] != "BENEFICIARY" || item["authority_id"] != sellerOrder.String() || item["amount_minor"] != float64(9800) || item["currency"] != "NGN" || item["component_ref"] != "goods" {
				t.Error("incorrect supplier entitlement")
			}
			// A lost submission response must be recovered by authoritative readback.
			w.WriteHeader(503)
			return
		default:
			t.Error(r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": result})
	}))
	defer server.Close()
	signed := func(svc platform.Service) *httpx.Client {
		c, e := httpx.NewClient(httpx.ClientConfig{BaseURL: server.URL, Tokens: h.app.Cfg.Identity.Signer, Audience: string(svc)})
		if e != nil {
			t.Fatal(e)
		}
		return c
	}
	h.app.Service.Suppliers = signed(platform.ArtisanService)
	h.app.Service.SupplyPayments = signed(platform.PaymentService)
	h.app.Service.SupplyEntity = "cosmicforge-ng"
	h.expect(h.post(o, path+"/reconcile", map[string]any{"version": 2}), 200, "")
	checkout := domainkit.SupplyCheckout{Version: 3, Digest: invoice.Digest, Email: "buyer@owner.test"}
	h.expect(h.post(o, path+"/checkout", checkout), 409, "")
	h.expect(h.post(o, path+"/authorize", domainkit.SupplyReview{Version: 3, Action: "PAY", Digest: pending.Digest}), 409, "")
	h.expect(h.post(o, path+"/authorize", domainkit.SupplyReview{Version: 3, Action: "PAY", Digest: invoice.Digest}), 200, "")
	checkout.Version = 4
	h.expect(h.post(o, path+"/checkout", checkout), 200, "")
	h.expect(h.post(o, path+"/checkout", checkout), 409, "")
	r = h.get(o, path+"/payment")
	h.expect(r, 200, "")
	var payment domainkit.SupplyPayment
	r.data(t, &payment)
	for range 2 {
		if _, e := h.db.Pool.Exec(t.Context(), "UPDATE property_supply_orders SET sync_after=now()-interval '1 minute' WHERE id=$1", pending.ID); e != nil {
			t.Fatal(e)
		}
		if e := h.app.Service.ReconcileSupplyOrders(t.Context(), 2); e != nil {
			t.Fatal(e)
		}
	}
	if n := h.count("SELECT count(*) FROM property_supply_history WHERE order_id=$1 AND actor_service='individual-owner-service' AND actor_id IS NULL AND projection->'payment'->>'state'='VERIFIED_SUCCESS'", pending.ID); n != 1 {
		t.Fatalf("expected one service observation, got %d", n)
	}
	// The observation history uses database timestamps. Set the period from
	// that clock, independently of the mocked approval clock.
	var today time.Time
	if e := h.db.Pool.QueryRow(t.Context(), "SELECT date_trunc('day', now() AT TIME ZONE 'UTC')").Scan(&today); e != nil {
		t.Fatal(e)
	}
	reportPath := func(id ids.ID, day time.Time) string {
		d := day.Format(time.DateOnly)
		return "/reports/portfolio?property_id=" + id.String() + "&from=" + d + "&to=" + d
	}
	report := func(id ids.ID, day time.Time) usecases.SupplyFigures {
		t.Helper()
		r := h.get(o, reportPath(id, day))
		h.expect(r, 200, "")
		var q usecases.PortfolioReport
		r.data(t, &q)
		if len(q.NetIncome) != 0 || len(q.MaintenanceSpend) != 0 {
			t.Fatal("supply payments counted as income or duplicate expense")
		}
		return q.Supply
	}
	if f := report(p.ID, today); len(f.Funded) != 0 {
		t.Fatal("unconfirmed payment counted")
	}
	setMode := func(value string) {
		mu.Lock()
		mode = value
		mu.Unlock()
	}
	refresh := func() domainkit.SupplyOrder {
		var current domainkit.SupplyOrder
		h.get(o, path).data(t, &current)
		updated := h.post(o, path+"/reconcile", map[string]any{"version": current.Version})
		h.expect(updated, 200, "")
		updated.data(t, &current)
		return current
	}
	for _, value := range []string{"failed", "review", "pending refund", "refunded", "reversed"} {
		setMode(value)
		if updated := refresh(); updated.Payment == nil || updated.Payment.Allocation != nil {
			t.Fatalf("issued allocation on %s", value)
		}
	}
	if f := report(p.ID, today); f.Funded["NGN"] != 10100 || f.Refunded["NGN"] != 1 || f.Reversed["NGN"] != 1 || len(f.RentalDeposits) != 0 {
		t.Fatal("missing receipt changes", f)
	}
	var pinned domainkit.SupplyOrder
	h.get(o, path).data(t, &pinned)
	for _, value := range []string{"missing invoice", "new invoice", "changed delivery", "excess", "repeated dispatch"} {
		setMode(value)
		h.expect(h.post(o, path+"/reconcile", map[string]any{"version": pinned.Version}), 409, "")
	}
	setMode("funded")
	h.expect(h.get(o, path+"/payment"), 200, "")
	h.expect(h.post(o, path+"/reconcile", map[string]any{"version": 4}), 409, "")
	mu.Lock()
	if submissions != 0 {
		t.Error("read-only or stale request allocated funds")
	}
	mu.Unlock()
	var attempts int
	for attempt := range 2 {
		updated := refresh()
		a := updated.Payment.Allocation
		if a == nil || a.Seller != 9800 || a.Released != 0 || a.ID != allocation || a.Version != 1 {
			t.Fatal("supplier allocation did not reconcile")
		}
		if attempt == 0 {
			// The transport can retry a 503 with the same idempotency key.
			mu.Lock()
			attempts = submissions
			mu.Unlock()
		}
	}
	for _, value := range []string{"other policy", "other quote", "lost", "stale", "gap", "short"} {
		setMode(value)
		h.expect(h.get(o, path+"/payment"), 409, "")
	}
	setMode("funded")
	if f := report(p.ID, today); f.Funded["NGN"] != 10100 || f.Refunded["NGN"] != 1 || f.Reversed["NGN"] != 1 {
		t.Fatal("repeated refresh changed figures", f)
	}
	other := h.createProperty(o, "8 Supply Court")
	for _, f := range []usecases.SupplyFigures{report(other.ID, today), report(p.ID, today.AddDate(0, 0, -1)), report(p.ID, today.AddDate(0, 0, 1))} {
		if len(f.Funded)+len(f.RentalDeposits)+len(f.Refunded)+len(f.Reversed) != 0 {
			t.Fatal("payment outside property or date scope", f)
		}
	}
	stranger := h.register(true)
	h.secure(stranger)
	h.verifyIdentity(stranger)
	h.expect(h.get(stranger, reportPath(p.ID, today)), 404, "")
	claim := domainkit.SupplyInput{Action: domainkit.ManagedReturn, Property: p.ID, Terms: domainkit.ManagedTerms{Listing: body.Terms.Listing, Revision: status.Version, SourceVersion: int64(revision), Currency: "NGN", Deadline: h.clock.now().Add(time.Hour), Claim: kind, Original: &pending.ID, Scope: "Manufacturer defect confirmed", Delivery: strings.Repeat("b", 64)}}
	h.expect(h.post(o, "/supply/orders", claim), 409, "")
	claim.Terms.Delivery = invoice.Delivery
	claim.Terms.Amount = 1
	h.expect(h.post(o, "/supply/orders", claim), 409, "")
	claim.Terms.Amount = 0
	created := h.post(o, "/supply/orders", claim)
	h.expect(created, 201, "")
	var warranty domainkit.SupplyOrder
	created.data(t, &warranty)
	link := "/supply/orders/" + warranty.ID.String()
	h.expect(h.post(o, link+"/authorize", domainkit.SupplyReview{Version: 1, Action: "AUTHORIZE", Digest: warranty.Digest}), 200, "")
	h.expect(h.post(o, "/supply/orders", claim), 409, "")
	var grant domainkit.ManagedGrant
	signedClaim := h.do(call{method: "GET", path: internal + "/managed-supply/" + warranty.ID.String(), as: platform.ArtisanService})
	h.expect(signedClaim, 200, "")
	signedClaim.data(t, &grant)
	if grant.Origin == nil || grant.Origin.Order != sellerOrder || grant.Origin.Digest != pending.Digest || grant.Origin.Assignment != pending.ID {
		t.Fatal("unbound source claim")
	}
	if kind == "RETURN" && (grant.Origin.ProtectedAllocation == nil || *grant.Origin.ProtectedAllocation != allocation) || kind == "WARRANTY" && grant.Origin.ProtectedAllocation != nil {
		t.Fatal("wrong protected allocation in signed claim")
	}
	mu.Lock()
	defer mu.Unlock()
	if attempts < 1 || submissions != attempts {
		t.Fatalf("replayed after allocation, first request %d attempts, total %d", attempts, submissions)
	}
	if charges != 1 || payment.State != "VERIFIED_SUCCESS" || payment.Settlement != "PENDING" || payment.Funded {
		t.Fatal(charges, payment)
	}
}
