package integration

import (
	"net/url"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// TestVerifiedRatingsAndAdminDecidedComplaints covers S14-04/05: only the
// source party of an accepted mandate rates the manager, once; Admin hides
// a rating; complaints are filed by the source party and decided by
// admin-service only; an upheld complaint can restrict the manager's public
// profile; the manager appeals once and an overturned appeal lifts the
// restriction; every decision is kept in an append-only history.
func TestVerifiedRatingsAndAdminDecidedComplaints(t *testing.T) {
	k, fake := firmKit(t)
	mgr, profile, _, _ := publishedManager(t, k, fake, "trust@pm.test")
	owner := ids.New()
	assignment, property := ids.New(), ids.New()
	ends := time.Now().UTC().Add(60 * 24 * time.Hour)
	if err := k.Deliver(delegationConsumer(), delegationHandler(k.Kit), ownerEvent(t, "manager.assignment.created.v1", assignment, assignmentPayload(assignment, property, mgr, "ACTIVE", 1, ends))); err != nil {
		t.Fatal(err)
	}
	proposed := ids.New()
	if err := k.Deliver(delegationConsumer(), delegationHandler(k.Kit), ownerEvent(t, "manager.assignment.created.v1", proposed, assignmentPayload(proposed, ids.New(), mgr, "PROPOSED", 1, ends))); err != nil {
		t.Fatal(err)
	}
	admin := serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: ids.New()}

	// Ratings: verified relationship only, once.
	if r := ownerCall(k, owner, "POST", "/manager-ratings", "rt-1", map[string]any{"assignment_id": assignment, "score": 4, "comment": "Responsive"}); r.Status != 201 {
		t.Fatalf("rating %d %s", r.Status, r.Raw)
	}
	if r := ownerCall(k, owner, "POST", "/manager-ratings", "rt-2", map[string]any{"assignment_id": assignment, "score": 1}); r.Status != 409 || errCode(r) != "ALREADY_RATED" {
		t.Fatalf("second rating %d %s", r.Status, r.Raw)
	}
	if r := ownerCall(k, owner, "POST", "/manager-ratings", "rt-3", map[string]any{"assignment_id": proposed, "score": 5}); r.Status != 422 || errCode(r) != "NO_VERIFIED_RELATIONSHIP" {
		t.Fatalf("rating without an accepted mandate %d %s", r.Status, r.Raw)
	}
	if r := k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: ids.New()}, "POST", "/manager-ratings", "rt-4",
		map[string]any{"assignment_id": assignment, "score": 5}); r.Status != 403 {
		t.Fatalf("marketplace rating %d", r.Status)
	}
	ratings := k.Actor(mgr, "GET", "/ratings", "", nil).Data()
	if ratings["published_count"].(float64) != 1 || ratings["average"].(float64) != 4 {
		t.Fatalf("ratings %v", ratings)
	}
	satisfied := false
	for _, x := range k.Actor(mgr, "GET", "/performance", "", nil).Data()["metrics"].([]any) {
		if mt := x.(map[string]any); mt["key"] == "satisfaction" {
			satisfied = mt["status"] == "MEASURED" && mt["value"].(float64) == 4 && mt["sample_size"].(float64) == 1
		}
	}
	if !satisfied {
		t.Fatal("performance satisfaction must come from the verified rating")
	}

	// Complaints: filed by the source, decided by admin-service only.
	c := ownerCall(k, owner, "POST", "/manager-complaints", "cm-1", map[string]any{"assignment_id": assignment, "category": "CONDUCT", "description": "Entered the flat without notice"})
	if c.Status != 201 || c.Data()["state"] != "OPEN" {
		t.Fatalf("complaint %d %s", c.Status, c.Raw)
	}
	cid := c.Data()["id"].(string)
	decision := map[string]any{"decision": "UPHELD", "restrict": true, "note": "Entry without notice confirmed"}
	if r := ownerCall(k, owner, "POST", "/admin/manager-complaints/"+cid+"/decision", "cd-owner", decision); r.Status != 403 {
		t.Fatalf("the owner service decided a complaint: %d", r.Status)
	}
	if l := k.ServiceAs(platform.AdminService, admin, "GET", "/admin/manager-complaints", "", nil).Items(); len(l) != 1 {
		t.Fatalf("admin queue %v", l)
	}
	if r := k.ServiceAs(platform.AdminService, admin, "POST", "/admin/manager-complaints/"+cid+"/decision", "cd-1", decision); r.Status != 200 || r.Data()["state"] != "UPHELD" {
		t.Fatalf("decision %d %s", r.Status, r.Raw)
	}
	if s := k.scalar(`SELECT state||':'||coalesce(restricted_reason,'') FROM manager_profiles WHERE id=$1`, profile); s != "RESTRICTED:COMPLAINT_UPHELD" {
		t.Fatalf("profile after an upheld complaint %v", s)
	}

	// One appeal; overturning lifts the restriction.
	if r := k.Actor(mgr, "POST", "/complaints/"+cid+"/appeal", "ap-1", map[string]any{"note": "I had the tenant's written consent"}); r.Status != 200 || r.Data()["state"] != "APPEALED" {
		t.Fatalf("appeal %d %s", r.Status, r.Raw)
	}
	if r := k.Actor(mgr, "POST", "/complaints/"+cid+"/appeal", "ap-2", map[string]any{"note": "Again"}); r.Status != 409 {
		t.Fatalf("second appeal %d", r.Status)
	}
	if r := k.Actor(k.Account("not-mine@pm.test"), "POST", "/complaints/"+cid+"/appeal", "ap-3", map[string]any{"note": "Not my complaint"}); r.Status != 404 {
		t.Fatalf("another manager appealed: %d", r.Status)
	}
	od := k.ServiceAs(platform.AdminService, admin, "POST", "/admin/manager-complaints/"+cid+"/appeal-decision", "ad-1", map[string]any{"decision": "OVERTURNED", "note": "Consent evidenced"})
	if od.Status != 200 || od.Data()["state"] != "APPEAL_OVERTURNED" || od.Data()["restricted"] != false || len(od.Data()["history"].([]any)) != 4 {
		t.Fatalf("appeal decision %d %s", od.Status, od.Raw)
	}
	if s := k.scalar(`SELECT state FROM manager_profiles WHERE id=$1`, profile); s != "PAUSED" {
		t.Fatalf("profile after the overturned appeal %v", s)
	}

	// Admin moderation of ratings.
	rid := k.scalar(`SELECT id::text FROM manager_ratings WHERE manager_account_id=$1`, mgr).(string)
	report := "/ratings/" + rid + "/report"
	body := map[string]any{"note": "Personal contact details"}
	if r := k.Actor(k.Account("other-rating@pm.test"), "POST", report, "hidden", body); r.Status != 404 {
		t.Fatalf("another manager: %d", r.Status)
	}
	for _, key := range []string{"report", "report", "other-key"} {
		want := 202
		if key == "other-key" {
			want = 409
		}
		if r := k.Actor(mgr, "POST", report, key, body); r.Status != want {
			t.Fatalf("moderation %s: %d %s", key, r.Status, r.Raw)
		}
	}
	first := k.Actor(mgr, "GET", "/ratings?limit=1", "", nil)
	if first.Status != 200 || len(first.Items()) != 1 || first.Items()[0].(map[string]any)["moderation_requested"] != true || first.Data()["published_count"] != float64(1) {
		t.Fatalf("missing report readback: %s", first.Raw)
	}
	if r := k.ServiceAs(platform.AdminService, admin, "POST", "/admin/manager-ratings/"+rid+"/hide", "rh-1", map[string]any{"note": "Paid review"}); r.Status != 200 {
		t.Fatalf("hide %d %s", r.Status, r.Raw)
	}
	if r := k.Actor(mgr, "POST", report, "reported-hidden", body); r.Status != 409 || errCode(r) != "RATING_HIDDEN" {
		t.Fatalf("hidden rating %d", r.Status)
	}
	if n := k.Actor(mgr, "GET", "/ratings", "", nil).Data()["published_count"].(float64); n != 0 {
		t.Fatalf("hidden rating still counted: %v", n)
	}
	if _, err := k.RT.Pool.Exec(t.Context(), `UPDATE complaint_history SET note='x' WHERE complaint_id=$1`, cid); err == nil {
		t.Fatal("complaint history is append-only")
	}
}

