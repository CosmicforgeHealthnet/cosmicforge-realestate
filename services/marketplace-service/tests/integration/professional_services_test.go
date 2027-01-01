package integration

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/marketplace-service/internal/customer"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/marketplace-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// TestCustomersReachProfessionals: anyone may look for a listed service;
// only a signed-in customer acts, and always as themselves.
func TestCustomersReachProfessionals(t *testing.T) {
	var to atomic.Value
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { to.Load().(http.Handler).ServeHTTP(w, r) }))
	t.Cleanup(front.Close)
	k := domaintest.New(t, platform.MarketplaceService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App {
		c, err := httpx.NewClient(httpx.ClientConfig{BaseURL: front.URL, Audience: string(platform.ProfessionalServicesService), Tokens: rt.Cfg.Identity.Signer, MaxAttempts: 1})
		if err != nil {
			t.Fatal(err)
		}
		return customer.NewWith(rt, customer.Deps{Professionals: c})
	})
	remote, _ := k.NewRecorder(platform.ProfessionalServicesService, func(domaintest.Call) (int, any) { return 200, map[string]any{"items": []any{}} })
	to.Store(http.Handler(remote))
	first, other := signedIn(k, "ada@customer.test"), signedIn(k, "ben@customer.test")
	ada := first.Account
	if r := k.Actor(ids.Nil, "GET", "/professional-services/offerings?service=TITLE_SEARCH", "", nil); r.Status != 200 {
		t.Fatalf("discovery %d %s", r.Status, r.Raw)
	}
	if p := remote.Calls()[0]; p.Caller != platform.MarketplaceService || !p.Actor.IsZero() || p.Path != "/internal/v1/professionals/offerings" || p.Query != "service=TITLE_SEARCH" {
		t.Fatalf("discovery call %+v", p)
	}
	if r := k.Actor(ids.Nil, "GET", "/professional-services/client/mandates", "", nil); r.Status != 401 {
		t.Fatalf("anonymous client %d %s", r.Status, r.Raw)
	}
	if len(remote.Calls()) != 1 {
		t.Fatal("an anonymous request was passed on")
	}
	keys := map[string]bool{}
	for _, person := range []domainkit.LinkActor{first, other} {
		who := person.Account
		if r := k.ActorSession(who, person.Session, "POST", "/professional-services/client/quotes/"+ids.New().String()+"/accept", "same-key", map[string]any{"digest": "x"}); r.Status != 200 {
			t.Fatalf("accept %d %s", r.Status, r.Raw)
		}
		calls := remote.Calls()
		p := calls[len(calls)-1]
		if p.Actor != who || !p.Org.IsZero() || keys[p.Key] {
			t.Fatalf("acted as %+v", p)
		}
		keys[p.Key] = true
	}
	// An old sign-in reads and asks, but binds nobody until the customer
	// confirms who they are.
	if _, err := k.RT.Pool.Exec(t.Context(), `UPDATE auth_sessions SET created_at=created_at-interval '1 hour',step_up_at=NULL WHERE account_id=$1`, ada); err != nil {
		t.Fatal(err)
	}
	passed := len(remote.Calls())
	for _, path := range []string{"/quotes/%/accept", "/tenders/%/award", "/approvals/%/decide", "/charges/%/answer", "/external-payments/%/confirm", "/mandates/%/terminate"} {
		if r := k.ActorSession(ada, first.Session, "POST", "/professional-services/client"+strings.Replace(path, "%", ids.New().String(), 1), "old-"+path[1:4]+"-key", map[string]any{"digest": "x"}); r.Status != 403 || !strings.Contains(string(r.Raw), "STEP_UP_REQUIRED") {
			t.Fatalf("%s with an old sign-in: %d %s", path, r.Status, r.Raw)
		}
	}
	if n := len(remote.Calls()); n != passed {
		t.Fatalf("%d unconfirmed steps were passed on", n-passed)
	}
	if r := k.Actor(ada, "GET", "/professional-services/client/mandates", "", nil); r.Status != 200 {
		t.Fatalf("reading with an old sign-in %d %s", r.Status, r.Raw)
	}
	// A customer never claims to own a property or to run a project they do not.
	home, before := ids.New(), len(remote.Calls())
	for _, m := range []map[string]any{{"property_ref": home, "party_role": "OWNER"}, {"sale_ref": home, "party_role": "SELLER"}, {"property_ref": home}, {"project_ref": home, "party_role": "BUYER"}} {
		// Only Property Operations can say whose project it is; without it the
		// claim is refused.
		want := 403
		if m["project_ref"] != nil {
			want = 503
		}
		for _, path := range []string{"/requests", "/tenders", "/tenders/" + home.String() + "/terms"} {
			if r := k.Actor(ada, "POST", "/professional-services/client"+path, ids.New().String(), m); r.Status != want {
				t.Fatalf("%s claim %v: %d %s", path, m, r.Status, r.Raw)
			}
		}
	}
	if len(remote.Calls()) != before {
		t.Fatal("a refused claim was passed on")
	}
	if r := k.Actor(ada, "POST", "/professional-services/client/requests", "buyer", map[string]any{"property_ref": home, "party_role": "BUYER"}); r.Status != 200 {
		t.Fatalf("buyer %d %s", r.Status, r.Raw)
	}
	if r := k.Actor(ada, "POST", "/professional-services/client/charges/"+ids.New().String()+"/pay", "p", nil); r.Status != 409 && r.Status != 503 {
		t.Fatalf("payment without Payment %d %s", r.Status, r.Raw)
	}
}

