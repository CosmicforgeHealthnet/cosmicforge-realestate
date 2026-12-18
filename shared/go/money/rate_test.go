package money

import (
	"math"
	"testing"
)

func TestRateApply(t *testing.T) {
	for _, tc := range []struct {
		r          Rate
		base, want int64
	}{
		{Rate{10000, 0, "UP"}, math.MaxInt64, math.MaxInt64},
		{Rate{5000, 0, "DOWN"}, 3, 1},
		{Rate{5000, 0, "HALF_UP"}, 3, 2},
		{Rate{1, 0, "UP"}, 1, 1},
		{Rate{1000, 25, "DOWN"}, 500, 25},
	} {
		if got, err := tc.r.Apply(tc.base); err != nil || got != tc.want {
			t.Fatal(tc, got, err)
		}
	}
	for _, r := range []Rate{{10001, 0, "DOWN"}, {1, -1, "DOWN"}, {-1, 0, "UP"}, {1, 0, ""}} {
		if _, err := r.Apply(1); err == nil {
			t.Fatal(r)
		}
	}
}
