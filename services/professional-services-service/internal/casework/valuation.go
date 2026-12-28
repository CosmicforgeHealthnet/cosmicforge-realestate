package casework

import (
	"fmt"
	"math/big"
	"slices"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/engagements"
)

// ValuationData fixes what is valued, for whom and on which basis.
type ValuationData struct {
	Purpose        string    `json:"purpose" schema:"required,enum=SALE|PURCHASE|RENT|LENDING|INSURANCE|TAX|ACCOUNTING|DEVELOPMENT|HOSPITALITY|DISPUTE"`
	Basis          string    `json:"basis" schema:"required,enum=MARKET_VALUE|MARKET_RENT|REINSTATEMENT_COST|INVESTMENT_VALUE|FAIR_VALUE|GROSS_DEVELOPMENT_VALUE"`
	ValuationDate  core.Date `json:"valuation_date" schema:"required,format=date"`
	Currency       string    `json:"currency" schema:"required,format=currency"`
	PropertyType   string    `json:"property_type" schema:"required,min=3,max=100"`
	AreaSQM        string    `json:"area_sqm" schema:"required,format=decimal"`
	Occupancy      string    `json:"occupancy" schema:"required,enum=VACANT|OWNER_OCCUPIED|TENANTED|PART_TENANTED|UNKNOWN"`
	Interest       string    `json:"interest" schema:"required,min=3,max=300"`
	Inspected      bool      `json:"inspected"`
	RoundTo        int64     `json:"round_to_minor" schema:"required,min=1"`
	ValidDays      int       `json:"valid_days" schema:"required,min=1,max=365"`
	Independent    *bool     `json:"independent" schema:"required"`
	Disclosure     string    `json:"disclosure" schema:"required,min=3,max=2000"`
	MethodVersion  string    `json:"method_version" schema:"required,min=2,max=100"`
	FeeOnOutcome   bool      `json:"fee_depends_on_value"`
	OverrideReason string    `json:"override_reason" schema:"max=2000"`
	OverrideMinor  int64     `json:"override_minor" schema:"min=0"`
}

// Adjustment changes a comparable to match the subject.
type Adjustment struct {
	Reason string `json:"reason" schema:"required,min=3,max=200"`
	BPS    int64  `json:"bps" schema:"min=-9000,max=20000"`
}

// Comparable is one piece of market evidence.
type Comparable struct {
	Description string       `json:"description" schema:"required,min=3,max=300"`
	Kind        string       `json:"kind" schema:"required,enum=SALE|LETTING|ASKING_PRICE|OFFER"`
	DealOn      core.Date    `json:"deal_on" schema:"required,format=date"`
	PriceMinor  int64        `json:"price_minor" schema:"required,min=1"`
	Currency    string       `json:"currency" schema:"required,format=currency"`
	AreaSQM     string       `json:"area_sqm" schema:"required,format=decimal"`
	Source      string       `json:"source" schema:"required,min=3,max=300"`
	Permission  bool         `json:"permission_to_use"`
	Verified    bool         `json:"verified"`
	Weight      int64        `json:"weight" schema:"required,min=1,max=100"`
	Adjustments []Adjustment `json:"adjustments" schema:"items=20"`
}

// Method is one calculation. Money is in minor units, rates in basis points.
type Method struct {
	Method            string  `json:"method" schema:"required,enum=COMPARISON|INCOME|COST|RESIDUAL|DCF"`
	Weight            int64   `json:"weight" schema:"required,min=1,max=100"`
	Rationale         string  `json:"rationale" schema:"required,min=10,max=2000"`
	GrossIncome       int64   `json:"gross_income_minor" schema:"min=0"`
	VoidBPS           int64   `json:"void_bps" schema:"min=0,max=10000"`
	Outgoings         int64   `json:"outgoings_minor" schema:"min=0"`
	YieldBPS          int64   `json:"yield_bps" schema:"min=0,max=10000"`
	LandValue         int64   `json:"land_value_minor" schema:"min=0"`
	CostPerSQM        int64   `json:"cost_per_sqm_minor" schema:"min=0"`
	DepreciationBPS   int64   `json:"depreciation_bps" schema:"min=0,max=10000"`
	DevelopmentValue  int64   `json:"development_value_minor" schema:"min=0"`
	DevelopmentCost   int64   `json:"development_cost_minor" schema:"min=0"`
	ProfitBPS         int64   `json:"profit_bps" schema:"min=0,max=10000"`
	CashFlows         []int64 `json:"cash_flows_minor" schema:"items=50"`
	DiscountBPS       int64   `json:"discount_bps" schema:"min=0,max=10000"`
	TerminalValue     int64   `json:"terminal_value_minor" schema:"min=0"`
	InputsAreEvidence bool    `json:"inputs_have_evidence"`
}

