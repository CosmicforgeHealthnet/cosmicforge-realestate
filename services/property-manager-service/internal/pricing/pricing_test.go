package pricing

import (
	"errors"
	"testing"
)

func ip(v int) *int      { return &v }
func i64(v int64) *int64 { return &v }

// specTiers are the illustrative NGN tiers of spec §6.
func specTiers() []Tier {
	return []Tier{{1, ip(1), 25_000_00}, {2, ip(5), 22_000_00}, {6, ip(10), 20_000_00}, {11, ip(20), 17_500_00}, {21, nil, 15_000_00}}
}

func TestSpecExampleMarginalAndAllUnits(t *testing.T) {
	marginal := Rule{Model: Volume, Mode: Marginal, Currency: "NGN", Interval: "MONTHLY", Tiers: specTiers()}
	res, err := Price(marginal, Input{Units: 12})
	if err != nil || res.GrossMinor != 248_000_00 {
		t.Fatalf("marginal 12 units = %d (%v), spec says NGN 248,000", res.GrossMinor, err)
	}
	if len(res.Lines) != 4 || res.Lines[3].Quantity != 2 || res.Lines[3].UnitAmountMinor != 17_500_00 {
		t.Fatalf("marginal lines %+v", res.Lines)
	}
	if res.Formula != "1 × 2500000 + 4 × 2200000 + 5 × 2000000 + 2 × 1750000 = 24800000 NGN minor units" {
		t.Fatalf("formula %q", res.Formula)
	}
	all := marginal
	all.Mode = AllUnits
	if ps := Validate(all); len(ps) != 1 || ps[0].Code != "NON_MONOTONIC_TOTAL" {
		t.Fatalf("ALL_UNITS with these tiers must require confirmation (10 → 11 units falls): %v", ps)
	}
	if got := NonMonotonic(all, 0); len(got) == 0 || got[0] != 10 {
		t.Fatalf("non-monotonic points %v", got)
	}
	if _, err := Price(all, Input{Units: 12}); !errors.Is(err, ErrInvalidRule) {
		t.Fatal("an unconfirmed non-monotonic rule cannot be priced")
	}
	all.NonMonotonicAccepted = true
	res, err = Price(all, Input{Units: 12})
	if err != nil || res.GrossMinor != 210_000_00 || len(res.Lines) != 1 {
		t.Fatalf("all-units 12 units = %d (%v), spec says NGN 210,000", res.GrossMinor, err)
	}
}

func TestTierBoundaries(t *testing.T) {
	r := Rule{Model: Volume, Mode: Marginal, Currency: "NGN", Interval: "MONTHLY", Tiers: specTiers()}
	cases := map[int]int64{1: 25_000_00, 2: 47_000_00, 5: 113_000_00, 6: 133_000_00, 10: 213_000_00, 11: 230_500_00, 20: 388_000_00, 21: 403_000_00, 100: 1_588_000_00}
	for q, want := range cases {
		if res, err := Price(r, Input{Units: q}); err != nil || res.GrossMinor != want {
			t.Errorf("%d units = %d (%v), want %d", q, res.GrossMinor, err, want)
		}
	}
	// Marginal totals never fall.
	if got := NonMonotonic(r, 120); len(got) != 0 {
		t.Fatalf("marginal non-monotonic at %v", got)
	}
	pts := Preview(r)
	if len(pts) < 8 || pts[0].Units != 1 {
		t.Fatalf("preview %v", pts)
	}
}

func TestTierValidation(t *testing.T) {
	base := Rule{Model: Volume, Mode: Marginal, Currency: "NGN", Interval: "MONTHLY"}
	for name, tiers := range map[string][]Tier{
		"gap":        {{1, ip(5), 100}, {7, nil, 90}},
		"overlap":    {{1, ip(5), 100}, {5, nil, 90}},
		"not from 1": {{2, nil, 100}},
		"open mid":   {{1, nil, 100}, {5, nil, 90}},
		"zero":       {{1, nil, 0}},
		"empty":      nil,
	} {
		r := base
		r.Tiers = tiers
		if ps := Validate(r); len(ps) == 0 {
			t.Errorf("%s: expected a problem", name)
		}
	}
	bounded := base
	bounded.Tiers = []Tier{{1, ip(10), 100}}
	if _, err := Price(bounded, Input{Units: 11}); !errors.Is(err, ErrUncovered) {
		t.Fatal("a quantity beyond the last tier is uncovered, never inferred")
	}
	if _, err := Price(bounded, Input{Units: 0}); !errors.Is(err, ErrUncovered) {
		t.Fatal("zero units")
	}
	for _, r := range []Rule{
		{Model: FixedPerUnit, Currency: "ngn", Interval: "MONTHLY", UnitAmountMinor: 1},
		{Model: FixedPerUnit, Currency: "NGN", Interval: "WEEKLY", UnitAmountMinor: 1},
		{Model: OneOff, Currency: "NGN", Interval: "MONTHLY", UnitAmountMinor: 1},
		{Model: FixedPerUnit, Currency: "NGN", Interval: "MONTHLY", UnitAmountMinor: -5},
		{Model: Volume, Currency: "NGN", Interval: "MONTHLY", Tiers: specTiers()},
		{Model: "MYSTERY", Currency: "NGN", Interval: "MONTHLY"},
	} {
		if len(Validate(r)) == 0 {
			t.Errorf("expected invalid: %+v", r)
		}
	}
}

