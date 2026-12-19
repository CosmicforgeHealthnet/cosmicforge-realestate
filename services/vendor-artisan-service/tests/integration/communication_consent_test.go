package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/catalogue"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func TestCommunicationConsent(t *testing.T) {
	ctx := t.Context()
	k := domaintest.New(t, platform.ArtisanService, migrations.FS, usecases.New)
	seed, e := catalogue.Open()
	if e != nil {
		t.Fatal(e)
	}
	if _, e = seed.Apply(ctx, k.RT.Pool); e != nil {
		t.Fatal(e)
	}
	buyer := ids.New()
	booking := seedRentalOperator(t, k, buyer, time.Now().UTC().Add(time.Hour), map[string]map[string]any{})
	var owner ids.ID
	if e = k.RT.Pool.QueryRow(ctx, `SELECT worker_id FROM artisan_service_slots`).Scan(&owner); e != nil {
		t.Fatal(e)
	}

	ref := ids.New()
	var offline atomic.Bool
	meet := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if offline.Load() {
			w.WriteHeader(503)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "POST /v1/conversations", "GET /v1/conversations/" + ref.String():
			_ = json.NewEncoder(w).Encode(map[string]any{"conversationId": ref, "lifecycleState": "ACTIVE"})
		case "POST /v1/conversations/" + ref.String() + "/members":
			var body map[string]string
			if json.NewDecoder(r.Body).Decode(&body) != nil {
				t.Error("missing principal")
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"principalId": body["principalId"], "state": "ACTIVE"})
		default:
			t.Errorf("unexpected CF Meet request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(400)
		}
	}))
	defer meet.Close()
	principals, _ := json.Marshal(map[string]ids.ID{"marketplace:" + buyer.String(): ids.New(), "artisan:" + owner.String(): ids.New()})
	k.RT.Cfg.Loader = config.FromMap(map[string]string{"APP_ENV": "test", "PROVIDER_CFMEET_API_BASE_URL": meet.URL, "PROVIDER_CFMEET_API_CREDENTIAL": "test-meet", "PROVIDER_CFMEET_ACTING_PRINCIPAL_ID": ids.New().String(), "PROVIDER_CFMEET_PRINCIPALS": string(principals)})
	k.App = usecases.New(k.RT)
	k.Server = httptest.NewServer(k.RT.Handler(k.App))
	defer k.Server.Close()

	const base = "/communications/contexts"
	who := func(id ids.ID, method, tail string, b any) domaintest.Response {
		if id == owner {
			return k.Actor(id, method, base+tail, ids.New().String(), b)
		}
		return k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: id}, method, "/vendor-artisan"+base+tail, ids.New().String(), b)
	}
	check := func(r domaintest.Response, status int) map[string]any {
		t.Helper()
		if r.Status != status {
			t.Fatalf("expected %d, received %d %s", status, r.Status, r.Raw)
		}
		if strings.Contains(string(r.Raw), "@") || strings.Contains(string(r.Raw), "principal_id") || strings.Contains(string(r.Raw), "join_url") {
			t.Fatal("unmasked communication", string(r.Raw))
		}
		return r.Data()
	}
	res := map[string]any{"resource_id": booking, "resource_type": "JOB"}
	customer := check(who(buyer, "POST", "", res), 202)
	provider := check(who(owner, "POST", "", res), 202)
	path := "/" + customer["id"].(string)
	post := func(id ids.ID, grant, peer any, v int, voice, video, direct bool) domaintest.Response {
		return who(id, "POST", path+"/consent", map[string]any{"grant_id": grant, "peer_grant_id": peer, "consent_version": v, "voice": voice, "video": video, "direct_exchange": direct})
	}
	a, b := customer["grant_id"], provider["grant_id"]
	check(post(buyer, a, b, 0, true, true, true), 404)
	if e = k.App.Sweep(ctx); e != nil {
		t.Fatal(e)
	}
	history := func(id ids.ID, count int) {
		t.Helper()
		r := who(id, "GET", "", nil)
		items := check(r, 200)["items"].([]any)
		if len(items) != count || strings.Contains(string(r.Raw), ref.String()) {
			t.Fatal("history scope", string(r.Raw))
		}
	}
	history(owner, 1)
	history(buyer, 1)
	history(ids.New(), 0)
	check(who(buyer, "GET", "?before=bad", nil), 400)
	check(who(buyer, "GET", "?before="+a.(string), nil), 200)
	check(post(buyer, b, a, 0, true, true, true), 404)
	check(post(buyer, a, ids.New(), 0, true, true, true), 404)
	check(post(ids.New(), a, b, 0, true, true, true), 404)
	verify := func(id ids.ID, voice, video bool, mode string) {
		t.Helper()
		out := check(who(id, "GET", path, nil), 200)
		if out["contact_mode"] != mode || out["voice_permitted"] != voice || out["video_permitted"] != video || out["conversation_ref"] != ref.String() || out["history_authority"] != "CF_MEET" {
			t.Fatal(out)
		}
	}
	verify(owner, false, false, "MASKED")
	check(post(buyer, a, b, 0, true, false, true), 202)
	verify(owner, false, false, "MASKED")
	check(post(owner, b, a, 0, true, true, false), 202)
	verify(buyer, true, false, "MASKED")
	check(post(owner, b, a, 0, true, true, true), 409)
	check(post(owner, b, a, 1, false, true, true), 202)
	verify(buyer, false, false, "EXCHANGE_IN_CF_MEET")
	check(post(buyer, a, b, 1, true, true, true), 202)
	verify(owner, false, true, "EXCHANGE_IN_CF_MEET")
	offline.Store(true)
	check(who(owner, "GET", path, nil), 503)
	check(post(owner, b, a, 2, true, true, true), 503)
	check(post(buyer, a, b, 2, false, false, false), 202)
	offline.Store(false)
	verify(owner, false, false, "MASKED")
	check(post(buyer, a, b, 3, true, true, true), 202)
	verify(owner, false, true, "EXCHANGE_IN_CF_MEET")
	if _, e = k.RT.Pool.Exec(ctx, `UPDATE provider_communication_grants SET expires_at=now()-interval '1 second' WHERE id=$1`, a); e != nil {
		t.Fatal(e)
	}
	check(who(buyer, "GET", path, nil), 404)
	history(buyer, 0)
	verify(owner, false, false, "MASKED")
	if _, e = k.RT.Pool.Exec(ctx, `UPDATE artisan_service_bookings SET visit_state='COMPLETED' WHERE id=$1`, booking); e != nil {
		t.Fatal(e)
	}
	check(who(owner, "GET", path, nil), 404)
	history(owner, 0)
}
