package integration

import (
	"fmt"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

type workforceScenario struct {
	category, typ, scope, worker string
}

func TestTemporaryConstructionWorkforce(t *testing.T) {
	t.Setenv("NOTIFICATION_SERVICE_URL", "")
	exerciseServiceTeam(t, false, true, false, workforceScenario{
		category: "artisan/manpower-property-support/general-construction-labour",
		typ:      "64761934-13af-536f-a69c-7f9822f0d42b",
		scope:    "Two temporary helpers on a supervised site clearing shift",
		worker:   "Site Helper",
	})
}

func TestRecurringSecurityTeams(t *testing.T) {
	t.Setenv("NOTIFICATION_SERVICE_URL", "")
	exerciseServiceTeam(t, false, true, false, workforceScenario{
		category: "artisan/security-property-operations/security-manpower",
		typ:      "710b209c-5438-5680-b419-9cc49a12a88b",
		scope:    "Two qualified guards on evening patrol",
		worker:   "Security Guard",
	})
}

func exerciseShiftRosters(t *testing.T, k *domaintest.Kit, owner ids.ID, workspace string, crew workforceScenario, service, buyer ids.ID, lost *atomic.Bool) {
	category := crew.category
	t.Helper()
	ctx := t.Context()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := k.RT.Pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	expect := func(r domaintest.Response, want int) map[string]any {
		t.Helper()
		if r.Status != want {
			t.Fatalf("expected %d, got %d: %s", want, r.Status, r.Raw)
		}
		if want >= 300 {
			return nil
		}
		return r.Data()
	}
	session := ids.New()
	exec("INSERT INTO auth_sessions(id,account_id,created_at,last_refreshed_at,expires_at,provider_step_up_at) VALUES($1,$2,now(),now(),now()+interval '1 hour',now())", session, owner)
	manage := func(p string, b any) domaintest.Response {
		return k.ActorSession(owner, session, "POST", p, ids.New().String(), b)
	}
	const manpower = "/artisan/manpower/offers"
	var flow ids.ID
	if err := k.RT.Pool.QueryRow(ctx, "SELECT id FROM provider_onboarding_flows WHERE workspace_id=$1", workspace).Scan(&flow); err != nil {
		t.Fatal(err)
	}
	path := "/onboarding/" + flow.String()
	expect(k.Actor(owner, "PUT", path+"/role-details/ARTISAN", ids.New().String(), map[string]any{"expected_version": 1, "details": map[string]any{"categories": []string{category}, "regions": []string{"NG-LA"}}}), 200)
	expect(manage(path+"/submit", nil), 202)
	attrs := map[string]any{"property_type": []string{"RESIDENTIAL"}, "duration_minutes": 240, "pricing_model": "RECURRING", "supervisor_required": true, "materials_included": false, "recurring_available": true, "emergency_available": false}
	offer := map[string]any{"workspace_id": workspace, "service_type_id": crew.typ, "schema_version": 1, "scope": crew.scope, "exclusions": "No equipment rental", "materials": "None included", "booking_conditions": "Clear shift access", "warranty_terms": "Qualified replacements available", "mode": "RECURRING", "price_model": "RECURRING", "rate_minor": 150000, "currency": "NGN", "capacity": 1, "service_areas": []string{"NG-LA"}, "attributes": attrs}
	expect(manage(manpower, offer), 400)
	attrs["headcount"] = 2
	if saved := expect(manage(manpower, offer), 201); saved["state"] != "DRAFT" {
		t.Fatal("workforce listing bypassed publication review")
	}
	mine := k.Actor(owner, "GET", manpower+"?workspace_id="+workspace, "", nil)
	expect(mine, 200)
	if len(mine.Items()) != 2 {
		t.Fatal("missing workforce offer")
	}
	var docs sync.Map
	k.Media.Reply = func(c domaintest.Call) (int, any) {
		id := strings.TrimPrefix(c.Path, "/internal/v1/media/")
		worker, _ := docs.Load(id)
		return 200, map[string]any{"media_id": id, "owner_domain": "artisan", "owner_type": "USER", "owner_id": worker, "media_class": "VERIFICATION_DOCUMENT", "access_classification": "DOMAIN_RESTRICTED", "status": "READY", "scan_status": "CLEAN"}
	}
	start := time.Now().UTC().Truncate(time.Second).Add(2 * time.Hour)
	shifts := [][]ids.ID{{}, {}}
	for i := range 3 {
		email := fmt.Sprintf("employee%d@example.test", i)
		worker := k.Account(email)
		exec("UPDATE domain_accounts SET email_verified_at=now() WHERE id=$1", worker)
		member := expect(manage("/workspaces/"+workspace+"/invitations", map[string]any{"email": email, "permissions": []string{"ARTISAN_FIELD"}}), 201)["id"].(string)
		action := func(p string, b any) domaintest.Response { return k.Actor(worker, "POST", p, ids.New().String(), b) }
		expect(action("/invitations/"+member+"/accept", map[string]int{"version": 1}), 200)
		a, b := ids.New(), ids.New()
		docs.Store(a.String(), worker)
		docs.Store(b.String(), worker)
		base := "/memberships/" + member
		q := expect(action(base+"/qualifications", map[string]any{"worker_name": fmt.Sprintf("%s %d", crew.worker, i), "category_key": category, "identity_media_id": a, "credential_media_id": b}), 202)
		for n := range shifts {
			date := start.AddDate(0, 0, n*7)
			shift := map[string]any{"qualification_id": q["id"], "region": "NG-LA", "starts_at": date.Add(-time.Hour), "ends_at": date.Add(5 * time.Hour)}
			ref := expect(action(base+"/shifts", shift), 201)["id"].(string)
			shifts[n] = append(shifts[n], ids.MustParse(ref))
		}
	}
	available := func(actor ids.ID, status, workers int) {
		t.Helper()
		q := url.Values{"workspace_id": {workspace}, "from": {start.Format(time.RFC3339)}, "until": {start.Add(4 * time.Hour).Format(time.RFC3339)}, "region": {"NG-LA"}, "category_key": {category}}
		r := k.Actor(actor, "GET", "/artisan/workforce/availability?"+q.Encode(), "", nil)
		expect(r, status)
		if status == 200 && (len(r.Items()) != workers || strings.Contains(string(r.Raw), "identity_case") || strings.Contains(string(r.Raw), "booking_id")) {
			t.Fatalf("invalid available shifts: %s", r.Raw)
		}
	}
	outsider := k.Account("other-owner@example.test")
	available(outsider, 404, 0)
	available(owner, 200, 3)
	schedule := func(roster [][]ids.ID) domaintest.Response {
		return manage("/artisan/services/"+service.String()+"/slots", map[string]any{"version": 1, "starts_at": start, "time_zone": "Africa/Lagos", "region": "NG-LA", "repeat": domainkit.RepeatRule{Count: 2, Frequency: "WEEKLY", Checklist: "Inspect site and complete assigned shift", SLA: "Replacement worker within one hour"}, "shift_roster": roster})
	}
	expect(schedule(nil), 409)
	expect(schedule([][]ids.ID{shifts[0][:2], shifts[0][:2]}), 409)
	expect(schedule([][]ids.ID{shifts[0][:2], {shifts[1][0], shifts[1][0]}}), 409)
	slot := expect(schedule([][]ids.ID{shifts[0][:2], shifts[1][:2]}), 201)
	call := func(path string, in domainkit.BookingInput) domaintest.Response {
		return k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: buyer}, "POST", "/vendor-artisan/bookings/"+path, ids.New().String(), domainkit.BuyerBooking{BookingInput: in, Buyer: buyer})
	}
	held := expect(call("hold", domainkit.BookingInput{Service: service, Revision: 1, Slot: ids.MustParse(slot["id"].(string)), Property: "RESIDENTIAL"}), 200)
	id := held["id"].(string)
	accept := func() domaintest.Response {
		return call(id+"/accept", domainkit.BookingInput{Version: 1, Digest: held["digest"].(string)})
	}
	lost.Store(true)
	expect(accept(), 409)
	lost.Store(false)
	expect(accept(), 200)
	expect(accept(), 409)
	var n int
	if err := k.RT.Pool.QueryRow(ctx, `SELECT count(*) FROM artisan_crew_assignments ca JOIN artisan_service_bookings b ON b.id=ca.booking_id AND ca.slot_id=b.slot_id WHERE b.contract_id=$1 AND ca.released_at IS NULL`, id).Scan(&n); err != nil || n != 4 {
		t.Fatal("unreserved labour shifts", n, err)
	}
	available(owner, 200, 1)
	var assignment ids.ID
	if err := k.RT.Pool.QueryRow(ctx, "SELECT id FROM artisan_crew_assignments WHERE booking_id=$1 AND lead_worker AND released_at IS NULL", id).Scan(&assignment); err != nil {
		t.Fatal(err)
	}
	replace := func(roster []ids.ID) domaintest.Response {
		return manage("/artisan/jobs/"+id+"/replace-worker", map[string]any{"version": 2, "shift_ids": roster, "replaces_assignment_id": assignment, "reason": "Replacement worker approved"})
	}
	expect(replace(shifts[0][:1]), 409)
	expect(replace(shifts[0][:2]), 409)
	expect(replace([]ids.ID{shifts[0][0], shifts[0][2]}), 409)
	lost.Store(true)
	expect(replace(shifts[0][1:]), 409)
	lost.Store(false)
	expect(replace(shifts[0][1:]), 200)
	available(owner, 200, 1)
	r := k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: buyer}, "GET", "/vendor-artisan/bookings", "", nil)
	expect(r, 200)
	if !strings.Contains(string(r.Raw), crew.worker+" 1, "+crew.worker+" 2") || strings.Contains(string(r.Raw), shifts[0][1].String()) {
		t.Fatal("missing replacement name or leaked private shift")
	}
	var event ids.ID
	if err := k.RT.Pool.QueryRow(ctx, `SELECT event_id FROM outbox_events WHERE aggregate_id=$1 AND event_type='artisan.crew.changed.v1' AND payload->>'action'='REPLACED'`, id).Scan(&event); err != nil {
		t.Fatal(err)
	}
	auth := k.Service(platform.MarketplaceService, ids.Nil, "GET", "/vendor-artisan/booking-activity/"+event.String(), "", nil)
	scope := expect(auth, 200)
	if scope["buyer_id"] != buyer.String() || scope["kind"] != "REPLACED" || strings.Contains(string(auth.Raw), crew.worker) {
		t.Fatalf("wrong replacement authority %s", auth.Raw)
	}
	exerciseWorkforceExpiry(t, k, id, workspace, owner, outsider, shifts[0][1:])
}
