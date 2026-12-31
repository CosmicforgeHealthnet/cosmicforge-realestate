// Package pricing is the deterministic management-fee engine (spec §§5-6).
// It has no I/O: a published price rule and a canonical quantity produce the
// same itemised result every time. All money is integer minor units of one
// currency; percentages are integer basis points with half-up rounding to
// the minor unit. Nothing is ever inferred: a quantity a rule does not cover
// is rejected, not priced.
package pricing

import (
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"sort"
	"strings"
)

// Model is a price-book primitive.
type Model string

const (
	FixedPerUnit  Model = "FIXED_PER_UNIT"
	Volume        Model = "VOLUME"
	Bundle        Model = "PORTFOLIO_BUNDLE"
	WholeProperty Model = "WHOLE_PROPERTY"
	Percentage    Model = "PERCENTAGE"
	OneOff        Model = "ONE_OFF"
)

// Mode is how volume tiers apply.
type Mode string

const (
	// AllUnits prices every unit at the rate of the tier the total falls in.
	AllUnits Mode = "ALL_UNITS"
	// Marginal prices each unit at the rate of the tier it falls in.
	Marginal Mode = "MARGINAL"
)

// Intervals.
var Intervals = []string{"MONTHLY", "QUARTERLY", "ANNUAL", "ONE_TIME"}

// Percentage bases (verified amounts only, read from Payment at billing).
var Bases = []string{"VERIFIED_COLLECTED_RENT", "SETTLED_BOOKING_REVENUE"}

// Tier is an inclusive unit bracket; To nil is open-ended.
type Tier struct {
	From        int   `json:"from"`
	To          *int  `json:"to,omitempty"`
	AmountMinor int64 `json:"amount_minor"`
}

// BundleTerms is a fixed price for included units.
type BundleTerms struct {
	AmountMinor   int64 `json:"amount_minor"`
	IncludedUnits int   `json:"included_units"`
	// Overflow is REJECT or PER_UNIT (OverflowUnitMinor per excess unit).
	Overflow          string `json:"overflow"`
	OverflowUnitMinor int64  `json:"overflow_unit_minor,omitempty"`
}

// PercentTerms is a fee on a verified settled base.
type PercentTerms struct {
	BasisPoints int    `json:"basis_points"`
	Basis       string `json:"basis"`
	MinMinor    *int64 `json:"min_minor,omitempty"`
	CapMinor    *int64 `json:"cap_minor,omitempty"`
}

// Tax is an itemised tax line from a configured policy.
type Tax struct {
	Code        string `json:"code"`
	BasisPoints int    `json:"basis_points"`
	// Inclusive taxes are already in the price and are shown, not added.
	Inclusive bool   `json:"inclusive"`
	PolicyRef string `json:"policy_ref"`
}

// Rule is one priced service.
type Rule struct {
	Model    Model  `json:"model"`
	Currency string `json:"currency"`
	Interval string `json:"interval"`
	// UnitAmountMinor: per unit (FIXED_PER_UNIT), per property
	// (WHOLE_PROPERTY) or per instance (ONE_OFF).
	UnitAmountMinor int64         `json:"unit_amount_minor,omitempty"`
	Mode            Mode          `json:"mode,omitempty"`
	Tiers           []Tier        `json:"tiers,omitempty"`
	Bundle          *BundleTerms  `json:"bundle,omitempty"`
	Percent         *PercentTerms `json:"percent,omitempty"`
	// MaxUnitsPerProperty discloses WHOLE_PROPERTY coverage limits.
	MaxUnitsPerProperty int `json:"max_units_per_property,omitempty"`
	// MinUnits/MaxUnits bound eligibility (0 = no bound).
	MinUnits int `json:"min_units,omitempty"`
	MaxUnits int `json:"max_units,omitempty"`
	// NonMonotonicAccepted records the manager's explicit confirmation that
	// the total may fall as units are added.
	NonMonotonicAccepted bool `json:"non_monotonic_accepted,omitempty"`
}

// Problem is a validation finding.
type Problem struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

