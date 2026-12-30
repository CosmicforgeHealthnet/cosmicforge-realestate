package integration

import (
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// TestSourceListsReadLiveFromTheOwner covers the catalogue B projection
// reads: PM answers /listings, /viewings, /applications, /tenancies and
// /maintenance for a managed property by reading the owner's records live
// (signed as itself for the manager, on the mandate's property), keeps no
// copy, passes the owner's refusal through, refuses another manager's
// mandate, and refuses Business mandates explicitly instead of answering
// with an empty list.
func TestSourceListsReadLiveFromTheOwner(t *testing.T) {
	k, _ := firmKit(t)
	mgr := k.Account("lists@pm.test")
	assignment, property := ids.New(), ids.New()
	if err := k.Deliver(delegationConsumer(), delegationHandler(k.Kit), ownerEvent(t, "manager.assignment.created.v1", assignment,
		assignmentPayload(assignment, property, mgr, "ACTIVE", 1, time.Now().UTC().Add(60*24*time.Hour)))); err != nil {
		t.Fatal(err)
	}
	mandate := k.scalar(`SELECT id::text FROM owner_mandates WHERE owner_assignment_id=$1`, assignment).(string)
	listing := ids.New()
	k.Owner.Reply = func(c domaintest.Call) (int, any) {
		switch {
		case strings.HasSuffix(c.Path, "/managed/properties/"+property.String()+"/listings"):
			return 200, []map[string]any{{"id": listing, "property_id": property, "status": "PUBLISHED"}}
		case strings.HasSuffix(c.Path, "/managed/properties/"+property.String()+"/reservations"):
			return 200, []map[string]any{{"id": assignment, "version": 7, "status": "CONFIRMED"}}
		case strings.HasSuffix(c.Path, "/maintenance"):
			return 403, map[string]any{"code": "PERMISSION_DENIED", "message": "maintenance.request is not granted"}
		case strings.Contains(c.Path, "/managed/properties/"+property.String()+"/"):
			return 200, []any{}
		}
		return 404, map[string]any{"code": "NOT_FOUND", "message": "unknown"}
	}
	read := func(actor ids.ID, kind, query string) domaintest.Response {
		return k.Actor(actor, "GET", "/"+kind+"?"+query, "", nil)
	}
	q := "mandate_source=OWNER&mandate_id=" + mandate

	r := read(mgr, "listings", q+"&status=PUBLISHED")
	if r.Status != 200 || len(r.Items()) != 1 || r.Items()[0].(map[string]any)["id"] != listing.String() || r.Data()["source"] != "individual-owner-service" {
		t.Fatalf("listings read live %d %s", r.Status, r.Raw)
	}
	last := k.Owner.Calls()[len(k.Owner.Calls())-1]
	if last.Caller != platform.PropertyManagerService || last.Actor != mgr || !strings.Contains(last.Query, "status=PUBLISHED") {
		t.Fatalf("the owner is asked for the manager on the mandate's property: %+v", last)
	}
	for _, kind := range []string{"viewings", "applications", "tenancies", "professional-appointments", "commercial", "land", "sales"} {
		if r := read(mgr, kind, q); r.Status != 200 || len(r.Items()) != 0 {
			t.Fatalf("%s %d %s", kind, r.Status, r.Raw)
		}
	}
	if r := read(mgr, "maintenance", q); r.Status != 403 {
		t.Fatalf("the owner's refusal is passed through: %d %s", r.Status, r.Raw)
	}
	if r := read(k.Account("other@pm.test"), "listings", q); r.Status != 404 && r.Status != 403 {
		t.Fatalf("another manager's mandate: %d %s", r.Status, r.Raw)
	}
	if r := read(mgr, "listings", "mandate_source=BUSINESS&mandate_id="+ids.New().String()); r.Status != 404 && r.Status != 403 {
		t.Fatalf("an unknown Business mandate is not read: %d %s", r.Status, r.Raw)
	}
	for _, kind := range []string{"professional-appointments", "commercial", "land", "sales"} {
		if r := read(mgr, kind, "mandate_source=BUSINESS&mandate_id="+mandate); r.Status != 422 || errCode(r) != "NOT_HELD_BY_SOURCE" {
			t.Fatalf("owner records are not Business records: %s %d %s", kind, r.Status, r.Raw)
		}
	}
	if stay := read(mgr, "reservations", q); stay.Status != 200 || len(stay.Items()) != 1 || stay.Items()[0].(map[string]any)["status"] != "CONFIRMED" || stay.Data()["source"] != "individual-owner-service" {
		t.Fatal("owner reservation projection missing")
	}
	calls := len(k.Owner.Calls())
	if stay := read(k.Account("otherstay@pm.test"), "reservations", q); (stay.Status != 403 && stay.Status != 404) || len(k.Owner.Calls()) != calls {
		t.Fatal("cross-account stay lookup must stop before source dispatch")
	}
	for _, kind := range []string{"guest-requests", "night-audits", "housekeeping-tasks"} {
		if r := read(mgr, kind, q); r.Status != 422 || errCode(r) != "NOT_HELD_BY_SOURCE" {
			t.Fatalf("hotel records are Business records: %s %d %s", kind, r.Status, r.Raw)
		}
	}
	if r := read(mgr, "listings", "mandate_source=OWNER"); r.Status != 400 {
		t.Fatalf("mandate_id is required: %d", r.Status)
	}
	if n := k.scalar(`SELECT count(*) FROM information_schema.tables WHERE table_name IN ('listing_projections','source_resource_projections')`).(int64); n != 0 {
		t.Fatal("no PM copy of source records")
	}
}
