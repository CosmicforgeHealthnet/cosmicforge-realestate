package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/marketplace-service/internal/customer"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/marketplace-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

const stays = "/personal/shortlets"

func TestPersonalStayRejectsLegacyTransport(t *testing.T) {
	k := domaintest.New(t, platform.MarketplaceService, migrations.FS, customer.New)
	guest := k.Account("guest@stay.test")
	if r := k.Actor(guest, "POST", stays+"/bookings", "book", map[string]any{"quote_id": ids.New()}); r.Status != 503 || len(k.Owner.Calls()) != 0 || len(k.Business.Calls()) != 0 {
		t.Fatalf("unbound source accepted: %d", r.Status)
	}
}

func TestPersonalStayQuoteAndBooking(t *testing.T) {
	key := testkit.SigningKey(t, "personal-stays")
	reg := serviceauth.NewRegistry()
	if err := reg.Add(platform.MarketplaceService, key.KID, key.PublicKey()); err != nil {
		t.Fatal(err)
	}
	signer, err := serviceauth.NewSigner(serviceauth.SignerConfig{Service: platform.MarketplaceService, Key: key})
	if err != nil {
		t.Fatal(err)
	}
	verifier, err := serviceauth.NewVerifier(serviceauth.VerifierConfig{Self: platform.PropertyOperationsService, Registry: reg})
	if err != nil {
		t.Fatal(err)
	}
	const prefix = "/internal/v1/property-operations/personal"
	const bookings = prefix + "/customer-shortlet-bookings"
	listing, price, stay := ids.New(), ids.New(), ids.New()
	var account, mode, sourceKey atomic.Value
	var nights, commits, cancels, clock atomic.Int64
	var sourceBookings sync.Map
	var raceCommits atomic.Int64
	entered, release := make(chan string, 2), make(chan struct{})
	mode.Store("CLEAR")
	owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, err := verifier.Verify(r.Context(), strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		d := p.Delegation
		if err != nil || p.Service != platform.MarketplaceService || d.ActorDomain != platform.DomainMarketplace || d.ActorID.IsZero() || !d.OrganizationID.IsZero() {
			t.Error("unsigned or incorrectly scoped Owner call")
			w.WriteHeader(403)
			return
		}
		reply := func(status int, data any) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			if status >= 400 {
				data = map[string]any{"error": map[string]any{"code": data, "message": "Source refused."}}
			} else {
				data = map[string]any{"data": data}
			}
			if err := json.NewEncoder(w).Encode(data); err != nil {
				t.Error(err)
			}
		}
		var body map[string]any
		if r.Method == "POST" {
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
				return
			}
		}
		primary := account.Load().(ids.ID)
		if d.ActorID != primary {
			reply(404, "BOOKING_NOT_FOUND")
			return
		}
		receipt := map[string]any{"id": stay, "listing_id": listing, "customer_ref_id": primary, "check_in": "2031-02-01", "check_out": "2031-02-03", "guests": 2,
			"status": "PENDING_PAYMENT", "pricing_version_id": price, "total_minor": 40000, "currency": "NGN", "version": 2,
			"payment_collection": "PLATFORM", "guest_list": []string{"PRIVATE_GUEST"}, "access_grant_ref": "PRIVATE_REF"}
		key := r.Header.Get("Idempotency-Key")
		switch r.Method + " " + r.URL.Path {
		case "GET " + prefix + "/listings/" + listing.String() + "/shortlet/customer-calendar":
			nights.Add(1)
			if r.URL.RawQuery != "from=2031-02-01&to=2031-02-02" {
				t.Errorf("wrong date range %s", r.URL.RawQuery)
			}
			end := "AVAILABLE"
			if mode.Load() == "BLOCKED" {
				end = "HOLD"
			}
			reply(200, []map[string]string{{"day": "2031-02-01", "status": "AVAILABLE"}, {"day": "2031-02-02", "status": end}})
		case "POST " + prefix + "/listings/" + listing.String() + "/cost-preview":
			if body["check_in"] != "2031-02-01T00:00:00Z" || body["check_out"] != "2031-02-03T00:00:00Z" {
				t.Error("wrong cost dates")
			}
			reply(200, map[string]any{"listing_id": listing, "pricing_version_id": price, "cost": map[string]any{"transaction_type": "SHORT_LET", "nights": 2, "currency": "NGN", "upfront_total_minor": 40000}})
		case "POST " + bookings:
			primaryGuest := body["guest_list"].([]any)[0].(map[string]any)
			exp := body["expected_price"].(map[string]any)
			if key == "" || body["listing_id"] != listing.String() || body["guests"] != float64(2) || body["check_in"] != "2031-02-01" || body["check_out"] != "2031-02-03" ||
				primaryGuest["primary"] != true || primaryGuest["customer_ref_id"] != primary.String() || primaryGuest["display_name"] != "Test guest" || len(primaryGuest) != 3 ||
				exp["pricing_version_id"] != price.String() || exp["currency"] != "NGN" || exp["total_minor"] != float64(40000) {
				t.Error("wrong source terms, verification, key or guest identity")
			}
			if mode.Load() == "STALE" {
				reply(409, "STAY_PRICE_CHANGED")
				return
			}
			if mode.Load() == "RACE" {
				// Stop both requests inside the source, before either caller
				// can persist a local receipt. The source deduplicates by key.
				id, loaded := sourceBookings.LoadOrStore(key, ids.New())
				if !loaded {
					raceCommits.Add(1)
				}
				entered <- body["external_ref"].(string)
				select {
				case <-release:
				case <-r.Context().Done():
					return
				}
				receipt["id"] = id
				reply(201, receipt)
				return
			}
			if sourceKey.CompareAndSwap(nil, key) {
				commits.Add(1)
			}
			if sourceKey.Load() != key {
				t.Error("more than one source booking key")
			}
			if mode.Load() == "UNKNOWN" {
				reply(503, "SOURCE_TIMEOUT")
				return
			}
			reply(201, receipt)
		case "GET " + bookings + "/" + stay.String():
			if mode.Load() == "WRONG_GUEST" {
				receipt["customer_ref_id"] = ids.New()
			}
			reply(200, receipt)
		case "POST " + bookings + "/" + stay.String() + "/action":
			if key == "" || len(body) != 1 || body["action"] != "CANCEL" {
				t.Error("unexpected guest mutation")
			}
			cancels.Add(1)
			receipt["status"], receipt["cancelled_by"] = "CANCELLED", "GUEST"
			reply(200, receipt)
		default:
			t.Errorf("unscoped path %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer owner.Close()
	k := domaintest.New(t, platform.MarketplaceService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App {
		rt.Cfg.Loader = config.FromMap(map[string]string{"PROPERTY_OPERATIONS_SERVICE_URL": owner.URL})
		rt.Cfg.OwnerURL, rt.Cfg.BusinessURL = "", ""
		rt.Cfg.Identity.Signer = signer
		rt.Now = func() time.Time { return time.Now().Add(time.Duration(clock.Load())) }
		app, err := customer.Configure(rt)
		if err != nil {
			t.Fatal(err)
		}
		return app
	})
	guest, other := k.Account("guest@stay.test"), k.Account("other@stay.test")
	account.Store(guest)
	post := func(actor ids.ID, path, key string, body any, want int) domaintest.Response {
		t.Helper()
		r := k.Actor(actor, "POST", stays+path, key, body)
		if r.Status != want {
			t.Fatalf("%s got %d want %d %s", path, r.Status, want, r.Raw)
		}
		return r
	}
	terms := map[string]any{"listing_id": listing, "check_in": "2031-02-01", "check_out": "2031-02-03", "guests": 2}
	post(guest, "/quote?source=BUSINESS", "bad-origin", terms, 400)
	mode.Store("BLOCKED")
	post(guest, "/quote", "unavailable", terms, 409)
	mode.Store("CLEAR")
	offer := post(guest, "/quote", "quote", terms, 201)
	if offer.Data()["expected_price"].(map[string]any)["total_minor"] != float64(40000) || string(post(guest, "/quote", "quote", terms, 201).Raw) != string(offer.Raw) || nights.Load() != 2 {
		t.Fatal("price or replay mismatch")
	}
	q := offer.Data()["quote_id"]
	book := map[string]any{"quote_id": q}
	post(other, "/bookings", "book", book, 404)
	post(guest, "/bookings", "bad-guest", map[string]any{"quote_id": q, "verification_status": "VERIFIED"}, 400)
	post(guest, "/bookings", "bad-dates", map[string]any{"quote_id": q, "check_in": "2031-02-02"}, 400)
	if _, err := k.RT.Pool.Exec(t.Context(), `UPDATE personal_stay_quotes SET guests=1 WHERE id=$1`, q); err == nil {
		t.Fatal("changed accepted guest count")
	}
	expired := post(guest, "/quote", "expires", terms, 201).Data()["quote_id"]
	clock.Store(int64(11 * time.Minute))
	post(guest, "/bookings", "expired", map[string]any{"quote_id": expired}, 409)
	clock.Store(0)
	mode.Store("STALE")
	post(guest, "/bookings", "stale", book, 409)
	mode.Store("UNKNOWN")
	post(guest, "/bookings", "book", book, 503)
	mode.Store("CLEAR")
	booked := post(guest, "/bookings", "book", book, 201)
	if string(post(guest, "/bookings", "book", book, 201).Raw) != string(booked.Raw) || booked.Data()["id"] != stay.String() || booked.Data()["status"] != "PENDING_PAYMENT" || strings.Contains(string(booked.Raw), "PRIVATE_") {
		t.Fatal("booking replay or guest redaction mismatch")
	}
	post(guest, "/bookings", "new-key", book, 409)
	if commits.Load() != 1 {
		t.Fatal("duplicate source booking")
	}
	path := "/bookings/" + stay.String()
	if k.Actor(other, "GET", stays+path, "", nil).Status != 404 {
		t.Fatal("foreign booking read")
	}
	mode.Store("WRONG_GUEST")
	if k.Actor(guest, "GET", stays+path, "", nil).Status != 404 {
		t.Fatal("trusted a mismatched Owner receipt")
	}
	mode.Store("CLEAR")
	if k.Actor(guest, "GET", stays+path, "", nil).Status != 200 {
		t.Fatal("own booking missing")
	}
	post(other, path+"/cancel", "cancel", struct{}{}, 404)
	post(guest, path+"/cancel", "forged", map[string]any{"action": "UPDATE_VERIFICATION"}, 400)
	cancel := post(guest, path+"/cancel", "cancel", struct{}{}, 200)
	if cancel.Data()["status"] != "CANCELLED" || string(post(guest, path+"/cancel", "cancel", struct{}{}, 200).Raw) != string(cancel.Raw) || cancels.Load() != 1 {
		t.Fatal("guest cancellation replay mismatch")
	}
	t.Run("different_request_keys_one_source_booking", func(t *testing.T) {
		qid := post(guest, "/quote", "race-quote", terms, 201).Data()["quote_id"].(string)
		mode.Store("RACE")
		body := map[string]any{"quote_id": qid}
		results := make(chan domaintest.Response, 2)
		for _, k1 := range []string{"race-a", "race-b"} {
			go func() { results <- k.Actor(guest, "POST", stays+"/bookings", k1, body) }()
		}
		for range 2 {
			select {
			case ref := <-entered:
				if ref != "marketplace:"+qid {
					t.Error("wrong source booking reference")
				}
			case <-time.After(5 * time.Second):
				close(release)
				t.Fatal("both requests must reach the source before either receipt")
			}
		}
		close(release)
		first, second := <-results, <-results
		if first.Status == 409 {
			first, second = second, first
		}
		if first.Status != 201 || second.Status != 409 || raceCommits.Load() != 1 {
			t.Fatalf("concurrent statuses %d and %d, source bookings %d", first.Status, second.Status, raceCommits.Load())
		}
		var bound string
		var successes int
		err := k.RT.Pool.QueryRow(t.Context(), `SELECT booking_id::text,
		 (SELECT count(*) FROM idempotency_records WHERE scope='personal_stay.book'
		   AND idempotency_key IN ('race-a','race-b') AND status='COMPLETED' AND response_code=201)
		 FROM personal_stay_quotes WHERE id=$1 AND account_id=$2`, qid, guest).Scan(&bound, &successes)
		if err != nil || bound != first.Data()["id"] || successes != 1 {
			t.Fatalf("persisted receipt mismatch, count=%d err=%v", successes, err)
		}
	})
}
