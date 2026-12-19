package vendor

import (
	"math"
	"testing"
	"time"

	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
)

func TestVolumeScheduleFractionalPricing(t *testing.T) {
	// Exactly half a kilogram is charged at the first price. Marginal
	// pricing for 1 kg sums 1.5 and 0.5 before rounding the line once.
	b := VolumeSchedule{Unit: "KG", Tiers: []VolumeTier{{Through: "0.5", Price: 3}, {Price: 1}}}
	for _, tc := range []struct {
		mode, qty string
		want      int64
	}{
		{"ALL_UNITS", "0.5", 2}, {"ALL_UNITS", "1", 1}, {"ALL_UNITS", "1.5", 2},
		{"MARGINAL", "0.5", 2}, {"MARGINAL", "1", 2}, {"MARGINAL", "1.5", 3},
	} {
		b.Mode = tc.mode
		if got, err := b.Subtotal(tc.qty); err != nil || got != tc.want {
			t.Fatalf("%s %s kg got %d and %v, want %d", tc.mode, tc.qty, got, err, tc.want)
		}
	}
}

func TestVolumeScheduleOrderBounds(t *testing.T) {
	b := VolumeSchedule{Unit: "PIECE", Mode: "ALL_UNITS", Wholesale: true, Minimum: "3", Tiers: []VolumeTier{{Price: 75, Through: "9"}}}
	for qty, code := range map[string]string{"2": "MINIMUM_ORDER", "10": "VOLUME_LIMIT", "3.5": apperrors.CodeInvalidRequest} {
		if got, err := b.Subtotal(qty); err == nil || apperrors.CodeOf(err) != code || got != 0 {
			t.Fatalf("quantity %s got %d and %v, want %s", qty, got, err, code)
		}
	}
	if got, err := b.Subtotal("9"); err != nil || got != 675 {
		t.Fatalf("inclusive limit got %d and %v", got, err)
	}
	b.Tiers[0].Price = math.MaxInt64
	if _, err := b.Subtotal("3"); err == nil {
		t.Fatal("overflowing subtotal admitted")
	}
}

func TestVolumeScheduleInvalidTerms(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	base := VolumeSchedule{Unit: "KG", Mode: "MARGINAL", Tiers: []VolumeTier{{Price: 200}}}
	for _, change := range []func(*VolumeSchedule){
		func(b *VolumeSchedule) { b.Wholesale = true },
		func(b *VolumeSchedule) { b.Starts, b.Ends = &now, &now },
		func(b *VolumeSchedule) {
			b.Tiers = []VolumeTier{{Price: 10, Through: "1.50"}, {Price: 9, Through: "1.5"}}
		},
		func(b *VolumeSchedule) { b.Tiers = []VolumeTier{{Price: 10}, {Price: 9}} },
		func(b *VolumeSchedule) { b.Minimum = "2"; b.Tiers = []VolumeTier{{Price: 10, Through: "1"}} },
	} {
		b := base
		change(&b)
		if err := b.Validate(); err == nil {
			t.Fatalf("invalid terms accepted %+v", b)
		}
	}
}
