package integration

import (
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
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func managerEvent(t *testing.T, typ, aggregate string, id ids.ID, payload map[string]any, at time.Time) events.Envelope {
	e := domaintest.Envelope(t, platform.PropertyManagerService, typ, aggregate, id, payload)
	e.OccurredAt = at
	return e
}

// TestManagerProjectionSearchAndLiveReadback covers S07-04: Marketplace
// projects published managers and offers, ignores stale events, hides
// withdrawn managers, and reads the manager back live before showing prices.
func TestManagerProjectionSearchAndLiveReadback(t *testing.T) {
	var mode atomic.Value
	mode.Store("live")
	pm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
			w.WriteHeader(401)
			return
		}
		switch mode.Load() {
		case "live":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":{"display_name":"Nkem Property Care","offers":[{"from_price_minor":2300000}]}}`))
		case "gone":
			w.WriteHeader(404)
			_, _ = w.Write([]byte(`{"error":{"code":"MANAGER_NOT_FOUND","message":"Manager not found."}}`))
		default:
			w.WriteHeader(503)
		}
	}))
	t.Cleanup(pm.Close)
	live := domaintest.New(t, platform.MarketplaceService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App {
		c, err := httpx.NewClient(httpx.ClientConfig{BaseURL: pm.URL, Audience: string(platform.PropertyManagerService), Tokens: rt.Cfg.Identity.Signer, Timeout: 2 * time.Second, MaxAttempts: 1})
		if err != nil {
			t.Fatal(err)
		}
		return customer.NewWith(rt, customer.Deps{Managers: c})
	})
	h := customer.ManagerHandler(live.RT)
	deliver := func(e events.Envelope) error { return live.Deliver(customer.ManagerConsumer, h, e) }

	profile, version, book, pkg := ids.New(), ids.New(), ids.New(), ids.New()
	t0 := time.Now().UTC().Add(-time.Hour)
	published := map[string]any{"profile_id": profile, "profile_version_id": version, "owner_type": "ACCOUNT", "display_name": "Nkem Property Care",
		"languages": []string{"en", "yo"}, "specialisations": []string{"RESIDENTIAL_LETTINGS"}, "region_codes": []string{"NG-LA"}, "emergency_coverage": true,
		"badges": []string{"IDENTITY_VERIFIED"}, "published_at": t0}
	offer := map[string]any{"profile_id": profile, "package_id": pkg, "package_version_id": ids.New(), "price_book_id": book, "price_book_version_id": ids.New(),
		"service_code": "LONG_LET_MANAGEMENT", "property_category": "RESIDENTIAL", "region_code": "NG-LA", "currency": "NGN", "model": "VOLUME", "interval": "MONTHLY", "from_price_minor": 2_500_000}
	for _, e := range []events.Envelope{
		managerEvent(t, "property_manager.profile.published.v1", "manager_profile", profile, published, t0),
		managerEvent(t, "property_manager.catalogue.published.v1", "price_book", book, offer, t0.Add(time.Minute)),
	} {
		if err := deliver(e); err != nil {
			t.Fatal(err)
		}
	}
	forged := managerEvent(t, "property_manager.profile.published.v1", "manager_profile", ids.New(), published, t0)
	forged.Producer = string(platform.ArtisanService)
	if err := deliver(forged); !events.IsPermanent(err) {
		t.Fatalf("forged producer: %v", err)
	}
	search := func(q string) []any { return live.Actor(ids.Nil, "GET", "/managers"+q, "", nil).Items() }
	if got := search("?region_code=NG-LA&service_code=LONG_LET_MANAGEMENT&language=yo"); len(got) != 1 {
		t.Fatalf("search %v", got)
	}
	for _, q := range []string{"?region_code=NG-AB", "?service_code=INSPECTION", "?max_from_price_minor=100", "?language=fr"} {
		if n := len(search(q)); n != 0 {
			t.Errorf("search %s: %d", q, n)
		}
	}
	// An older publication arriving late changes nothing.
	stale := map[string]any{}
	for k, v := range published {
		stale[k] = v
	}
	stale["display_name"] = "Old Name"
	if err := deliver(managerEvent(t, "property_manager.profile.published.v1", "manager_profile", profile, stale, t0.Add(-time.Hour))); err != nil {
		t.Fatal(err)
	}
	if n := search("")[0].(map[string]any)["display_name"]; n != "Nkem Property Care" {
		t.Fatalf("stale event applied: %v", n)
	}

	// Detail: live readback, 404 propagation, projection fallback when unreachable.
	if r := live.Actor(ids.Nil, "GET", "/managers/"+profile.String(), "", nil).Data(); r["source"] != "LIVE" {
		t.Fatalf("live detail %v", r)
	}
	mode.Store("down")
	if r := live.Actor(ids.Nil, "GET", "/managers/"+profile.String(), "", nil).Data(); r["source"] != "PROJECTION_STALE_POSSIBLE" {
		t.Fatalf("fallback detail %v", r)
	}
	mode.Store("gone")
	if r := live.Actor(ids.Nil, "GET", "/managers/"+profile.String(), "", nil); r.Status != 404 {
		t.Fatalf("withdrawn at source: %d", r.Status)
	}

	// Retired offers and withdrawn profiles leave search.
	if err := deliver(managerEvent(t, "property_manager.catalogue.retired.v1", "price_book", book, map[string]any{"profile_id": profile, "package_id": pkg, "price_book_id": book, "reason": "MANAGER_RETIRED"}, t0.Add(2*time.Minute))); err != nil {
		t.Fatal(err)
	}
	if n := len(search("")); n != 0 {
		t.Fatalf("a manager without live offers is not listed: %d", n)
	}
	if err := deliver(managerEvent(t, "property_manager.catalogue.published.v1", "price_book", book, offer, t0.Add(3*time.Minute))); err != nil {
		t.Fatal(err)
	}
	if err := deliver(managerEvent(t, "property_manager.profile.withdrawn.v1", "manager_profile", profile, map[string]any{"profile_id": profile, "state": "RESTRICTED", "reason": "VERIFICATION_LAPSED"}, t0.Add(4*time.Minute))); err != nil {
		t.Fatal(err)
	}
	if n := len(search("")); n != 0 {
		t.Fatalf("withdrawn manager listed: %d", n)
	}
}
