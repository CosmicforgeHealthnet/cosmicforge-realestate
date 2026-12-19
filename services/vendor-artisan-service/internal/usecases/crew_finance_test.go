package usecases

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/money"
	"testing"
)

func TestCrewInclusiveCharge(t *testing.T) {
	var p displayPolicy
	if _, e := crewBase(2400, p); e == nil {
		t.Fatal("missing policy")
	}
	p.Taxes = []materialRate{{Component: "MANPOWER", Rate: money.Rate{BPS: 50, Rounding: "DOWN"}}}
	for _, example := range []struct{ amount, base int64 }{{0, 0}, {1, 1}, {199, 199}, {200, 0}, {201, 200}, {2400, 2389}, {9000000000000001, 0}} {
		base, e := crewBase(example.amount, p)
		if base != example.base || (e != nil) != (example.base == 0) {
			t.Errorf("charge %d expected base %d, got %d error %v", example.amount, example.base, base, e)
		}
	}
	p.Taxes[0].Rate.CapMinor = 1
	if n, e := crewBase(2400, p); e != nil || n != 2399 {
		t.Fatalf("capped tax %d %v", n, e)
	}
	p.Taxes[0].Component = "LABOUR"
	if _, e := crewBase(2400, p); e == nil {
		t.Fatal("unapproved component")
	}
}
