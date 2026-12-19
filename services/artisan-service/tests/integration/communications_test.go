package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func communicationFixture(t *testing.T, buyer ids.ID) {
	account, principal, ref := ids.New(), ids.New(), ids.New()
	var opens, deletes atomic.Int32
	var firstKey atomic.Value
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-meet" || r.Header.Get("CF-Acting-Principal") != account.String() {
			t.Error("missing service principal")
		}
		base := "/v1/conversations/" + ref.String()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == "POST" && r.URL.Path == "/v1/conversations":
			var body map[string]any
			if json.NewDecoder(r.Body).Decode(&body) != nil || len(body) != 2 || body["contextClass"] != "TRANSACTION" {
				t.Error("unexpected context data")
			}
			raw, _ := json.Marshal(body)
			if strings.Contains(string(raw), buyer.String()) {
				t.Error("account sent to CF Meet")
			}
			key := r.Header.Get("Idempotency-Key")
			if opens.Add(1) == 1 {
				firstKey.Store(key)
				w.WriteHeader(503)
				return
			}
			if key == "" || key != firstKey.Load() {
				t.Error("changed remote key")
			}
		case r.Method == "GET" && r.URL.Path == base:
		case r.Method == "POST" && r.URL.Path == base+"/members":
			var body map[string]string
			if json.NewDecoder(r.Body).Decode(&body) != nil || body["principalId"] != principal.String() || body["role"] != "MEMBER" {
				t.Error("incorrect member")
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"principalId": principal, "state": "ACTIVE"})
			return
		case r.Method == "DELETE" && r.URL.Path == base+"/members/"+principal.String() && r.URL.Query().Get("reason") == "BUSINESS_ACCESS_REVOKED":
			if deletes.Add(1) == 1 {
				w.WriteHeader(503)
				return
			}
			w.WriteHeader(204)
			return
		default:
			t.Error("unexpected CF Meet request")
			w.WriteHeader(400)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"conversationId": ref, "lifecycleState": "ACTIVE"})
	}))
	t.Cleanup(server.Close)
	t.Setenv("APP_ENV", "test")
	t.Setenv("PROVIDER_CFMEET_API_BASE_URL", server.URL)
	t.Setenv("PROVIDER_CFMEET_API_CREDENTIAL", "test-meet")
	t.Setenv("PROVIDER_CFMEET_ACTING_PRINCIPAL_ID", account.String())
	raw, _ := json.Marshal(map[string]ids.ID{"marketplace:" + buyer.String(): principal})
	t.Setenv("PROVIDER_CFMEET_PRINCIPALS", string(raw))
}