var currencyRE = regexp.MustCompile(`^[A-Z]{3}$`)

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// Validate returns blocking problems. A non-monotonic total is blocking
// unless NonMonotonicAccepted is set (spec §5: explicit confirmation).
func Validate(r Rule) []Problem {
	var ps []Problem
	add := func(code, format string, args ...any) { ps = append(ps, Problem{code, fmt.Sprintf(format, args...)}) }
	if !currencyRE.MatchString(r.Currency) {
		add("INVALID_CURRENCY", "currency must be an ISO 4217 code")
	}
	if !contains(Intervals, r.Interval) {
		add("INVALID_INTERVAL", "interval must be one of %s", strings.Join(Intervals, ", "))
	}
	if (r.Model == OneOff) != (r.Interval == "ONE_TIME") {
		add("INVALID_INTERVAL", "ONE_OFF prices use interval ONE_TIME, and only they do")
	}
	if r.MinUnits < 0 || r.MaxUnits < 0 || r.MaxUnits > 0 && r.MaxUnits < r.MinUnits {
		add("INVALID_BOUNDS", "min_units/max_units are invalid")
	}
	switch r.Model {
	case FixedPerUnit, OneOff:
		if r.UnitAmountMinor <= 0 {
			add("INVALID_AMOUNT", "unit_amount_minor must be positive")
		}
	case WholeProperty:
		if r.UnitAmountMinor <= 0 || r.MaxUnitsPerProperty <= 0 {
			add("INVALID_AMOUNT", "unit_amount_minor and max_units_per_property must be positive")
		}
	case Volume:
		if r.Mode != AllUnits && r.Mode != Marginal {
			add("INVALID_MODE", "volume pricing needs mode ALL_UNITS or MARGINAL")
		}
		ps = append(ps, validateTiers(r.Tiers)...)
		if len(ps) == 0 && !r.NonMonotonicAccepted {
			if drops := NonMonotonic(r, 0); len(drops) > 0 {
				add("NON_MONOTONIC_TOTAL", "the total falls when going from %d to %d units; confirm explicitly or change the tiers", drops[0], drops[0]+1)
			}
		}
	case Bundle:
		b := r.Bundle
		switch {
		case b == nil || b.AmountMinor <= 0 || b.IncludedUnits <= 0:
			add("INVALID_BUNDLE", "bundle needs a positive amount_minor and included_units")
		case b.Overflow == "PER_UNIT" && b.OverflowUnitMinor <= 0:
			add("INVALID_BUNDLE", "PER_UNIT overflow needs a positive overflow_unit_minor")
		case b.Overflow != "PER_UNIT" && b.Overflow != "REJECT":
			add("INVALID_BUNDLE", "overflow must be REJECT or PER_UNIT")
		}
	case Percentage:
		p := r.Percent
		switch {
		case p == nil || p.BasisPoints <= 0 || p.BasisPoints > 10000:
			add("INVALID_PERCENTAGE", "basis_points must be 1-10000")
		case !contains(Bases, p.Basis):
			add("INVALID_PERCENTAGE", "basis must be one of %s", strings.Join(Bases, ", "))
		case p.MinMinor != nil && *p.MinMinor < 0 || p.CapMinor != nil && *p.CapMinor <= 0 || p.MinMinor != nil && p.CapMinor != nil && *p.CapMinor < *p.MinMinor:
			add("INVALID_PERCENTAGE", "min_minor/cap_minor are invalid")
		}
	default:
		add("INVALID_MODEL", "unknown pricing model %q", r.Model)
	}
	return ps
}

func validateTiers(ts []Tier) []Problem {
	var ps []Problem
	if len(ts) == 0 {
		return []Problem{{"INVALID_TIERS", "at least one tier is required"}}
	}
	sorted := append([]Tier(nil), ts...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].From < sorted[j].From })
	next := 1
	for i, t := range sorted {
		switch {
		case t.AmountMinor <= 0:
			ps = append(ps, Problem{"INVALID_TIERS", fmt.Sprintf("tier from %d has a non-positive amount", t.From)})
		case t.From != next:
			if t.From < next {
				ps = append(ps, Problem{"OVERLAPPING_TIERS", fmt.Sprintf("tier from %d overlaps the previous tier", t.From)})
			} else {
				ps = append(ps, Problem{"TIER_GAP", fmt.Sprintf("units %d-%d are not covered", next, t.From-1)})
			}
		case t.To != nil && *t.To < t.From:
			ps = append(ps, Problem{"INVALID_TIERS", fmt.Sprintf("tier from %d ends before it starts", t.From)})
		case t.To == nil && i != len(sorted)-1:
			ps = append(ps, Problem{"OVERLAPPING_TIERS", "only the last tier can be open-ended"})
		}
		if len(ps) > 0 {
			return ps
		}
		if t.To != nil {
			next = *t.To + 1
		}
	}
	return ps
}

