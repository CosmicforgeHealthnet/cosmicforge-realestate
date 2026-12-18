package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestOwnerSupplyInvoice(t *testing.T) {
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
	var charges int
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
			result = status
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
			result = map[string]any{"quote": locked, "intent_id": intent, "collection_state": "VERIFIED_SUCCESS", "settlement_state": "PENDING"}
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
	mu.Lock()
	defer mu.Unlock()
	if charges != 1 || payment.State != "VERIFIED_SUCCESS" || payment.Settlement != "PENDING" || payment.Funded {
		t.Fatal(charges, payment)
	}
}
