package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// verificationDouble is a contract double of the Verification case API.
type verificationDouble struct {
	mu      sync.Mutex
	status  string
	subject ids.ID
	id      ids.ID
}

func (v *verificationDouble) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	v.mu.Lock()
	defer v.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if r.Method == http.MethodPost && r.URL.Path == "/internal/v1/verifications" {
		var body struct {
			Subject struct {
				ID ids.ID `json:"subject_id"`
			} `json:"subject"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		v.id, v.subject, v.status = ids.New(), body.Subject.ID, "PROCESSING"
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"verification_id": v.id}})
		return
	}
	exp := time.Now().UTC().Add(365 * 24 * time.Hour)
	_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"verification_id": v.id, "status": v.status, "expires_at": exp, "subject": map[string]any{"subject_domain": "artisan", "subject_id": v.subject}}})
}

// TestArtisanDirectoryFindsVerifiedListedArtisans covers S11-03 at the
// artisan service: a trade profile (trades, regions, skills, availability,
// call-out fee) and a Verification Service trade credential; search (signed,
// for PM, owner and Business) returns only verified, listed, available
// artisans with their completed-work counts and no contact details; changing
// trades under a credential is refused; the account-status route stays with
// Business and Admin.
func TestArtisanDirectoryFindsVerifiedListedArtisans(t *testing.T) {
	vd := &verificationDouble{}
	vs := httptest.NewServer(vd)
	t.Cleanup(vs.Close)
	k := domaintest.New(t, platform.ArtisanService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App {
		c, err := httpx.NewClient(httpx.ClientConfig{BaseURL: vs.URL, Audience: string(platform.VerificationService), Tokens: rt.Cfg.Identity.Signer, MaxAttempts: 1})
		if err != nil {
			t.Fatal(err)
		}
		return usecases.NewWithVerification(rt, c)
	})
	plumber, painter := k.Account("plumber@artisan.test"), k.Account("painter@artisan.test")
	profile := func(id ids.ID, key string, trades []string, listed bool) map[string]any {
		r := k.Actor(id, "PUT", "/profile", key, map[string]any{"display_name": "Trade " + trades[0], "trades": trades, "regions": []string{"NG-LA"}, "skills": []string{"pipe-fitting"},
			"availability": "AVAILABLE", "callout_fee_minor": 1500000, "fee_currency": "NGN", "listed": listed})
		if r.Status != 200 {
			t.Fatalf("profile %d %s", r.Status, r.Raw)
		}
		return r.Data()
	}
	if r := k.Actor(plumber, "PUT", "/profile", "bad", map[string]any{"display_name": "X Y", "trades": []string{"ASTROLOGY"}}); r.Status != 400 {
		t.Fatalf("unknown trade %d", r.Status)
	}
	if p := profile(plumber, "p1", []string{"PLUMBING"}, true); p["state"] != "UNVERIFIED" {
		t.Fatalf("profile %v", p)
	}
	profile(painter, "q1", []string{"PAINTING"}, true)
	search := func(caller platform.Service, q string) []any {
		r := k.Service(caller, ids.New(), "GET", "/artisans/search?"+q, "", nil)
		if r.Status != 200 {
			t.Fatalf("search %s %d %s", q, r.Status, r.Raw)
		}
		items, _ := r.Data()["items"].([]any)
		return items
	}
	if len(search(platform.PropertyManagerService, "")) != 0 {
		t.Fatal("an unverified artisan is not found")
	}
	if r := k.Actor(plumber, "POST", "/profile/verification", "v1", map[string]any{"media_id": ids.New()}); r.Status != 202 || r.Data()["state"] != "PENDING" {
		t.Fatalf("verification %d %s", r.Status, r.Raw)
	}
	vd.mu.Lock()
	vd.status = "VERIFIED"
	vd.mu.Unlock()
	if r := k.Actor(plumber, "POST", "/profile/verification/refresh", "v2", nil); r.Status != 200 || r.Data()["profile"].(map[string]any)["state"] != "VERIFIED" {
		t.Fatalf("refresh %d %s", r.Status, r.Raw)
	}
	got := search(platform.PropertyManagerService, "trade=PLUMBING&region=NG-LA&skill=pipe-fitting")
	if len(got) != 1 || got[0].(map[string]any)["account_id"] != plumber.String() || strings.Contains(string(mustJSON(got)), "@") {
		t.Fatalf("verified plumber without contact details %v", got)
	}
	public := k.Service(platform.MarketplaceService, ids.Nil, "GET", "/vendor-artisan/artisans?trade=PLUMBING&region=NG-LA", "", nil)
	if public.Status != 200 || len(public.Items()) != 1 || strings.Contains(string(public.Raw), plumber.String()) {
		t.Fatalf("Marketplace directory response leaked the account or omitted the profile: %d %s", public.Status, public.Raw)
	}
	if _, ok := public.Items()[0].(map[string]any)["profile_id"]; !ok {
		t.Fatal("Marketplace directory requires a public profile identity")
	}
	if r := k.Service(platform.MarketplaceService, ids.Nil, "GET", "/artisans/search", "", nil); r.Status != 403 {
		t.Fatalf("Marketplace accessed the legacy directory with status %d", r.Status)
	}
	if len(search(platform.IndividualOwnerService, "trade=PAINTING")) != 0 || len(search(platform.BusinessOperationsService, "region=GH")) != 0 {
		t.Fatal("filters")
	}
	if r := k.Actor(plumber, "PUT", "/profile", "p2", map[string]any{"display_name": "Trade PLUMBING", "trades": []string{"ELECTRICAL"}, "regions": []string{"NG-LA"}, "listed": true}); r.Status != 409 {
		t.Fatalf("trades under a credential: %d", r.Status)
	}
	profile(plumber, "p3", []string{"PLUMBING"}, true)
	if r := k.Actor(plumber, "PUT", "/profile", "p4", map[string]any{"display_name": "Trade PLUMBING", "trades": []string{"PLUMBING"}, "regions": []string{"NG-LA"}, "availability": "UNAVAILABLE", "listed": true}); r.Status != 200 {
		t.Fatalf("availability %d", r.Status)
	}
	if len(search(platform.PropertyManagerService, "trade=PLUMBING")) != 0 {
		t.Fatal("an unavailable artisan is not offered")
	}
	if r := k.Service(platform.PropertyManagerService, ids.New(), "POST", "/accounts/"+plumber.String()+"/status", "s1", map[string]any{"status": "SUSPENDED", "reason": "Not allowed"}); r.Status != 403 {
		t.Fatalf("PM cannot change artisan accounts: %d", r.Status)
	}
}

func mustJSON(v any) []byte { b, _ := json.Marshal(v); return b }