// Input is the canonical quantity being priced.
type Input struct {
	// Units: distinct canonical manageable units (counted once).
	Units int
	// Properties: distinct canonical properties (WHOLE_PROPERTY).
	Properties int
	// UnitsPerProperty: the largest unit count of any selected property.
	UnitsPerProperty int
	// Instances: service instances (ONE_OFF).
	Instances int
	// EstimatedBaseMinor is an optional illustrative base for a PERCENTAGE
	// estimate; it is never a settled amount.
	EstimatedBaseMinor *int64
}

// Line is one itemised calculation line.
type Line struct {
	Kind            string `json:"kind"`
	Description     string `json:"description"`
	Quantity        int    `json:"quantity"`
	UnitAmountMinor int64  `json:"unit_amount_minor"`
	AmountMinor     int64  `json:"amount_minor"`
	TierFrom        int    `json:"tier_from,omitempty"`
	TierTo          *int   `json:"tier_to,omitempty"`
}

// Result is an itemised price.
type Result struct {
	Currency string `json:"currency"`
	Interval string `json:"interval"`
	Lines    []Line `json:"lines"`
	// GrossMinor is the sum of lines before taxes.
	GrossMinor int64 `json:"gross_minor"`
	// Formula is the human-readable calculation (always shown).
	Formula string `json:"formula"`
	// Estimated is true for PERCENTAGE: the payable amount depends on the
	// verified base at billing time.
	Estimated bool `json:"estimated"`
}

// Errors returned by Price.
var (
	ErrInvalidRule = errors.New("pricing: the rule is invalid")
	ErrUncovered   = errors.New("pricing: the quantity is not covered by the published rule")
	ErrOverflow    = errors.New("pricing: amount overflow")
)

func mul(a int64, b int) (int64, error) {
	if b < 0 || a < 0 {
		return 0, ErrOverflow
	}
	r := new(big.Int).Mul(big.NewInt(a), big.NewInt(int64(b)))
	if !r.IsInt64() {
		return 0, ErrOverflow
	}
	return r.Int64(), nil
}

func sum(a, b int64) (int64, error) {
	r := new(big.Int).Add(big.NewInt(a), big.NewInt(b))
	if !r.IsInt64() {
		return 0, ErrOverflow
	}
	return r.Int64(), nil
}

// PercentOf returns base * bp / 10000 rounded half up to the minor unit.
func PercentOf(base int64, bp int) (int64, error) {
	if base < 0 || bp < 0 {
		return 0, ErrOverflow
	}
	n := new(big.Int).Mul(big.NewInt(base), big.NewInt(int64(bp)))
	n.Add(n, big.NewInt(5000))
	n.Quo(n, big.NewInt(10000))
	if !n.IsInt64() {
		return 0, ErrOverflow
	}
	return n.Int64(), nil
}

func tierLabel(t Tier) string {
	if t.To == nil {
		return fmt.Sprintf("units %d+", t.From)
	}
	if *t.To == t.From {
		return fmt.Sprintf("unit %d", t.From)
	}
	return fmt.Sprintf("units %d-%d", t.From, *t.To)
}

