package integration

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/catalogue"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"strings"
	"testing"
	"time"
)

func TestAcceptedJobRouteSuggestions(t *testing.T) {
	k := domaintest.New(t, platform.ArtisanService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App { return usecases.New(rt) })
	ctx := t.Context()
	seed, err := catalogue.Open()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = seed.Apply(ctx, k.RT.Pool); err != nil {
		t.Fatal(err)
	}
	buyer := ids.New()
	day := time.Now().UTC().Truncate(24 * time.Hour).Add(48 * time.Hour)
	base := seedRentalOperator(t, k, buyer, day.Add(72*time.Hour), map[string]map[string]any{})
	var owner, workspace, service ids.ID
	if err = k.RT.Pool.QueryRow(ctx, `SELECT t.worker_id,s.workspace_id,s.id FROM artisan_service_bookings b
 JOIN artisan_service_slots t ON t.id=b.slot_id JOIN artisan_services s ON s.id=t.service_id WHERE b.id=$1`, base).Scan(&owner, &workspace, &service); err != nil {
		t.Fatal(err)
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, e := k.RT.Pool.Exec(ctx, sql, args...); e != nil {
			t.Fatal(e)
		}
	}
	var visits []map[string]any
	var bookings []ids.ID
	hour := func(n int) time.Time { return day.Add(time.Duration(n) * time.Hour) }
	for i, region := range []string{"NG-LA", "NG-OG", "NG-LA"} {
		slot, b := ids.New(), ids.New()
		exec(`INSERT INTO artisan_service_slots(id,service_id,service_version,worker_id,region,zone,starts_at,ends_at) VALUES($1,$2,1,$3,$4,'UTC',$5,$6)`, slot, service, owner, region, hour(9+2*i), hour(10+2*i))
		exec(`INSERT INTO artisan_service_bookings(id,slot_id,buyer_ref,snapshot,digest,state,expires_at,accepted_at)
  VALUES($1,$2,$3,'{"private_note":"gate 17"}',repeat('c',64),'CONFIRMED',$4,now())`, b, slot, buyer, hour(18))
		visits = append(visits, map[string]any{"booking_id": b, "version": 1})
		bookings = append(bookings, b)
	}
	req := map[string]any{"workspace_id": workspace, "day": day.Format(time.DateOnly), "time_zone": "UTC", "transfer_minutes": 15, "visits": visits}
	check := func(actor ids.ID, status int) map[string]any {
		t.Helper()
		r := k.Actor(actor, "POST", "/artisan/calendar/route-suggestions", ids.New().String(), req)
		if r.Status != status || strings.Contains(string(r.Raw), buyer.String()) || strings.Contains(string(r.Raw), "gate 17") {
			t.Fatalf("expected %d, got %d: %s", status, r.Status, r.Raw)
		}
		return r.Data()
	}
	check(k.Account("other-route@example.test"), 404)
	if got := check(owner, 200); got["suggested_region_changes"] != 2.0 {
		t.Fatal("fixed visits moved", got)
	}
	visits[1]["version"] = 2
	check(owner, 409)
	visits[1]["version"] = 1
	visits[1]["booking_id"] = bookings[0]
	check(owner, 400)
	visits[1]["booking_id"] = bookings[1]
	req["transfer_minutes"] = 90
	check(owner, 409)
	req["transfer_minutes"] = 15
	for _, visit := range visits[1:] {
		visit["earliest_start"] = hour(9)
		visit["latest_end"] = hour(16)
	}
	exec("INSERT INTO artisan_worker_leave(id,worker_id,starts_at,ends_at) VALUES($1,$2,$3,$4)", ids.New(), owner, hour(10), hour(11))
	got := check(owner, 200)
	stops := got["stops"].([]any)
	if got["advisory_only"] != true || got["booked_region_changes"] != 2.0 || got["suggested_region_changes"] != 1.0 || len(stops) != 3 {
		t.Fatal(got)
	}
	for i, expected := range []int{0, 2, 1} {
		stop := stops[i].(map[string]any)
		if stop["booking_id"] != bookings[expected].String() || stop["booked_start"] != hour(9+2*expected).Format(time.RFC3339) || stop["requires_reschedule"] != (i != 0) {
			t.Fatal(stop)
		}
	}
	if stops[1].(map[string]any)["suggested_start"] != hour(11).Format(time.RFC3339) {
		t.Fatal("leave ignored", stops)
	}
	var actual time.Time
	if e := k.RT.Pool.QueryRow(ctx, "SELECT starts_at FROM artisan_service_slots t JOIN artisan_service_bookings b ON b.slot_id=t.id WHERE b.id=$1 AND b.version=1", bookings[2]).Scan(&actual); e != nil || !actual.Equal(hour(13)) {
		t.Fatal("accepted appointment changed", e)
	}
	exec("UPDATE artisan_service_bookings SET state='CANCELLED' WHERE id=$1", bookings[1])
	check(owner, 404)
}
