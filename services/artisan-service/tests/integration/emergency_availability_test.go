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
		r := k.Service(platform.MarketplaceService, ids.Nil, "GET", "/vendor-artisan/services?mode=EMERGENCY&region=ng-la&available=true", "", nil)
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