func exerciseCommunications(t *testing.T, k *domaintest.Kit, buyer, lead, other ids.ID, booking string) func() {
	const base = "/communications/contexts"
	who := func(id ids.ID, method, tail string, b any) domaintest.Response {
		return k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: id}, method, "/vendor-artisan"+base+tail, ids.New().String(), b)
	}
	check := func(r domaintest.Response, status int) map[string]any {
		t.Helper()
		if r.Status != status {
			t.Fatalf("expected %d, received %d %s", status, r.Status, r.Raw)
		}
		return r.Data()
	}
	profile, logo := ids.New(), ids.New()
	details := map[string]any{"name": "Field team", "languages": []string{"English", "Yoruba"}, "contact_preference": "IN_APP",
		"logo_media_id": logo, "description": "Building systems", "region": "NG-LA", "hours": "Weekdays", "accessibility": "Text", "terms": "Per visit", "team_size": 20}
	if _, err := k.RT.Pool.Exec(t.Context(), `WITH profile AS (
 INSERT INTO provider_public_profiles(id,workspace_id,role,version,state)
 SELECT $1,workspace_id,'ARTISAN',1,'PUBLISHED' FROM provider_communication_resources WHERE resource_id=$2 AND kind='JOB' RETURNING id
 ), revision AS (
 INSERT INTO provider_profile_revisions(profile_id,version,listing_id,listing_version,category_case_id,policy_id,attributes,digest)
 SELECT p.id,1,r.service_id,r.version,r.category_case_id,r.policy_id,$3,repeat('b',64) FROM profile p
 JOIN artisan_service_bookings b ON b.id=$2 JOIN artisan_service_slots t ON t.id=b.slot_id
 JOIN artisan_service_reviews r ON r.service_id=t.service_id AND r.version=t.service_version RETURNING profile_id)
 INSERT INTO provider_profile_reviews(profile_id,version,admin_case,decision,published_at)
 SELECT profile_id,1,$4,'KEEP',now() FROM revision`, profile, booking, details, ids.New()); err != nil {
		t.Fatal(err)
	}
	resource := map[string]any{"resource_id": booking, "resource_type": "JOB"}
	check(who(ids.New(), "POST", "", resource), 404)
	data := check(who(buyer, "POST", "", resource), 202)
	path := "/" + data["id"].(string)
	if data["state"] != "PENDING_AUTHORITY" || data["conversation_ref"] != nil {
		t.Fatal(data)
	}
	view := who(buyer, "GET", path, nil)
	card := check(view, 200)
	display, ok := card["provider_display"].(map[string]any)
	if !ok || card["contact_mode"] != "MASKED" || display["profile_id"] != profile.String() || display["contact_preference"] != "IN_APP" || display["name"] != "Field team" ||
		display["logo_position"] != float64(0) || !strings.Contains(string(view.Raw), "Yoruba") || strings.Contains(string(view.Raw), logo.String()) || strings.Contains(string(view.Raw), "@") {
		t.Fatal("incorrect contact display", card)
	}
	if _, err := k.RT.Pool.Exec(t.Context(), `UPDATE provider_public_profiles SET state='PAUSED' WHERE id=$1`, profile); err != nil {
		t.Fatal(err)
	}
	if card := check(who(buyer, "GET", path, nil), 200); card["provider_display"] != nil || card["contact_mode"] != "MASKED" {
		t.Fatal("stale profile remained visible")
	}
	check(k.Actor(other, "POST", base, ids.New().String(), resource), 404)
	member := check(k.Actor(lead, "POST", base, ids.New().String(), resource), 202)
	if member["id"] != data["id"] {
		t.Fatal("separate contexts")
	}
	sweep := func() {
		if _, e := k.RT.Pool.Exec(t.Context(), "UPDATE provider_communication_grants SET next_attempt=now()"); e != nil {
			t.Fatal(e)
		}
		if e := k.App.Sweep(t.Context()); e != nil {
			t.Fatal(e)
		}
	}
	sweep()
	if r := check(who(buyer, "GET", path, nil), 200); r["conversation_ref"] != nil || r["state"] != "PENDING_AUTHORITY" {
		t.Fatal("authority outage", r)
	}
	sweep()
	if r := check(who(buyer, "GET", path, nil), 200); r["conversation_ref"] == nil || r["state"] != "ACTIVE" {
		t.Fatal("membership", r)
	}
	if r := check(k.Actor(lead, "GET", base+path, "", nil), 200); r["conversation_ref"] != nil {
		t.Fatal("unmapped principal", r)
	}
	revoke := func(id any) domaintest.Response {
		return who(buyer, "POST", path+"/participants/revoke", map[string]any{"grant_id": id})
	}
	check(revoke(member["grant_id"]), 404)
	check(revoke(data["grant_id"]), 202)
	check(who(buyer, "GET", path, nil), 404)
	for _, want := range []string{"REVOKING", "REVOKED"} {
		sweep()
		var state string
		if e := k.RT.Pool.QueryRow(t.Context(), "SELECT state FROM provider_communication_grants WHERE id=$1", data["grant_id"]).Scan(&state); e != nil || state != want {
			t.Fatal(state, e)
		}
	}
	return func() { check(k.Actor(lead, "GET", base+path, "", nil), 404); sweep() }
}
