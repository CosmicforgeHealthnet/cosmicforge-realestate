package integration

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"testing"
)

func TestDashboardPreferences(t *testing.T) {
	k := newKit(t)
	a, b := k.Account("one@home.test"), k.Account("two@home.test")
	const path = "/dashboard-preferences"
	initial := k.Actor(a, "GET", path, "", nil).Data()
	if initial["revision"] != float64(0) || len(initial["sections"].([]any)) != 6 {
		t.Fatal(initial)
	}
	initial["sections"] = []string{"MANDATES", "SCHEDULE"}
	initial["density"] = "COMPACT"
	for range 2 {
		if r := k.Actor(a, "PUT", path, "save-one", initial); r.Status != 200 || r.Data()["revision"] != float64(1) {
			t.Fatalf("save %d %s", r.Status, r.Raw)
		}
	}
	if r := k.Actor(a, "PUT", path, "another", initial); r.Status != 409 {
		t.Fatalf("stale %d", r.Status)
	}
	if k.Actor(b, "GET", path, "", nil).Data()["density"] != "COMFORTABLE" {
		t.Fatal("cross-account leak")
	}
	updated := k.Actor(a, "GET", path, "", nil).Data()
	if updated["density"] != "COMPACT" || updated["sections"].([]any)[0] != "MANDATES" {
		t.Fatal("lost order")
	}
	updated["days"] = 90
	if r := k.Actor(a, "PUT", path, "save-two", updated); r.Status != 200 || r.Data()["revision"] != float64(2) {
		t.Fatal(r.Status)
	}
	updated["sections"] = []string{"SCHEDULE", "SCHEDULE"}
	if r := k.Actor(a, "PUT", path, "bad", updated); r.Status != 400 {
		t.Fatal("duplicate", r.Status)
	}
	if r := k.Actor(a, "GET", path+"?firm_id="+ids.New().String(), "", nil); r.Status != 403 {
		t.Fatal("foreign firm", r.Status)
	}
}