// Price computes the itemised price of in under r.
func Price(r Rule, in Input) (Result, error) {
	if ps := Validate(r); len(ps) > 0 {
		return Result{}, fmt.Errorf("%w: %s", ErrInvalidRule, ps[0].Message)
	}
	res := Result{Currency: r.Currency, Interval: r.Interval}
	quantity := in.Units
	if r.Model == WholeProperty {
		quantity = in.Properties
	}
	if r.Model == OneOff {
		quantity = in.Instances
	}
	if quantity <= 0 || r.MinUnits > 0 && in.Units < r.MinUnits || r.MaxUnits > 0 && in.Units > r.MaxUnits {
		return Result{}, ErrUncovered
	}
	line := func(kind, desc string, q int, unit int64) error {
		amt, err := mul(unit, q)
		if err != nil {
			return err
		}
		res.Lines = append(res.Lines, Line{Kind: kind, Description: desc, Quantity: q, UnitAmountMinor: unit, AmountMinor: amt})
		res.GrossMinor, err = sum(res.GrossMinor, amt)
		return err
	}
	var parts []string
	switch r.Model {
	case FixedPerUnit:
		if err := line("UNIT", "per unit", quantity, r.UnitAmountMinor); err != nil {
			return Result{}, err
		}
		parts = append(parts, fmt.Sprintf("%d × %d", quantity, r.UnitAmountMinor))
	case OneOff:
		if err := line("INSTANCE", "per service instance", quantity, r.UnitAmountMinor); err != nil {
			return Result{}, err
		}
		parts = append(parts, fmt.Sprintf("%d × %d", quantity, r.UnitAmountMinor))
	case WholeProperty:
		if in.UnitsPerProperty > r.MaxUnitsPerProperty {
			return Result{}, ErrUncovered
		}
		if err := line("PROPERTY", fmt.Sprintf("per property (up to %d units each)", r.MaxUnitsPerProperty), quantity, r.UnitAmountMinor); err != nil {
			return Result{}, err
		}
		parts = append(parts, fmt.Sprintf("%d × %d", quantity, r.UnitAmountMinor))
	case Volume:
		tiers := append([]Tier(nil), r.Tiers...)
		sort.Slice(tiers, func(i, j int) bool { return tiers[i].From < tiers[j].From })
		last := tiers[len(tiers)-1]
		if last.To != nil && quantity > *last.To {
			return Result{}, ErrUncovered
		}
		if r.Mode == AllUnits {
			for _, t := range tiers {
				if quantity >= t.From && (t.To == nil || quantity <= *t.To) {
					if err := line("TIER", "all units at "+tierLabel(t)+" rate", quantity, t.AmountMinor); err != nil {
						return Result{}, err
					}
					res.Lines[len(res.Lines)-1].TierFrom, res.Lines[len(res.Lines)-1].TierTo = t.From, t.To
					parts = append(parts, fmt.Sprintf("%d × %d", quantity, t.AmountMinor))
				}
			}
		} else {
			for _, t := range tiers {
				if quantity < t.From {
					break
				}
				upper := quantity
				if t.To != nil && *t.To < upper {
					upper = *t.To
				}
				q := upper - t.From + 1
				if err := line("TIER", tierLabel(t), q, t.AmountMinor); err != nil {
					return Result{}, err
				}
				res.Lines[len(res.Lines)-1].TierFrom, res.Lines[len(res.Lines)-1].TierTo = t.From, t.To
				parts = append(parts, fmt.Sprintf("%d × %d", q, t.AmountMinor))
			}
		}
	case Bundle:
		b := r.Bundle
		if err := line("BUNDLE", fmt.Sprintf("bundle of up to %d units", b.IncludedUnits), 1, b.AmountMinor); err != nil {
			return Result{}, err
		}
		parts = append(parts, fmt.Sprintf("%d", b.AmountMinor))
		if excess := quantity - b.IncludedUnits; excess > 0 {
			if b.Overflow != "PER_UNIT" {
				return Result{}, ErrUncovered
			}
			if err := line("OVERFLOW", "units beyond the bundle", excess, b.OverflowUnitMinor); err != nil {
				return Result{}, err
			}
			parts = append(parts, fmt.Sprintf("%d × %d", excess, b.OverflowUnitMinor))
		}
	case Percentage:
		p := r.Percent
		res.Estimated = true
		res.Formula = fmt.Sprintf("%d bp × %s", p.BasisPoints, strings.ToLower(strings.ReplaceAll(p.Basis, "_", " ")))
		if p.MinMinor != nil {
			res.Formula += fmt.Sprintf(", minimum %d %s minor units", *p.MinMinor, r.Currency)
		}
		if p.CapMinor != nil {
			res.Formula += fmt.Sprintf(", cap %d %s minor units", *p.CapMinor, r.Currency)
		}
		if in.EstimatedBaseMinor != nil {
			fee, err := PercentFee(*p, *in.EstimatedBaseMinor)
			if err != nil {
				return Result{}, err
			}
			res.Lines = append(res.Lines, Line{Kind: "PERCENT_ESTIMATE", Description: "estimate on an illustrative base, not a settled amount", Quantity: 1, UnitAmountMinor: fee, AmountMinor: fee})
			res.GrossMinor = fee
		}
		return res, nil
	}
	res.Formula = strings.Join(parts, " + ") + fmt.Sprintf(" = %d %s minor units", res.GrossMinor, r.Currency)
	return res, nil
}