// perSQM is the adjusted unit price of a comparable.
func (x Comparable) perSQM() (*big.Rat, error) {
	area, err := core.Rat(x.AreaSQM)
	if err != nil || area.Sign() <= 0 {
		return nil, core.Bad("INVALID_AREA", "The area must be above zero.")
	}
	var bps int64 = 10000
	for _, a := range x.Adjustments {
		bps += a.BPS
	}
	if bps <= 0 {
		return nil, core.Bad("INVALID_ADJUSTMENT", "The adjustments remove the whole price.")
	}
	v := new(big.Rat).Quo(core.Whole(x.PriceMinor), area)
	return v.Mul(v, big.NewRat(bps, 10000)), nil
}

// value computes one method exactly. Every step can be repeated by hand.
func (m Method) value(d ValuationData, comps []Comparable) (*big.Rat, error) {
	area, err := core.Rat(d.AreaSQM)
	if err != nil || area.Sign() <= 0 {
		return nil, core.Bad("INVALID_AREA", "The area must be above zero.")
	}
	rate := func(bps int64) *big.Rat { return big.NewRat(bps, 10000) }
	v := new(big.Rat)
	switch m.Method {
	case "COMPARISON":
		sum, weight := new(big.Rat), new(big.Rat)
		for _, x := range comps {
			unit, err := x.perSQM()
			if err != nil {
				return nil, err
			}
			sum.Add(sum, unit.Mul(unit, core.Whole(x.Weight)))
			weight.Add(weight, core.Whole(x.Weight))
		}
		if weight.Sign() == 0 {
			return nil, core.Refuse("COMPARABLES_REQUIRED", "The comparison method needs verified comparables.")
		}
		v.Mul(sum.Quo(sum, weight), area)
	case "INCOME":
		if m.YieldBPS == 0 || m.GrossIncome == 0 {
			return nil, core.Bad("INPUT_REQUIRED", "The income method needs an income and a yield.")
		}
		v.Mul(core.Whole(m.GrossIncome), rate(10000-m.VoidBPS))
		v.Sub(v, core.Whole(m.Outgoings))
		v.Quo(v, rate(m.YieldBPS))
	case "COST":
		if m.CostPerSQM == 0 {
			return nil, core.Bad("INPUT_REQUIRED", "The cost method needs a cost per square metre.")
		}
		v.Mul(new(big.Rat).Mul(core.Whole(m.CostPerSQM), area), rate(10000-m.DepreciationBPS))
		if d.Basis != "REINSTATEMENT_COST" {
			v.Add(v, core.Whole(m.LandValue))
		}
	case "RESIDUAL":
		if m.DevelopmentValue == 0 || m.DevelopmentCost == 0 {
			return nil, core.Bad("INPUT_REQUIRED", "The residual method needs a development value and cost.")
		}
		v.Mul(core.Whole(m.DevelopmentValue), rate(10000-m.ProfitBPS))
		v.Sub(v, core.Whole(m.DevelopmentCost))
	case "DCF":
		if len(m.CashFlows) == 0 || m.DiscountBPS == 0 {
			return nil, core.Bad("INPUT_REQUIRED", "The cash-flow method needs yearly flows and a discount rate.")
		}
		factor := big.NewRat(1, 1)
		for _, f := range m.CashFlows {
			factor.Quo(factor, rate(10000+m.DiscountBPS))
			v.Add(v, new(big.Rat).Mul(core.Whole(f), factor))
		}
		v.Add(v, new(big.Rat).Mul(core.Whole(m.TerminalValue), factor))
	}
	if v.Sign() <= 0 {
		return nil, core.Refuse("NO_POSITIVE_VALUE", "These inputs give no positive value.")
	}
	return v, nil
}

