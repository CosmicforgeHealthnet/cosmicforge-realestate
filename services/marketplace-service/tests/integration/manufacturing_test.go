package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/marketplace-service/internal/customer"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/marketplace-service/internal/supply"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/marketplace-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

func TestManufacturingPaymentConsent(t *testing.T) {
	id, policy, wallet, intent, allocation := ids.New(), ids.New(), ids.New(), ids.New(), ids.New()
	now := time.Now().UTC()
	agreement := strings.Repeat("a", 64)
	var buyer ids.ID
	var mu sync.Mutex
	var locked map[string]any
	var authorized, allocated bool
	var charges, decisions int
	accept := true
	decision := domainkit.ManufacturingVariationDecision{Version: 14, Digest: strings.Repeat("b", 64), Accept: &accept}
	vendor := "/internal/v1/vendor-artisan/custom-orders/" + id.String()
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		reply := func(v any) { _ = json.NewEncoder(w).Encode(map[string]any{"data": v}) }
		var b map[string]any
		if r.Method == "POST" {
			if e := json.NewDecoder(r.Body).Decode(&b); e != nil {
				t.Error(e)
				return
			}
		}
		switch r.URL.Path {
		case vendor:
			reply(map[string]any{"id": id, "payment_id": id, "version": 6, "state": "DEPOSIT_READY", "advance": map[string]any{"deposit_minor": 50000, "agreement_digest": agreement, "valid_until": now.Add(time.Hour)}})
		case "/internal/v1/financial-policies/resolve":
			b["policy_id"] = policy
			b["version"] = "1"
			b["active"] = true
			b["effective_from"] = now.Add(-time.Hour)
			b["schedules"] = []string{"ONE_TIME"}
			b["component_taxes"] = []any{map[string]any{"component": "MANUFACTURING", "bearer": "PAYER", "base": "COMPONENT_GROSS", "rate": map[string]any{"bps": 200, "rounding": "HALF_UP"}}}
			reply(b)
		case "/internal/v1/wallets/ensure":
			if b["account_id"] != buyer.String() {
				t.Error("wrong payer")
			}
			b["wallet_id"] = wallet
			b["state"] = "ACTIVE"
			reply(b)
		case "/internal/v1/locked-quotes":
			if b["business_ref"] != "manufacturing:"+id.String() || b["agreement_version"] != agreement || b["amount_minor"] != 51000.0 {
				t.Errorf("quote mismatch %v", b)
			}
			locked = b
			reply(b)
		case vendor + "/decide-variation":
			if b["version"] != 14.0 || b["digest"] != decision.Digest || b["accept"] != true || len(b) != 3 || r.Header.Get("Idempotency-Key") == "" {
				t.Error("wrong variation consent")
			}
			decisions++
			raw, err := json.Marshal([]any{id, decision.Version + 1, "decide-variation", decision})
			if err != nil {
				t.Error(err)
			}
			receipt := domainkit.ManufacturingReceipt{ID: id, Version: decision.Version + 1, State: "IN_PROGRESS", Digest: security.SHA256Hex(raw)}
			if decisions == 1 {
				receipt.Digest = agreement
			}
			reply(receipt)
		case vendor + "/authorize-deposit":
			if locked == nil || locked["quote_version"] != b["terms_digest"] || b["authorize_payment"] != true {
				t.Error("authorization mismatch")
			}
			authorized = true
			reply(domainkit.ManufacturingReceipt{ID: id, Version: 7, State: "PAYMENT_PENDING"})
		case "/internal/v1/payment-intents":
			if !authorized || b["category"] != "VENDOR_MANUFACTURING" || b["wallet_id"] != wallet.String() || b["amount_minor"] != 51000.0 || b["locked_quote_id"] != id.String() {
				t.Error("incorrect payment intent")
			}
			charges++
			reply(map[string]any{"intent_id": intent})
		case "/internal/v1/manufacturing-backing/" + id.String():
			a := domainkit.ManufacturingBacking{Order: id, Quote: id, Buyer: buyer, Agreement: agreement, Terms: locked["quote_version"].(string), Amount: 51000, Deposit: 50000, Currency: "NGN", Intent: &intent, State: "VERIFIED_SUCCESS"}
			if allocated {
				a.Allocation = &allocation
				a.Protected = true
			}
			reply(a)
		case "/internal/v1/locked-quotes/" + id.String():
			reply(locked)
		case "/internal/v1/allocations":
			lines := b["lines"].([]any)
			line := lines[0].(map[string]any)
			if len(lines) != 1 || line["amount_minor"] != 50000.0 || line["authority_id"] != id.String() || line["component_ref"] != "advance" || allocated {
				t.Error("invalid factory allocation")
			}
			allocated = true
			reply(map[string]any{"allocation_id": allocation})
		default:
			t.Errorf("unexpected operation %s", r.URL.Path)
		}
	}))
	defer remote.Close()
	k := domaintest.New(t, platform.MarketplaceService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App {
		client := func(service platform.Service) *httpx.Client {
			c, e := httpx.NewClient(httpx.ClientConfig{BaseURL: remote.URL, Audience: string(service), Tokens: rt.Cfg.Identity.Signer, MaxAttempts: 1})
			if e != nil {
				t.Fatal(e)
			}
			return c
		}
		return customer.NewWith(rt, customer.Deps{Supply: &supply.Service{Pool: rt.Pool, TTL: time.Hour}, Artisans: client(platform.ArtisanService), Payment: client(platform.PaymentService), LegalEntity: "cosmicforge-ng"})
	})
	mu.Lock()
	buyer = k.Account("manufacturing-buyer@example.test")
	mu.Unlock()
	path := "/custom-orders/" + id.String() + "/deposit"
	expect := func(r domaintest.Response, want int) map[string]any {
		t.Helper()
		if r.Status != want {
			t.Fatalf("expected %d, got %d: %s", want, r.Status, r.Raw)
		}
		return r.Data()
	}
	terms := expect(k.Actor(buyer, "GET", path, "", nil), 200)
	in := domainkit.ManufacturingConsent{Version: 6, Amount: 51000, Deposit: 50000, Agreement: agreement, Terms: terms["terms_digest"].(string)}
	expect(k.Actor(buyer, "POST", path, ids.New().String(), in), 400)
	in.Authorize = true
	in.Amount = 50000
	expect(k.Actor(buyer, "POST", path, ids.New().String(), in), 409)
	in.Amount = 51000
	key := ids.New().String()
	for range 2 {
		d := expect(k.Actor(buyer, "POST", path, key, in), 200)
		if d["state"] != "FUNDED" {
			t.Fatalf("expected confirmation, got %v", d)
		}
	}
	expect(k.Actor(buyer, "POST", path+"/status", ids.New().String(), nil), 200)
	variationPath := "/custom-orders/" + id.String() + "/decide-variation"
	expect(k.Actor(buyer, "POST", variationPath, ids.New().String(), decision), 409)
	key = ids.New().String()
	for range 2 {
		expect(k.Actor(buyer, "POST", variationPath, key, decision), 200)
	}
	mu.Lock()
	defer mu.Unlock()
	if decisions != 2 {
		t.Fatalf("expected a rejected receipt and one committed variation, got %d attempts", decisions)
	}
	if !allocated || charges != 1 {
		t.Fatalf("charges %d, allocated %v", charges, allocated)
	}
}