// PercentFee applies a percentage to a verified base with min and cap.
func PercentFee(p PercentTerms, base int64) (int64, error) {
	fee, err := PercentOf(base, p.BasisPoints)
	if err != nil {
		return 0, err
	}
	if p.MinMinor != nil && fee < *p.MinMinor {
		fee = *p.MinMinor
	}
	if p.CapMinor != nil && fee > *p.CapMinor {
		fee = *p.CapMinor
	}
	return fee, nil
}

// TaxLine computes an itemised tax line for gross under t.
func TaxLine(t Tax, gross int64) (Line, error) {
	amt, err := PercentOf(gross, t.BasisPoints)
	if err != nil {
		return Line{}, err
	}
	kind := "TAX"
	if t.Inclusive {
		// The tax contained in an inclusive price: gross × bp / (10000 + bp).
		n := new(big.Int).Mul(big.NewInt(gross), big.NewInt(int64(t.BasisPoints)))
		d := big.NewInt(int64(10000 + t.BasisPoints))
		n.Add(n, new(big.Int).Quo(d, big.NewInt(2)))
		n.Quo(n, d)
		amt, kind = n.Int64(), "TAX_INCLUDED"
	}
	return Line{Kind: kind, Description: fmt.Sprintf("%s %d bp (%s)", t.Code, t.BasisPoints, t.PolicyRef), Quantity: 1, UnitAmountMinor: amt, AmountMinor: amt}, nil
}

// NonMonotonic lists quantities q (1 ≤ q < limit) where the total for q+1
// is lower than for q. limit 0 checks up to just past the last bounded tier.
func NonMonotonic(r Rule, limit int) []int {
	if r.Model != Volume || len(validateTiers(r.Tiers)) > 0 {
		return nil
	}
	if limit == 0 {
		for _, t := range r.Tiers {
			if t.To != nil && *t.To+2 > limit {
				limit = *t.To + 2
			}
			if t.From+1 > limit {
				limit = t.From + 1
			}
		}
	}
	probe := r
	probe.NonMonotonicAccepted = true
	var out []int
	prev := int64(-1)
	for q := 1; q <= limit; q++ {
		res, err := Price(probe, Input{Units: q})
		if err != nil {
			break
		}
		if prev >= 0 && res.GrossMinor < prev {
			out = append(out, q-1)
		}
		prev = res.GrossMinor
	}
	return out
}

// Point is one preview point.
type Point struct {
	Units      int    `json:"units"`
	GrossMinor int64  `json:"gross_minor"`
	Formula    string `json:"formula"`
}

// Preview prices the boundary quantities of r (each tier start and end, and
// the bundle edge) so the manager sees every transition before publishing.
func Preview(r Rule) []Point {
	qs := map[int]bool{1: true}
	for _, t := range r.Tiers {
		qs[t.From] = true
		if t.From > 1 {
			qs[t.From-1] = true
		}
		if t.To != nil {
			qs[*t.To] = true
			qs[*t.To+1] = true
		}
	}
	if r.Bundle != nil {
		qs[r.Bundle.IncludedUnits] = true
		qs[r.Bundle.IncludedUnits+1] = true
	}
	keys := make([]int, 0, len(qs))
	for q := range qs {
		keys = append(keys, q)
	}
	sort.Ints(keys)
	probe := r
	probe.NonMonotonicAccepted = true
	var out []Point
	for _, q := range keys {
		in := Input{Units: q, Properties: q, Instances: q, UnitsPerProperty: 1}
		if res, err := Price(probe, in); err == nil {
			out = append(out, Point{Units: q, GrossMinor: res.GrossMinor, Formula: res.Formula})
		}
	}
	return out
}
