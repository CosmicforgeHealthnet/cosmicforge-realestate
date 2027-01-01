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
)

func TestBookingPaymentConsent(t *testing.T)       { exerciseDirectConsent(t, false) }
func TestRegisterPaymentConsent(t *testing.T)      { exerciseDirectConsent(t, true) }
func TestRecurringVisitConsent(t *testing.T)       { exerciseBookingConsent(t, false, "SERVICE_PERIOD") }
func TestTradeMilestoneConsent(t *testing.T)       { exerciseBookingConsent(t, false, "TRADE_MILESTONE") }
func TestStaffedShiftConsent(t *testing.T)         { exerciseBookingConsent(t, false, "STAFFED_SHIFT") }
func exerciseDirectConsent(t *testing.T, pos bool) { exerciseBookingConsent(t, pos, "") }
func TestScheduledPeriodConsent(t *testing.T) {
	exerciseBookingConsent(t, false, "SERVICE_PERIOD", true)
}
func exerciseBookingConsent(t *testing.T, pos bool, model string, scheduled ...bool) {
	var receipt domainkit.PeriodReceipt
	pool := ids.New()
	var schedules int
	var purse map[string]any
	var vouched bool
	holder, check := ids.New(), ids.New()

	id, policy, wallet, intent, allocation := ids.New(), ids.New(), ids.New(), ids.New(), ids.New()
	now := time.Now().UTC().Truncate(time.Microsecond).Add(123 * time.Nanosecond)
	agreement := strings.Repeat("a", 64)
	var buyer ids.ID
	var mu sync.Mutex
	var locked map[string]any
	var authorized, allocated bool
	var charges int
	booking, lineID := ids.New(), ids.New()
	vendor := "/internal/v1/vendor-artisan/bookings/" + booking.String() + "/payment"
	d := domainkit.BookingPayment{BookingCharge: domainkit.BookingCharge{Booking: booking, Payment: id, Agreement: agreement, Report: strings.Repeat("c", 64), Labour: 50000, Expires: now.Add(time.Hour)}, State: "READY"}
	category, component, business, backing := "ARTISAN_SERVICE", "LABOUR", "booking:"+booking.String(), "/internal/v1/booking-backing/"+id.String()
	d.Model = model
	condition := "ACCEPTANCE"
	if model == "SERVICE_PERIOD" {
		category = "ARTISAN_RECURRING"
		condition = model
	}
	if model == "TRADE_MILESTONE" {
		d.Milestone = "Pressure tested pipework"
		category, component, condition = "ARTISAN_TRADE", "MILESTONE", "MILESTONE"
	}
	if model == "STAFFED_SHIFT" {
		category = "ARTISAN_MANPOWER"
		component = "MANPOWER"
		condition = "ATTENDANCE"
	}
	sale := domainkit.POSCharge{POSOffer: domainkit.POSOffer{Payment: id, Seller: ids.New(), Agreement: agreement, Expires: now.Add(time.Hour), Goods: 50000, Lines: []domainkit.QuotedLine{{Amount: 50000}}}, State: "READY"}
	if pos {
		vendor = "/internal/v1/vendor-artisan/pos-charges/" + id.String()
		category, component, business, backing = "COMMERCE_POS", "GOODS", "pos:"+id.String(), "/internal/v1/pos-backing/"+id.String()
	}
	var released bool
	var evidence string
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
			if r.Method == "POST" {
				if locked == nil || locked["quote_version"] != b["terms_digest"] || b["authorize"] != true || b["payment_id"] != id.String() {
					t.Error("wrong consent")
				}
				authorized = true
				d.State, d.Terms = "PENDING", b["terms_digest"].(string)
			}
			if pos {
				sale.Terms, sale.State = d.Terms, d.State
				if allocated {
					n := int64(33)
					sale.State = "SETTLED"
					sale.Receipt = &n
				}
				reply(sale)
			} else {
				reply(d)
			}
		case "/internal/v1/financial-policies/resolve":
			if model != "" && (b["policy_key"] != category || b["contract_type"] != model || b["product"] != "SERVICE") {
				t.Errorf("unexpected model %v", b)
			}
			b["policy_id"] = policy
			b["version"] = "1"
			b["active"] = true
			b["effective_from"] = now.Add(-time.Hour)
			b["schedules"] = []string{"ONE_TIME"}
			b["component_taxes"] = []any{map[string]any{"component": component, "bearer": "PAYER", "base": "COMPONENT_GROSS", "rate": map[string]any{"bps": 200, "rounding": "HALF_UP"}}}
			reply(b)
		case "/internal/v1/wallets/ensure":
			if b["account_id"] != buyer.String() {
				t.Error("wrong payer")
			}
			b["wallet_id"], b["identity_id"] = wallet, holder
			b["state"] = "ACTIVE"
			purse = b
			reply(b)
		case "/internal/v1/wallets/" + wallet.String() + "/profile":
			reply(map[string]any{"canonical_party_ref": "marketplace:" + buyer.String(), "wallet": purse})
		case "/internal/v1/financial-attestations":
			if b["verification_id"] != check.String() || b["financial_identity_id"] != holder.String() {
				t.Error("vouched for somebody else", b)
			}
			vouched = true
			reply(map[string]any{"state": "ATTESTED"})
		case "/internal/v1/locked-quotes":
			if b["business_ref"] != business || b["agreement_version"] != agreement || b["amount_minor"] != 51000.0 {
				t.Errorf("quote mismatch %v", b)
			}
			locked = b
			reply(b)
		case "/internal/v1/period-wallet-approvals":
			if !vouched || !authorized || b["booking_id"] != booking.String() || b["wallet_id"] != wallet.String() || b["payment_id"] != id.String() || b["pool_id"] != pool.String() || b["terms_digest"] != locked["quote_version"] || b["authorize"] != true {
				t.Error("wrong schedule", b)
			}
			schedules++
			// Match Payment approval and PostgreSQL precision even on clocks with finer resolution.
			receipt = domainkit.PeriodReceipt{Booking: booking, Payment: id, Pool: pool, Amount: 51000, Terms: locked["quote_version"].(string), Currency: "NGN", State: "SCHEDULED", Due: now.Add(2 * time.Minute).Truncate(time.Microsecond), Expires: now.Add(5 * time.Minute).Truncate(time.Microsecond)}
			reply(receipt)
		case "/internal/v1/period-wallet-approvals/" + id.String():
			reply(receipt)
		case "/internal/v1/period-wallet-approvals/" + id.String() + "/cancel":
			if b["booking_id"] != booking.String() {
				t.Error("foreign booking")
			}
			receipt.State = "CANCELLED"
			reply(receipt)
		case "/internal/v1/payment-intents":
			if !authorized || b["category"] != category || b["wallet_id"] != wallet.String() || b["amount_minor"] != 51000.0 || b["locked_quote_id"] != id.String() {
				t.Error("incorrect payment intent")
			}
			charges++
			reply(map[string]any{"intent_id": intent})
		case backing:
			a := domainkit.BookingBacking{Model: model, Booking: booking, Tax: 1000, Policy: "1", Conditions: []string{condition}, Quote: id, Buyer: buyer, Agreement: agreement, Terms: locked["quote_version"].(string), Amount: 51000, Labour: 50000, Currency: "NGN", Intent: &intent, State: "VERIFIED_SUCCESS"}
			if allocated {
				a.Allocation = &allocation
				a.Protected, a.Funded = true, true
				a.Lines = []domainkit.BookingLine{{ID: lineID, Amount: 50000}}
				if released {
					a.Lines[0].Released = 50000
				}

			}
			if pos {
				reply(domainkit.POSBacking{Quote: id, Buyer: buyer, Agreement: agreement, Terms: a.Terms, Amount: a.Amount, Goods: 50000, Tax: a.Tax, Policy: a.Policy, Conditions: []string{"HANDOVER"}, Currency: a.Currency, Intent: a.Intent, State: a.State, Allocation: a.Allocation, Protected: a.Protected, Funded: a.Funded, Lines: a.Lines})
			} else {
				reply(a)
			}
		case "/internal/v1/locked-quotes/" + id.String():
			reply(locked)
		case "/internal/v1/allocations":
			lines := b["lines"].([]any)
			line := lines[0].(map[string]any)
			if len(lines) != 1 || line["amount_minor"] != 50000.0 || line["authority_id"] != id.String() || line["component_ref"] != component || allocated {
				t.Error("invalid visit allocation")
			}
			allocated = true
			reply(map[string]any{"allocation_id": allocation})
		case "/internal/v1/release-evidence":
			ref, cond := d.Report, condition
			if pos {
				ref, cond = d.Terms, "HANDOVER"
			}
			if !allocated || b["evidence_ref"] != ref || b["evidence_version"] != agreement || b["line_id"] != lineID.String() || b["condition"] != cond {
				t.Error("incorrect evidence")
			}
			evidence = b["evidence_id"].(string)
			reply(b)
		case "/internal/v1/allocation-releases":
			if released || b["evidence_ids"].([]any)[0] != evidence || evidence == "" || b["amount_minor"] != 50000.0 || b["line_id"] != lineID.String() {
				t.Error("invalid release")
			}
			released = true
			reply(map[string]any{"journal_id": ids.New()})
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
		return customer.NewWith(rt, customer.Deps{Supply: &supply.Service{Pool: rt.Pool, TTL: time.Hour}, Artisans: client(platform.ArtisanService), Payment: client(platform.PaymentService), Verification: client(platform.VerificationService), LegalEntity: "cosmicforge-ng"})
	})
	mu.Lock()
	buyer = k.Account("booking-buyer@example.test")
	mu.Unlock()
	path := "/service-bookings/" + booking.String() + "/payment"
	if pos {
		path = "/pos-charges/" + id.String()
	}
	expect := func(r domaintest.Response, want int) map[string]any {
		t.Helper()
		if r.Status != want {
			t.Fatalf("expected %d, got %d: %s", want, r.Status, r.Raw)
		}
		return r.Data()
	}
	terms := expect(k.Actor(buyer, "GET", path, "", nil), 200)
	in := domainkit.BookingConsent{Payment: id, Amount: 51000, Terms: terms["terms_digest"].(string)}
	expect(k.Actor(buyer, "POST", path, ids.New().String(), in), 409)
	in.Authorize = true
	in.Amount = 50000
	expect(k.Actor(buyer, "POST", path, ids.New().String(), in), 409)
	in.Amount = 51000
	key := ids.New().String()
	if len(scheduled) > 0 {
		cmd := domainkit.PeriodInstruction{BookingConsent: in, Pool: pool, Currency: "NGN", Due: now.Add(2 * time.Minute), Expires: now.Add(5 * time.Minute)}
		bad := cmd
		bad.Authorize = false
		expect(k.Actor(buyer, "POST", path+"/schedule", ids.New().String(), bad), 409)
		bad = cmd
		bad.Amount--
		expect(k.Actor(buyer, "POST", path+"/schedule", ids.New().String(), bad), 409)
		bad = cmd
		bad.Expires = now.Add(2 * time.Hour)
		expect(k.Actor(buyer, "POST", path+"/schedule", ids.New().String(), bad), 409)
		// Nobody's wallet is spent before somebody was checked.
		if r := k.Actor(buyer, "POST", path+"/schedule", ids.New().String(), cmd); r.Status != 409 || !strings.Contains(string(r.Raw), "IDENTITY_CHECK_REQUIRED") {
			t.Fatalf("an unknown customer scheduled a payment: %d %s", r.Status, r.Raw)
		}
		if _, e := k.RT.Pool.Exec(t.Context(), `INSERT INTO market_trust_items(id,account_id,kind,title,basis,state,verification_id,expires_at) VALUES($1,$2,'IDENTITY','Passport','VERIFIED','VERIFIED',$3,now()+interval '1 day')`, ids.New(), buyer, check); e != nil {
			t.Fatal(e)
		}
		for range 2 {
			if d := expect(k.Actor(buyer, "POST", path+"/schedule", key, cmd), 200); d["state"] != "SCHEDULED" {
				t.Fatal(d)
			}
		}
		read := "/service-period-payments/" + id.String()
		if d := expect(k.Actor(buyer, "GET", read, "", nil), 200); d["amount_minor"] != 51000.0 {
			t.Fatal(d)
		}
		if d := expect(k.Actor(buyer, "POST", read+"/cancel", ids.New().String(), domainkit.PeriodCancel{Booking: booking}), 200); d["state"] != "CANCELLED" {
			t.Fatal(d)
		}
		mu.Lock()
		defer mu.Unlock()
		if charges != 0 || schedules != 1 || !authorized {
			t.Fatal("unexpected charge or duplicate wallet authorization")
		}
		return
	}
	for range 2 {
		d := expect(k.Actor(buyer, "POST", path, key, in), 200)
		if d["state"] != "FUNDED" {
			t.Fatalf("expected confirmation, got %v", d)
		}
	}
	expect(k.Actor(buyer, "POST", path+"/status", ids.New().String(), nil), 200)
	in.Amount = 50000
	expect(k.Actor(buyer, "POST", path+"/release", ids.New().String(), in), 409)
	in.Amount = 51000
	for range 2 {
		result := expect(k.Actor(buyer, "POST", path+"/release", ids.New().String(), in), 200)
		if result["state"] != "RELEASED" {
			t.Fatal(result)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if !released || !allocated || charges != 1 {
		t.Fatalf("charges %d, allocated %v", charges, allocated)
	}
}