func TestBundleFixedWholePropertyAndOneOff(t *testing.T) {
	bundle := Rule{Model: Bundle, Currency: "NGN", Interval: "MONTHLY", Bundle: &BundleTerms{AmountMinor: 300_000_00, IncludedUnits: 20, Overflow: "PER_UNIT", OverflowUnitMinor: 14_000_00}}
	if res, _ := Price(bundle, Input{Units: 20}); res.GrossMinor != 300_000_00 {
		t.Fatalf("bundle at limit %d", res.GrossMinor)
	}
	if res, _ := Price(bundle, Input{Units: 23}); res.GrossMinor != 342_000_00 || len(res.Lines) != 2 {
		t.Fatalf("bundle with overflow %+v", res)
	}
	reject := bundle
	reject.Bundle = &BundleTerms{AmountMinor: 300_000_00, IncludedUnits: 20, Overflow: "REJECT"}
	if _, err := Price(reject, Input{Units: 21}); !errors.Is(err, ErrUncovered) {
		t.Fatal("REJECT overflow")
	}
	fixed := Rule{Model: FixedPerUnit, Currency: "USD", Interval: "MONTHLY", UnitAmountMinor: 4_999, MaxUnits: 50}
	if res, _ := Price(fixed, Input{Units: 3}); res.GrossMinor != 14_997 {
		t.Fatalf("fixed %d", res.GrossMinor)
	}
	if _, err := Price(fixed, Input{Units: 51}); !errors.Is(err, ErrUncovered) {
		t.Fatal("max_units")
	}
	whole := Rule{Model: WholeProperty, Currency: "NGN", Interval: "ANNUAL", UnitAmountMinor: 1_000_000_00, MaxUnitsPerProperty: 12}
	if res, _ := Price(whole, Input{Properties: 2, Units: 18, UnitsPerProperty: 10}); res.GrossMinor != 2_000_000_00 {
		t.Fatalf("whole property %d", res.GrossMinor)
	}
	if _, err := Price(whole, Input{Properties: 1, Units: 14, UnitsPerProperty: 14}); !errors.Is(err, ErrUncovered) {
		t.Fatal("a property beyond the disclosed unit limit")
	}
	inspection := Rule{Model: OneOff, Currency: "NGN", Interval: "ONE_TIME", UnitAmountMinor: 15_000_00}
	if res, _ := Price(inspection, Input{Instances: 2}); res.GrossMinor != 30_000_00 {
		t.Fatalf("one-off %d", res.GrossMinor)
	}
}

func TestPercentageRoundingMinCapAndEstimate(t *testing.T) {
	p := PercentTerms{BasisPoints: 750, Basis: "VERIFIED_COLLECTED_RENT", MinMinor: i64(10_000_00), CapMinor: i64(200_000_00)}
	cases := map[int64]int64{
		1_000_000_00: 75_000_00,  // exact
		1_000_007:    10_000_00,  // below minimum
		5_000_000_00: 200_000_00, // capped
		1_666_667_00: 125_000_03, // 1,666,667.00 × 7.5% = 125,000.025 → half up
	}
	for base, want := range cases {
		if got, err := PercentFee(p, base); err != nil || got != want {
			t.Errorf("fee on %d = %d (%v), want %d", base, got, err, want)
		}
	}
	if v, _ := PercentOf(5, 5000); v != 3 {
		t.Fatalf("2.5 rounds half up to 3, got %d", v)
	}
	r := Rule{Model: Percentage, Currency: "NGN", Interval: "MONTHLY", Percent: &p}
	res, err := Price(r, Input{Units: 4})
	if err != nil || !res.Estimated || len(res.Lines) != 0 || res.Formula == "" {
		t.Fatalf("percentage without base %+v %v", res, err)
	}
	res, _ = Price(r, Input{Units: 4, EstimatedBaseMinor: i64(1_000_000_00)})
	if res.GrossMinor != 75_000_00 || res.Lines[0].Kind != "PERCENT_ESTIMATE" {
		t.Fatalf("estimate %+v", res)
	}
	if len(Validate(Rule{Model: Percentage, Currency: "NGN", Interval: "MONTHLY", Percent: &PercentTerms{BasisPoints: 750, Basis: "PROJECTED_RENT"}})) == 0 {
		t.Fatal("percentages only on verified settled bases")
	}
}

func TestTaxLinesAndOverflow(t *testing.T) {
	l, _ := TaxLine(Tax{Code: "VAT", BasisPoints: 750, PolicyRef: "ng-vat-2026"}, 248_000_00)
	if l.AmountMinor != 18_600_00 || l.Kind != "TAX" {
		t.Fatalf("exclusive VAT %+v", l)
	}
	l, _ = TaxLine(Tax{Code: "VAT", BasisPoints: 750, Inclusive: true, PolicyRef: "ng-vat-2026"}, 107_500)
	if l.AmountMinor != 7_500 || l.Kind != "TAX_INCLUDED" {
		t.Fatalf("inclusive VAT %+v", l)
	}
	huge := Rule{Model: FixedPerUnit, Currency: "NGN", Interval: "MONTHLY", UnitAmountMinor: 9_000_000_000_000_000_000 / 2}
	if _, err := Price(huge, Input{Units: 3}); !errors.Is(err, ErrOverflow) {
		t.Fatalf("overflow must be detected, got %v", err)
	}
}