func init() {
	register(discipline{kind: "VALUATION", tag: "Valuations", reports: []string{"VALUATION_REPORT", "GENERAL_REPORT"}, assess: assessValuation, routes: func(m *Module) []core.Route {
		return slices.Concat(
			header("VALUATION", "valuation", func(c *core.C, _ engagements.Mandate, d *ValuationData) error {
				if a, err := core.Rat(d.AreaSQM); err != nil || a.Sign() <= 0 {
					return core.Bad("INVALID_AREA", "The area must be above zero.")
				}
				if d.OverrideMinor > 0 && len(d.OverrideReason) < 20 {
					return core.Bad("REASON_REQUIRED", "Explain why the value differs from the calculation.")
				}
				return past(c, d.ValuationDate)
			}),
			kindOf[Comparable]{kase: "VALUATION", path: "comparables", kind: "COMPARABLE", summary: "a comparable", check: func(c *core.C, k Case, x *Comparable) error {
				d := into[ValuationData](k.Data)
				if x.Currency != d.Currency {
					return core.Bad("CURRENCY_MISMATCH", "Record comparables in %s.", d.Currency)
				}
				if !x.Permission {
					return core.Bad("PERMISSION_REQUIRED", "Use market evidence only with permission from its source.")
				}
				if _, err := x.perSQM(); err != nil {
					return err
				}
				return past(c, x.DealOn)
			}}.routes(m),
			kindOf[Method]{kase: "VALUATION", path: "methods", kind: "CALCULATION", summary: "a valuation method", check: func(c *core.C, k Case, x *Method) error {
				f, err := load(c, k)
				if err != nil {
					return err
				}
				_, err = x.value(into[ValuationData](k.Data), usable(f))
				return err
			}}.routes(m),
		)
	}})
}

// usable are verified comparables that count.
func usable(f File) []Comparable {
	list, meta := records[Comparable](f, "COMPARABLE")
	var out []Comparable
	for i, x := range list {
		if x.Verified && len(meta[i].EvidenceIDs) > 0 {
			out = append(out, x)
		}
	}
	return out
}

func assessValuation(f File) (r Result) {
	d := into[ValuationData](f.Data)
	if d.Independent == nil || !*d.Independent || d.FeeOnOutcome {
		r.missing(nil, "NOT_INDEPENDENT", "A valuation needs an independent valuer whose fee does not depend on the value.")
	}
	if !d.Inspected {
		r.missing(nil, "NOT_INSPECTED", "Confirm the inspection of the property.")
	}
	ends := core.Day(d.ValuationDate).AddDate(0, 0, d.ValidDays)
	if ends.Before(f.now) {
		r.missing(nil, "VALUATION_EXPIRED", "The valuation date is too old. Start a revaluation.")
	}
	comps := usable(f)
	methods, meta := records[Method](f, "CALCULATION")
	if len(methods) == 0 {
		r.missing(nil, "METHOD_REQUIRED", "Add at least one method.")
	}
	sum, weight, steps := new(big.Rat), new(big.Rat), []map[string]any{}
	for i, m := range methods {
		id := &meta[i].ID
		if m.Method != "COMPARISON" && (!m.InputsAreEvidence || len(meta[i].EvidenceIDs) == 0) {
			r.missing(id, "INPUT_EVIDENCE", "Attach the evidence for the inputs of the %s method.", m.Method)
		}
		if m.Method == "COMPARISON" && len(comps) < 3 {
			r.missing(id, "COMPARABLES", "The comparison method needs three verified comparables; %d are verified.", len(comps))
		}
		v, err := m.value(d, comps)
		if err != nil {
			r.missing(id, "CALCULATION", "The %s method cannot be calculated.", m.Method)
			continue
		}
		steps = append(steps, map[string]any{"method": m.Method, "weight": m.Weight, "value_minor": v.FloatString(2)})
		sum.Add(sum, new(big.Rat).Mul(v, core.Whole(m.Weight)))
		weight.Add(weight, core.Whole(m.Weight))
	}
	out := map[string]any{"currency": d.Currency, "basis": d.Basis, "valuation_date": d.ValuationDate, "valid_until": ends, "methods": steps, "comparables": len(comps), "method_version": d.MethodVersion, "note": "An opinion of value, not a price, offer or completed sale."}
	if weight.Sign() > 0 {
		v := sum.Quo(sum, weight)
		if units, err := core.Round(new(big.Rat).Quo(v, core.Whole(d.RoundTo))); err == nil {
			out["calculated_minor"] = units * d.RoundTo
			out["value_minor"] = units * d.RoundTo
			r.Outcome = fmt.Sprintf("%s %d", d.Currency, units*d.RoundTo)
		}
	}
	if d.OverrideMinor > 0 {
		out["value_minor"], out["override_reason"] = d.OverrideMinor, d.OverrideReason
		r.Outcome = fmt.Sprintf("%s %d", d.Currency, d.OverrideMinor)
	}
	r.Computed = out
	r.Favourable = len(r.Missing) == 0
	return r
}
