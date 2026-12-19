package usecases

import (
	"math"
	"testing"
	"time"
)

func TestPriceBookBoundaries(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	end := start.Add(time.Hour)
	b := priceBook{Unit: "BAG", Mode: "ALL_UNITS", Tiers: []volumeTier{{Through: "49", Price: 1000}, {Through: "199", Price: 970}},
		sellingTerms: sellingTerms{Minimum: "5", Wholesale: true, Starts: &start, Ends: &end}}
	if b.active(start) != nil || b.active(end) == nil || b.active(start.Add(-time.Nanosecond)) == nil {
		t.Fatal("price period must be half-open")
	}
	for _, row := range []struct {
		qty           string
		all, marginal int64
	}{
		{"4", 0, 0}, {"5", 5000, 5000}, {"49", 49000, 49000}, {"50", 48500, 49970}, {"199", 193030, 194500}, {"200", 0, 0},
	} {
		for mode, want := range map[string]int64{"ALL_UNITS": row.all, "MARGINAL": row.marginal} {
			b.Mode = mode
			got, err := b.subtotal(row.qty)
			if (err == nil) != (want > 0) || got != want {
				t.Fatalf("%s %s: got %d error %v, want %d", mode, row.qty, got, err, want)
			}
		}
	}
	for _, tiers := range [][]volumeTier{
		{{Through: "10", Price: 1}, {Through: "10", Price: 2}},
		{{Through: "10", Price: 1}, {Through: "9", Price: 2}},
		{{Price: 1}, {Through: "9", Price: 2}},
		{{Through: "4", Price: 1}},
		{{Price: -1}},
	} {
		b.Tiers = tiers
		if b.validate() == nil {
			t.Fatalf("invalid tier schedule accepted %v", tiers)
		}
	}
	b.Tiers = []volumeTier{{Price: math.MaxInt64}}
	if _, err := b.subtotal("5"); err == nil {
		t.Fatal("overflowing subtotal accepted")
	}
}
