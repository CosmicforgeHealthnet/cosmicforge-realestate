package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/marketplace-service/internal/customer"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/marketplace-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

func TestMixedCheckout(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Microsecond)
	sku, hold, pickup, policy, slot, pkg, booking, order := ids.New(), ids.New(), ids.New(), ids.New(), ids.New(), ids.New(), ids.New(), ids.New()
	wallet, intent, allocation := ids.New(), ids.New(), ids.New()
	var preview atomic.Pointer[domainkit.CommerceQuote]
	var stored atomic.Pointer[domainkit.OrderGroup]
	var status atomic.Pointer[domainkit.GoodsStatus]
	var lock atomic.Int32
	window := domainkit.PickupGroup{Selected: &pickup, Options: []domainkit.PickupWindow{{ID: pickup, Point: "Solar store", Start: now.Add(time.Hour), End: now.Add(2 * time.Hour)}}}
	if e := json.Unmarshal([]byte(`[{"variant_id":"`+sku.String()+`","quantity":"1","unit":"PIECE"}]`), &window.Items); e != nil {
		t.Fatal(e)
	}
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Header.Get("Authorization") == "" {
			t.Error("unsigned command")
		}
		reply := func(v any) { _ = json.NewEncoder(w).Encode(map[string]any{"data": v}) }
		path := r.URL.Path
		switch {
		case strings.HasSuffix(path, "/combined/checkout"):
			var in domainkit.MixedQuoteRequest
			if e := json.NewDecoder(r.Body).Decode(&in); e != nil || in.Buyer.IsZero() {
				t.Error(e)
			}
			q := domainkit.CommerceQuote{Kind: "SUPPLY_AND_INSTALL", ID: ids.New(), Checkout: in.Checkout, Currency: "NGN", Amount: 6000, Expires: now.Add(8 * time.Minute),
				Lines: []domainkit.QuotedLine{{CommerceLine: domainkit.CommerceLine{Variant: sku, Quantity: "1", Unit: "PIECE"}, Amount: 6000}},
				Visit: &domainkit.MixedVisit{Package: pkg, Version: 1, Dependency: "COLLECT_BEFORE_INSTALL", Booking: booking, Terms: domainkit.BookingTerms{Property: "RESIDENTIAL", Slot: domainkit.ServiceSlot{ID: slot, Start: now.Add(3 * time.Hour)}, Service: domainkit.PublicService{ServiceTerms: domainkit.ServiceTerms{Rate: 4000, Currency: "NGN"}}}}}
			raw, _ := json.Marshal(q)
			q.Digest = security.SHA256Hex(raw)
			preview.Store(&q)
			reply(q)
		case strings.HasSuffix(path, "/commitments/hold"):
			q := preview.Load()
			reply(domainkit.CommerceHold{ID: hold, State: "HELD", Quote: q.ID, Expires: q.Expires})
		case strings.HasSuffix(path, "/pickup"):
			reply(domainkit.PickupPlan{Hold: hold, Expires: preview.Load().Expires, Groups: []domainkit.PickupGroup{window}})
		case strings.HasSuffix(path, "/financial-policies/resolve"):
			var p map[string]any
			_ = json.NewDecoder(r.Body).Decode(&p)
			if p["policy_key"] != "MIXED_GOODS_SERVICES" || p["contract_type"] != "SUPPLY_AND_INSTALL" || p["product"] != "PACKAGE" {
				t.Errorf("wrong scope %v", p)
			}
			p["active"] = true
			p["policy_id"] = policy
			p["version"] = "test-1"
			p["effective_from"] = now.Add(-time.Hour)
			p["schedules"] = []string{"ONE_TIME"}
			rule := func(kind, bearer string, bps int) any {
				return map[string]any{"component": kind, "bearer": bearer, "base": "COMPONENT_GROSS", "rate": map[string]any{"bps": bps, "rounding": "DOWN"}}
			}
			p["component_fees"] = []any{rule("GOODS", "BENEFICIARY", 500), rule("LABOUR", "BENEFICIARY", 100)}
			p["component_taxes"] = []any{rule("LABOUR", "PAYER", 200), rule("GOODS", "PAYER", 100)}
			reply(p)
		case strings.HasSuffix(path, "/orders"):
			if r.Method == "POST" {
				var in domainkit.SellerOrderRequest
				_ = json.NewDecoder(r.Body).Decode(&in)
				if in.Labour == nil || in.Labour.Booking != booking || in.Labour.Fee != 40 || in.Labour.Tax != 80 || in.Lines[0].Fee != 300 || in.Lines[0].Tax != 60 {
					t.Errorf("charges %v", in)
				}
				stored.Store(&domainkit.OrderGroup{Acceptance: in.Acceptance, Terms: in.Terms, Orders: []domainkit.SellerOrder{{ID: order, Version: 3, State: "AWAITING_PAYMENT", EarningsReady: true, Expires: in.Expires, Pickup: []domainkit.PickupGroup{window}, Lines: []domainkit.SellerOrderLine{{ID: ids.New(), Product: preview.Load().Lines[0], Tax: 60, Fee: 300}}}}})
			}
			reply(stored.Load())
		case strings.HasSuffix(path, "/wallets/ensure"):
			reply(map[string]any{"wallet_id": wallet, "domain": "marketplace", "currency": "NGN", "state": "ACTIVE", "legal_entity": "test"})
		case strings.HasSuffix(path, "/locked-quotes"):
			var q map[string]any
			_ = json.NewDecoder(r.Body).Decode(&q)
			lines := q["components"].([]any)
			if len(lines) != 4 || lines[0].(map[string]any)["beneficiary_authority_id"] != order.String() || lines[2].(map[string]any)["beneficiary_authority_id"] != booking.String() || q["amount_minor"] != 10140.0 {
				t.Errorf("wrong components %v", q)
			}
			lock.Add(1)
			g := stored.Load()
			status.Store(&domainkit.GoodsStatus{Quote: g.Acceptance, Business: "commerce:" + preview.Load().Checkout.String(), Digest: g.Terms, Amount: 10140, Currency: "NGN", Expires: preview.Load().Expires, Hold: &hold, State: "READY"})
			reply(q)
		case strings.Contains(path, "/goods-commitments/"):
			reply(status.Load())
		case strings.HasSuffix(path, "/payment-intents"):
			var q map[string]any
			_ = json.NewDecoder(r.Body).Decode(&q)
			if q["category"] != "MIXED_GOODS_SERVICES" || q["amount_minor"] != 10140.0 {
				t.Errorf("intent %v", q)
			}
			v := *status.Load()
			v.State = "VERIFIED_SUCCESS"
			v.Intent = &intent
			status.Store(&v)
			reply(v)
		case strings.HasSuffix(path, "/allocations"):
			var a struct {
				Lines []map[string]any `json:"lines"`
			}
			_ = json.NewDecoder(r.Body).Decode(&a)
			if len(a.Lines) != 2 || a.Lines[0]["amount_minor"] != 5700.0 || a.Lines[1]["amount_minor"] != 3960.0 || a.Lines[1]["authority_id"] != booking.String() {
				t.Errorf("allocation %v", a)
			}
			v := *status.Load()
			v.Allocation = &allocation
			status.Store(&v)
			reply(v)
		default:
			t.Errorf("unexpected call %s", path)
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
		return customer.NewWith(rt, customer.Deps{Artisans: client(platform.ArtisanService), Payment: client(platform.PaymentService), LegalEntity: "test"})
	})
	buyer := k.Account("solar@example.test")
	call := func(path string, data any, want int) map[string]any {
		t.Helper()
		verb, key := "POST", ids.New().String()
		if data == nil {
			verb, key = "GET", ""
		}
		r := k.Actor(buyer, verb, path, key, data)
		if r.Status != want {
			t.Fatalf("%s %d %s", path, r.Status, r.Raw)
		}
		return r.Data()
	}
	offer := call("/combined/quotes", domainkit.MixedSelection{Package: pkg, Version: 1, Slot: slot, Property: "RESIDENTIAL"}, 201)
	id := offer["id"].(string)
	root := "/commerce-checkouts/" + id
	query := "?checkout_id=" + id
	call("/combined/holds"+query, map[string]any{"version": 1, "quote_digest": preview.Load().Digest}, 200)
	terms := call(root+"/terms", nil, 200)
	if terms["amount_minor"] != 10140.0 {
		t.Fatal(terms)
	}
	confirm := call("/combined/confirm"+query, map[string]any{"version": 2, "collect_in_person": true, "digest": terms["digest"]}, 200)
	pay := map[string]any{"acceptance_id": confirm["acceptance_id"], "digest": terms["digest"]}
	call(root+"/orders", pay, 200)
	pay["amount_minor"] = 10140
	pay["authorize_payment"] = false
	call(root+"/pay", pay, 400)
	pay["authorize_payment"] = true
	for range 2 {
		if data := call(root+"/pay", pay, 200); data["state"] != "PAID" {
			t.Fatal(data)
		}
	}
	if lock.Load() != 1 {
		t.Fatal("duplicate payment")
	}
	call("/combined/cancel"+query, map[string]int{"version": 3}, 409)
}
