package integration

import (
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func exerciseDispatchWindows(t *testing.T, k *domaintest.Kit, owner, service ids.ID) func(time.Duration) {
	t.Helper()
	const path = "/artisan/emergency/availability"
	status := path + "?service_id=" + service.String()
	expect := func(r domaintest.Response, want int) map[string]any {
		t.Helper()
		if r.Status != want {
			t.Fatalf("expected %d, received %d %s", want, r.Status, r.Raw)
		}
		return r.Data()
	}
	check := func(version int, state string, visible bool) {
		t.Helper()
		current := expect(k.Actor(owner, "GET", status, "", nil), 200)
		if current["version"] != float64(version) || current["state"] != state {
			t.Fatal("window state", current)
		}
		r := k.Service(platform.MarketplaceService, ids.Nil, "GET", "/vendor-artisan/services?mode=EMERGENCY&region=ng-la&available=true&lat_e1=65&lon_e1=34", "", nil)
		expect(r, 200)
		if visible != (len(r.Items()) == 1) || strings.Contains(string(r.Raw), owner.String()) {
			t.Fatal("wrong public availability", string(r.Raw))
		}
	}
	other := k.Account("other-dispatcher@example.test")
	expect(k.Actor(other, "GET", status, "", nil), 404)
	check(0, "LISTING", false)
	pause := map[string]any{"service_id": service, "service_version": 1, "state": "PAUSED", "expected_version": 0}
	expect(k.Actor(other, "PUT", path, ids.New().String(), pause), 404)
	// Initial state has no row to lock. Serializing against the listing prevents lost writes.
	races := make(chan domaintest.Response, 12)
	for range 12 {
		go func() { races <- k.Actor(owner, "PUT", path, ids.New().String(), pause) }()
	}
	wins := 0
	for range 12 {
		r := <-races
		if r.Status == 200 {
			wins++
		} else {
			expect(r, 409)
		}
	}
	if wins != 1 {
		t.Fatal("concurrent window updates succeeded", wins)
	}
	check(1, "PAUSED", false)
	now := time.Now().UTC()
	input := map[string]any{"service_id": service, "service_version": 1, "state": "AVAILABLE", "expected_version": 1,
		"regions": []string{"NG-AB"}, "starts_at": now.Add(time.Hour), "ends_at": now.Add(8 * time.Hour)}
	put := func(key string, want int) { t.Helper(); expect(k.Actor(owner, "PUT", path, key, input), want) }
	put(ids.New().String(), 400)
	input["regions"] = []string{"NG-LA", "NG-LA"}
	put(ids.New().String(), 400)
	input["regions"] = []string{"NG-LA"}
	input["ends_at"] = now.AddDate(0, 0, 9)
	put(ids.New().String(), 400)
	input["ends_at"] = now.Add(8 * time.Hour)
	key := ids.New().String()
	put(key, 200)
	put(key, 200)
	put(ids.New().String(), 409)
	check(2, "SCHEDULED", false)
	version := 2
	input["starts_at"] = now.Add(-time.Minute)
	input["expected_version"] = version
	input["radius_km"] = 20
	put(ids.New().String(), 400)
	input["centre"] = map[string]int{"lat_e1": 64, "lon_e1": 34}
	put(ids.New().String(), 200)
	version++
	query := "/vendor-artisan/services?ranked=true&region=NG-LA&property_type=RESIDENTIAL&mode=EMERGENCY"
	search := func(extra string, want, count int) {
		t.Helper()
		r := k.Service(platform.MarketplaceService, ids.Nil, "GET", query+extra, "", nil)
		expect(r, want)
		if want == 200 && (len(r.Items()) != count || strings.Contains(string(r.Raw), "lat_e1") || strings.Contains(string(r.Raw), "lon_e1") || strings.Contains(string(r.Raw), owner.String())) {
			t.Fatalf("invalid coverage result: %s", r.Raw)
		}
		if count == 1 {
			item := r.Items()[0].(map[string]any)
			if item["id"] != service.String() || item["approximate_distance_km"] != float64(12) || item["dispatch_area_required"] != true {
				t.Fatal("distance or authority", item)
			}
		}
	}
	const nearby = "&lat_e1=65&lon_e1=34"
	search("", 200, 0)
	search("&lat_e1=65", 400, 0)
	search("&lat_e1=66&lon_e1=34", 200, 0)
	search(nearby+"&preferred_service_id="+service.String(), 200, 1)
	search(nearby+"&exclude_service_id="+service.String(), 200, 0)
	search(nearby+"&cursor="+service.String(), 400, 0)
	search(nearby+"&starts_after=2030-01-02T03:04:05Z&starts_before=2030-01-01T04:05:06Z", 400, 0)
	search(nearby+"&starts_after="+now.Add(24*time.Hour).Format(time.RFC3339)+"&starts_before="+now.Add(25*time.Hour).Format(time.RFC3339), 200, 0)
	// A second offering has a closer dispatch centre. A preference
	// changes order only among candidates that pass the live filters.
	alt := ids.New()
	exec := func(sql string, args ...any) {
		if _, err := k.RT.Pool.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`WITH added AS (INSERT INTO artisan_services(id,workspace_id,service_type_id,version,state) SELECT $2,workspace_id,service_type_id,version,state FROM artisan_services WHERE id=$1 RETURNING id)
 INSERT INTO artisan_service_versions(service_id,version,schema_version,schema_snapshot,payload,created_by) SELECT $2,version,schema_version,schema_snapshot,payload,created_by FROM artisan_service_versions WHERE service_id=$1`, service, alt)
	exec(`INSERT INTO artisan_service_reviews(service_id,version,policy_id,category_case_id,digest,admin_case,decision) SELECT $2,version,policy_id,category_case_id,repeat('c',64),$3,decision FROM artisan_service_reviews WHERE service_id=$1`, service, alt, ids.New())
	input["service_id"] = alt
	input["expected_version"] = 0
	input["centre"] = map[string]int{"lat_e1": 65, "lon_e1": 34}
	put(ids.New().String(), 200)
	first := func(extra string, count int, want ids.ID) {
		t.Helper()
		r := k.Service(platform.MarketplaceService, ids.Nil, "GET", query+nearby+extra, "", nil)
		expect(r, 200)
		if len(r.Items()) != count || r.Items()[0].(map[string]any)["id"] != want.String() || r.Data()["next_cursor"] != nil {
			t.Fatal("unexpected alternative", string(r.Raw))
		}
	}
	first("", 2, alt)
	first("&preferred_service_id="+service.String(), 2, service)
	first("&exclude_service_id="+service.String(), 1, alt)
	first("&limit=1", 1, alt)
	expect(k.Actor(owner, "PUT", path, ids.New().String(), map[string]any{"service_id": alt, "service_version": 1, "state": "PAUSED", "expected_version": 1}), 200)
	first("&preferred_service_id="+alt.String(), 1, service)
	input["service_id"] = service
	input["centre"] = map[string]int{"lat_e1": 64, "lon_e1": 34}
	return func(duration time.Duration) {
		t.Helper()
		if duration == 0 {
			pause["expected_version"] = version
			expect(k.Actor(owner, "PUT", path, ids.New().String(), pause), 200)
			version++
			check(version, "PAUSED", false)
			return
		}
		input["starts_at"] = now.Add(-time.Minute)
		input["ends_at"] = now.Add(duration)
		input["expected_version"] = version
		put(ids.New().String(), 200)
		version++
		check(version, "AVAILABLE", true)
	}
}
