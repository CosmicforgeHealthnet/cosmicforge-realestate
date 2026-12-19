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
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/marketplace-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestRentalCheckoutPayment(t *testing.T)         { exerciseRentalCheckout(t, false) }
func TestOperatorRentalCheckoutPayment(t *testing.T) { exerciseRentalCheckout(t, true) }
func exerciseRentalCheckout(t *testing.T, operator bool) {
	id, policy, wallet, intent := ids.New(), ids.New(), ids.New(), ids.New()
	now := time.Now().UTC().Truncate(time.Microsecond)
	terms := domainkit.RentalTerms{ID: id, Equipment: ids.New(), Product: ids.New(), Revision: 1, Start: now.Add(time.Hour), End: now.Add(25 * time.Hour), Units: 1, Rent: 6000, EquipmentRates: domainkit.EquipmentRates{Unit: "DAY", Rate: 6000, Currency: "NGN", Deposit: 4000}}
	if operator {
		b := ids.New()
		terms.Operator = &b
		terms.Package = &domainkit.OperatorHire{Package: ids.New(), Version: 2, Name: "Rental with operator", Service: ids.New(), Scope: "Operate mower", Rate: 17000, Consent: strings.Repeat("a", 64), Cancellation: "Cancel rental and booking separately", Separate: true}
	}
	rental := domainkit.Rental{ID: id, State: "HELD", EarningsReady: true, Version: 3, Terms: terms, Digest: terms.Digest(), Expires: now.Add(15 * time.Minute)}
	var buyer ids.ID
	var mu sync.Mutex
	var locked map[string]any
	var allocated, settled bool
	var charges int
	spare := ids.New()
	path := "/internal/v1/vendor-artisan/rentals/" + id.String()
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Header.Get("Authorization") == "" {
			t.Error("unsigned request")
		}
		w.Header().Set("Content-Type", "application/json")
		reply := func(v any) { _ = json.NewEncoder(w).Encode(map[string]any{"data": v}) }
		var d map[string]any
		if r.Method == "POST" {
			if e := json.NewDecoder(r.Body).Decode(&d); e != nil {
				t.Error(e)
				return
			}
		}
		switch r.URL.Path {
		case "/internal/v1/vendor-artisan/rentals/quote":
			result := rental
			result.State = "QUOTED"
			result.Version = 1
			result.EarningsReady = false
			reply(result)
		case path:
			reply(rental)
		case "/internal/v1/financial-policies/resolve":
			d["policy_id"] = policy
			d["version"] = "1"
			d["active"] = true
			d["effective_from"] = now.Add(-time.Hour)
			d["schedules"] = []string{"ONE_TIME"}
			d["component_taxes"] = []any{map[string]any{"component": "RENTAL", "bearer": "PAYER", "base": "COMPONENT_GROSS", "rate": map[string]any{"bps": 200, "rounding": "HALF_UP"}}}
			d["component_fees"] = []any{map[string]any{"component": "RENTAL", "bearer": "BENEFICIARY", "base": "COMPONENT_GROSS", "rate": map[string]any{"bps": 100, "rounding": "HALF_UP"}}}
			reply(d)
		case "/internal/v1/wallets/ensure":
			if d["account_id"] != buyer.String() {
				t.Error("wrong payer")
			}
			d["wallet_id"] = wallet
			d["state"] = "ACTIVE"
			reply(d)
		case "/internal/v1/locked-quotes":
			if d["business_ref"] != "rental:"+id.String() || d["amount_minor"] != 10120.0 || d["quote_version"] != terms.Digest() {
				t.Error("invalid rental total")
			}
			lines := d["components"].([]any)
			deposit := lines[2].(map[string]any)
			if deposit["amount_minor"] != 4000.0 || deposit["kind"] != "DEPOSIT" || deposit["beneficiary_authority_id"] != nil || deposit["fee_minor"] != nil {
				t.Error("deposit leaked into earnings")
			}
			locked = d
			reply(d)
		case path + "/request-early-return":
			result := rental
			result.State = "OUT"
			result.Version = 11
			result.CurrentEquipment = &spare
			if d["agreed_rent_minor"] != 6000.0 || d["digest"] != terms.Digest() || d["version"] != 10.0 {
				t.Error("lost early termination mandate")
			}
			proposal := result.EarlyReturnTerms(10, now.Add(4*time.Hour), "Cutting finished early")
			result.EarlyReturn = &proposal
			reply(result)
		case path + "/remedy":
			result := rental
			result.State = "DISPUTED"
			result.Version = 16
			result.RemedyState = "QUEUED"
			result.RemedyID = &spare
			result.Damage = 1500
			reply(result)
		case path + "/accept-replacement":
			if d["equipment_id"] != spare.String() {
				t.Error("wrong serial")
			}
			result := rental
			result.Version = 10
			result.State = "OUT"
			result.CurrentEquipment = &spare
			result.AcceptedReplacement = "exact"
			reply(result)
		case path + "/authorize":
			if locked == nil || d["payment_quote_id"] != id.String() {
				t.Error("no matching payment quote")
			}
			rental.State = "PAYMENT_PENDING"
			rental.Version = 4
			reply(rental)
		case "/internal/v1/payment-intents":
			if rental.State != "PAYMENT_PENDING" || d["amount_minor"] != 10120.0 || d["category"] != "VENDOR_RENTAL" {
				t.Error("payment before protected hold")
			}
			charges++
			reply(map[string]any{"intent_id": intent})
		case "/internal/v1/locked-quotes/" + id.String() + "/receipt":
			state := "INITIALIZED"
			if settled {
				state = "VERIFIED_SUCCESS"
			}
			reply(map[string]any{"quote": locked, "intent_id": intent, "collection_state": state, "payer_context": map[string]any{"source_domain": "marketplace", "wallet_id": wallet, "source_account_id": buyer}})
		case "/internal/v1/payment-intents/" + intent.String():
			reply(map[string]any{"intent_id": intent, "wallet_id": wallet, "amount_minor": 10120, "currency": "NGN", "checkout_url": "https://checkout.example.test/rental", "state": "INITIALIZED"})
		case "/internal/v1/allocations":
			lines := d["lines"].([]any)
			if len(lines) != 1 || lines[0].(map[string]any)["amount_minor"] != 5940.0 || !settled {
				t.Error("vendor earnings or collection state incorrect")
			}
			allocated = true
			reply(map[string]any{})
		default:
			t.Error(r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer remote.Close()
	k := domaintest.New(t, platform.MarketplaceService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App {
		client := func(service platform.Service) *httpx.Client {
			c, e := httpx.NewClient(httpx.ClientConfig{BaseURL: remote.URL, Audience: string(service), Tokens: rt.Cfg.Identity.Signer})
			if e != nil {
				t.Fatal(e)
			}
			return c
		}
		return customer.NewWith(rt, customer.Deps{Artisans: client(platform.ArtisanService), Payment: client(platform.PaymentService), LegalEntity: "cosmicforge-ng"})
	})
	buyer = k.Account("rental@example.test")
	if operator {
		input := domainkit.RentalInput{Equipment: terms.Equipment, Operator: terms.Operator, Package: &terms.Package.Package, Revision: 2, Start: terms.Start, Units: terms.Units}
		post := func(want int) {
			t.Helper()
			r := k.Actor(buyer, "POST", "/rentals/quote", ids.New().String(), input)
			if r.Status != want {
				t.Fatal(want, string(r.Raw))
			}
		}
		input.Revision = 1
		post(409)
		input.Revision = 2
		input.Operator = &spare
		post(409)
		input.Operator = terms.Operator
		input.Start = terms.Start.Add(time.Hour)
		post(409)
		input.Start = terms.Start.Add(500 * time.Nanosecond)
		post(200)
	}
	url := "/rentals/" + id.String()
	termsResp := k.Actor(buyer, "GET", url+"/payment-terms", "", nil)
	if termsResp.Status != 200 || termsResp.Data()["amount_minor"] != 10120.0 {
		t.Fatal(string(termsResp.Raw))
	}
	in := map[string]any{"version": 3, "policy_id": policy, "digest": terms.Digest(), "amount_minor": 10119}
	if r := k.Actor(buyer, "POST", url+"/pay", ids.New().String(), in); r.Status != 409 {
		t.Fatal(string(r.Raw))
	}
	in["amount_minor"] = 10120
	key := ids.New().String()
	for range 2 {
		r := k.Actor(buyer, "POST", url+"/pay", key, in)
		if r.Status != 200 || r.Data()["checkout_url"] != "https://checkout.example.test/rental" {
			t.Fatal(string(r.Raw))
		}
	}
	mu.Lock()
	settled = true
	mu.Unlock()
	if r := k.Actor(buyer, "POST", url+"/sync-payment", ids.New().String(), nil); r.Status != 200 {
		t.Fatal(string(r.Raw))
	}
	swap := map[string]any{"version": 9, "digest": terms.Digest(), "equipment_id": spare, "replacement_digest": "wrong"}
	if r := k.Actor(buyer, "POST", url+"/accept-replacement", ids.New().String(), swap); r.Status != 409 {
		t.Fatal(string(r.Raw))
	}
	swap["replacement_digest"] = "exact"
	if r := k.Actor(buyer, "POST", url+"/accept-replacement", ids.New().String(), swap); r.Status != 200 {
		t.Fatal(string(r.Raw))
	}
	early := map[string]any{"digest": terms.Digest(), "version": 10, "detail": "Cutting finished early", "agreed_rent_minor": 6000, "return_by": now.Add(3 * time.Hour)}
	if r := k.Actor(buyer, "POST", url+"/request-early-return", ids.New().String(), early); r.Status != 409 {
		t.Fatal("substituted deadline", string(r.Raw))
	}
	early["return_by"] = now.Add(4 * time.Hour)
	if r := k.Actor(buyer, "POST", url+"/request-early-return", ids.New().String(), early); r.Status != 200 {
		t.Fatal(string(r.Raw))
	}
	remedy := map[string]any{"version": 15, "digest": terms.Digest(), "damage_minor": 1400, "detail": "Review inspection"}
	if r := k.Actor(buyer, "POST", url+"/remedy", ids.New().String(), remedy); r.Status != 409 {
		t.Fatal(string(r.Raw))
	}
	remedy["damage_minor"] = 1500
	if r := k.Actor(buyer, "POST", url+"/remedy", ids.New().String(), remedy); r.Status != 200 {
		t.Fatal(string(r.Raw))
	}
	// A signed but contradictory deposit, or an expired checkout after
	// return, must never offer another collection or create an allocation.
	syncStatus := func(want int) {
		t.Helper()
		r := k.Actor(buyer, "POST", url+"/sync-payment", ids.New().String(), nil)
		if r.Status != want || r.Data()["checkout_url"] != nil {
			t.Fatal(want, string(r.Raw))
		}
	}
	mu.Lock()
	deposit := locked["components"].([]any)[2].(map[string]any)
	deposit["fee_minor"] = 1
	mu.Unlock()
	syncStatus(409)
	mu.Lock()
	delete(deposit, "fee_minor")
	rental.State = "CLOSED"
	settled = false
	mu.Unlock()
	syncStatus(409)
	mu.Lock()
	settled = true
	mu.Unlock()
	syncStatus(200)
	mu.Lock()
	rental.State = "CANCELLED"
	mu.Unlock()
	syncStatus(409)
	mu.Lock()
	defer mu.Unlock()
	if charges != 1 || !allocated {
		t.Fatalf("charges %d allocated %v", charges, allocated)
	}
}
