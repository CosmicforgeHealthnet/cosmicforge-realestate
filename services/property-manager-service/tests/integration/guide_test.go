package integration

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"testing"
)

func TestGuideProgressIsolationAndConcurrency(t *testing.T) {
	k := newKit(t)
	a, b := k.Account("one@guide.test"), k.Account("two@guide.test")
	const path = "/guide-progress"
	before := k.Actor(a, "GET", "/me", "", nil).Data()["onboarding_state"]
	g := k.Actor(a, "GET", path+"?version=1", "", nil).Data()
	if g["revision"] != float64(0) {
		t.Fatal(g)
	}
	g["position"] = "portfolio"
	g["completed"] = []string{"verification"}
	for range 2 {
		r := k.Actor(a, "PUT", path, "guide-checkpoint", g)
		if r.Status != 200 || r.Data()["revision"] != float64(1) {
			t.Fatalf("save %d %s", r.Status, r.Raw)
		}
	}
	if r := k.Actor(a, "PUT", path, "guide-concurrent", g); r.Status != 409 {
		t.Fatalf("stale %d %s", r.Status, r.Raw)
	}
	if k.Actor(a, "GET", path+"?version=1", "", nil).Data()["position"] != "portfolio" || k.Actor(b, "GET", path+"?version=1", "", nil).Data()["position"] != "welcome" || k.Actor(a, "GET", path+"?version=2", "", nil).Data()["position"] != "welcome" {
		t.Fatal("wrong guide scope")
	}
	if r := k.Actor(a, "GET", path+"?version=1&firm_id="+ids.New().String(), "", nil); r.Status != 403 {
		t.Fatalf("wrong firm %d", r.Status)
	}
	if k.Actor(a, "GET", "/me", "", nil).Data()["onboarding_state"] != before {
		t.Fatal("education changed account state")
	}
	g["position"] = "private note"
	if r := k.Actor(a, "PUT", path, "guide-invalid", g); r.Status != 400 {
		t.Fatalf("invalid %d", r.Status)
	}
}