// TestCustomersReadPassports: a passport is read live from its holder's
// service, for the signed-in customer only, and never for a closed listing.
func TestCustomersReadPassports(t *testing.T) {
	var to atomic.Value
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { to.Load().(http.Handler).ServeHTTP(w, r) }))
	t.Cleanup(front.Close)
	k := domaintest.New(t, platform.MarketplaceService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App {
		c, err := httpx.NewClient(httpx.ClientConfig{BaseURL: front.URL, Audience: string(platform.PropertyOperationsService), Tokens: rt.Cfg.Identity.Signer, MaxAttempts: 1})
		if err != nil {
			t.Fatal(err)
		}
		return customer.NewWith(rt, customer.Deps{Properties: c})
	})
	status := 200
	remote, _ := k.NewRecorder(platform.PropertyOperationsService, func(domaintest.Call) (int, any) { return status, map[string]any{"components": []any{}} })
	to.Store(http.Handler(remote))
	ada, grant, component := k.Account("ada@customer.test"), ids.New().String(), ids.New().String()
	const base = "/internal/v1/property-operations/passports"
	live, closed, property := ids.New(), ids.New(), ids.New()
	for id, state := range map[ids.ID]string{live: "PUBLISHED", closed: "PAUSED"} {
		if _, err := k.RT.Pool.Exec(t.Context(), `INSERT INTO owner_listings(listing_id,property_id,status,version_no,last_occurred_at) VALUES($1,$2,$3,1,now())`, id, property, state); err != nil {
			t.Fatal(err)
		}
	}
	for _, x := range []struct {
		who    ids.ID
		path   string
		status int
		sent   string
	}{
		{ids.Nil, "/listings/" + live.String() + "/passport?source=OWNER", 200, base + "/public/individual-owner/" + property.String()},
		{ids.Nil, "/listings/" + closed.String() + "/passport?source=OWNER", 404, ""},
		{ids.Nil, "/passports/" + grant, 401, ""},
		{ada, "/passports/" + grant, 200, base + "/shared/" + grant},
		{ada, "/passports/" + grant + "/components/" + component + "/report", 200, base + "/shared/" + grant + "/components/" + component + "/report"},
	} {
		before := len(remote.Calls())
		if r := k.Actor(x.who, "GET", x.path, "", nil); r.Status != x.status {
			t.Fatalf("%s: %d %s", x.path, r.Status, r.Raw)
		}
		calls := remote.Calls()[before:]
		if x.sent == "" && len(calls) != 0 || x.sent != "" && (len(calls) != 1 || calls[0].Path != x.sent || calls[0].Actor != x.who) {
			t.Fatalf("%s sent %+v", x.path, calls)
		}
	}
	status = 404 // the grant ended
	if r := k.Actor(ada, "GET", "/passports/"+grant, "", nil); r.Status != 404 {
		t.Fatalf("ended grant: %d %s", r.Status, r.Raw)
	}
}