func TestRatingHistoryCursorAndPublishedTotal(t *testing.T) {
	k, _ := firmKit(t)
	mgr, other := k.Account("portfolio-ratings@pm.test"), k.Account("unrelated-ratings@pm.test")
	at := time.Now().UTC().Truncate(time.Second)
	for i := 0; i < 202; i++ {
		state := "PUBLISHED"
		if i == 0 {
			state = "HIDDEN"
		}
		if _, err := k.RT.Pool.Exec(t.Context(), `INSERT INTO manager_ratings(id,mandate_source,mandate_id,manager_account_id,rater_party_id,rater_actor_id,score,state,created_at)
            VALUES($1,'BUSINESS',$2,$3,$4,$5,4,$6,$7)`, ids.New(), ids.New(), mgr, ids.New(), ids.New(), state, at); err != nil {
			t.Fatal(err)
		}
	}
	seen := map[string]bool{}
	path := "/ratings"
	for i, size := range []int{200, 2} {
		r := k.Actor(mgr, "GET", path, "", nil)
		if r.Status != 200 || len(r.Items()) != size || r.Data()["published_count"] != float64(201) || r.Data()["average"] != float64(4) {
			t.Fatalf("wrong page %d or published aggregate", i)
		}
		for _, raw := range r.Items() {
			row := raw.(map[string]any)
			id := row["id"].(string)
			if seen[id] || row["rater_party_id"] != nil || row["rater_actor_id"] != nil {
				t.Fatal("duplicate or unredacted rating")
			}
			seen[id] = true
		}
		next, _ := r.Data()["next_cursor"].(string)
		if (next == "") != (i == 1) {
			t.Fatal("incorrect rating continuation")
		}
		if next != "" {
			path = "/ratings?cursor=" + url.QueryEscape(next)
			if hidden := k.Actor(other, "GET", path, "", nil); hidden.Status != 200 || len(hidden.Items()) != 0 || hidden.Data()["published_count"] != float64(0) || hidden.Data()["average"] != nil {
				t.Fatal("cross-account cursor leak")
			}
		}
	}
	for _, q := range []string{"limit=201", "limit=0", "cursor=bad"} {
		if k.Actor(mgr, "GET", "/ratings?"+q, "", nil).Status != 400 {
			t.Fatalf("bad query accepted %s", q)
		}
	}
}
