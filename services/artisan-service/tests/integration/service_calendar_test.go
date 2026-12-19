package integration

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func readFieldCalendar(t *testing.T, k *domaintest.Kit, actor ids.ID, workspace string, status int) domaintest.Response {
	t.Helper()
	now := time.Now().UTC()
	params := url.Values{"workspace_id": {workspace}, "from": {now.Add(-time.Hour).Format(time.RFC3339)}, "until": {now.AddDate(0, 0, 24).Format(time.RFC3339)}, "transfer_minutes": {"30"}}
	path := "/artisan/calendar?"
	r := k.Actor(actor, "GET", path+params.Encode(), "", nil)
	if r.Status != status {
		t.Fatalf("calendar %d want %d %s", r.Status, status, r.Raw)
	}
	if status == 200 {
		for _, needle := range []string{"buyer_ref", "access_requirements", "asset_serial", "evidence", "check_in_code", "directions", "digest", "account_id", "email", "phone"} {
			if strings.Contains(string(r.Raw), needle) {
				t.Fatalf("private calendar leaked %s", needle)
			}
		}
		params.Set("until", now.AddDate(0, 0, 33).Format(time.RFC3339))
		if k.Actor(actor, "GET", path+params.Encode(), "", nil).Status != 400 {
			t.Fatal("unbounded calendar")
		}
	}
	return r
}

func exerciseDelay(t *testing.T, k *domaintest.Kit, workspace, booking string, owner, buyer ids.ID) func() {
	t.Helper()
	outsider := k.Account("other-calendar@example.test")
	readFieldCalendar(t, k, outsider, workspace, 404)
	post := func(actor ids.ID, version, rev int, at time.Time, key string, status int) map[string]any {
		t.Helper()
		r := k.Actor(actor, "POST", "/artisan/jobs/"+booking+"/delay", key, map[string]any{"version": version, "expected_revision": rev, "estimated_arrival": at, "reason": "TRAFFIC"})
		if r.Status != status {
			t.Fatalf("delay %d want %d %s", r.Status, status, r.Raw)
		}
		if status != 200 {
			return nil
		}
		return r.Data()
	}
	now := time.Now().UTC()
	eta := now.Add(8 * time.Minute)
	post(outsider, 1, 0, eta, ids.New().String(), 404)
	post(owner, 2, 0, eta, ids.New().String(), 409)
	post(owner, 1, 0, now.Add(10*time.Hour), ids.New().String(), 409)
	key := ids.New().String()
	for range 2 {
		if out := post(owner, 1, 0, eta, key, 200); out["revision"] != 1.0 {
			t.Fatal("delay replay", out)
		}
	}
	post(owner, 1, 0, eta, ids.New().String(), 409)
	eta = eta.Add(3 * time.Minute)
	post(owner, 1, 1, eta, ids.New().String(), 200)
	var old, current ids.ID
	for i, next := range []*ids.ID{&old, &current} {
		if err := k.RT.Pool.QueryRow(t.Context(), `SELECT e.event_id FROM artisan_visit_delays d JOIN outbox_events e ON d.id=e.aggregate_id
 WHERE d.booking_id=$1 AND d.revision=$2 AND e.event_type='artisan.field.changed.v1'`, booking, i+1).Scan(next); err != nil {
			t.Fatal(err)
		}
	}
	activity := "/vendor-artisan/booking-activity/"
	if r := k.Service(platform.MarketplaceService, ids.Nil, "GET", activity+old.String(), "", nil); r.Status != 404 {
		t.Fatalf("stale ETA %d %s", r.Status, r.Raw)
	}
	if r := k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: buyer}, "GET", activity+current.String(), "", nil); r.Status != 404 {
		t.Fatalf("delegated alert %d", r.Status)
	}
	view := func(want bool) {
		notice := k.Service(platform.MarketplaceService, ids.Nil, "GET", activity+current.String(), "", nil)
		if want && (notice.Status != 200 || notice.Data()["buyer_id"] != buyer.String() || notice.Data()["kind"] != "DELAYED") || !want && notice.Status != 404 {
			t.Fatalf("invalid alert authority %d %s", notice.Status, notice.Raw)
		}
		t.Helper()
		found := false
		for _, item := range readFieldCalendar(t, k, owner, workspace, 200).Items() {
			row := item.(map[string]any)
			if row["booking_id"] == booking {
				found = true
				if row["version"] != 1.0 || row["reservation"] != "CONFIRMED" || (row["delay"] != nil) != want || row["time_zone"] != "Africa/Lagos" {
					t.Fatal("wrong scheduled delay", row)
				}
			}
		}
		if !found {
			t.Fatal("missing scheduled job")
		}
		r := k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: buyer}, "GET", "/vendor-artisan/bookings", "", nil)
		if r.Status != 200 {
			t.Fatal("appointment list", r.Status, string(r.Raw))
		}
		found = false
		for _, raw := range r.Items() {
			b, _ := json.Marshal(raw)
			var appointment domainkit.Appointment
			if e := json.Unmarshal(b, &appointment); e != nil {
				t.Fatal(e)
			}
			if appointment.ID.String() != booking {
				continue
			}
			found = true
			delay := appointment.Visit.Delay
			if (delay != nil) != want || delay != nil && (delay.Revision != 2 || delay.Reason != "TRAFFIC" || delay.Reported.IsZero() || delay.ETA.Sub(eta).Abs() > time.Microsecond) {
				t.Fatal("buyer estimate", delay)
			}
		}
		if !found {
			t.Fatal("buyer lost appointment")
		}
	}
	view(true)
	return func() {
		view(false)
		post(owner, 1, 2, eta, ids.New().String(), 409)
	}
}
