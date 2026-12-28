package casework

import (
	"math/big"
	"slices"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/engagements"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

// CostData fixes the plan. Amounts are in minor units of one currency.
type CostData struct {
	Stage          string    `json:"stage" schema:"required,enum=ESTIMATE|TENDER|CONTRACT|FINAL_ACCOUNT|LIFECYCLE"`
	Currency       string    `json:"currency" schema:"required,format=currency"`
	CeilingMinor   int64     `json:"ceiling_minor" schema:"min=0"` // approved by the source
	ContingencyBPS int64     `json:"contingency_bps" schema:"min=0,max=5000"`
	TaxBPS         int64     `json:"tax_bps" schema:"min=0,max=5000"`
	RateSource     string    `json:"rate_source" schema:"required,min=3,max=500"`
	RatesOn        core.Date `json:"rates_on" schema:"required,format=date"`
	Assumptions    string    `json:"assumptions" schema:"max=3000"`
}

// BOQLine is one priced quantity. DrawingID ties it to an approved drawing.
type BOQLine struct {
	Section     string  `json:"section" schema:"required,min=1,max=100"`
	Type        string  `json:"type" schema:"required,enum=MATERIAL|LABOUR|TRADE|EQUIPMENT_HIRE|PRELIMINARY|PROVISIONAL|FEE"`
	Description string  `json:"description" schema:"required,min=3,max=500"`
	Quantity    string  `json:"quantity" schema:"required,format=decimal"`
	Unit        string  `json:"unit" schema:"required,min=1,max=30"`
	RateMinor   int64   `json:"rate_minor" schema:"required,min=1"`
	WasteBPS    int64   `json:"waste_bps" schema:"min=0,max=5000"`
	Deposit     int64   `json:"refundable_deposit_minor" schema:"min=0"`
	LeadDays    int     `json:"lead_days" schema:"min=0,max=1000"`
	HirePeriods int64   `json:"hire_periods" schema:"min=0,max=1000"`
	TaxExempt   bool    `json:"tax_exempt"`
	DrawingID   *ids.ID `json:"drawing_id"`
}

// Tender is one bidder's price per line, compared on the same scope.
type Tender struct {
	Bidder      string       `json:"bidder" schema:"required,min=2,max=200"`
	Rates       []TenderRate `json:"rates" schema:"required,items=1000"`
	Exclusions  []string     `json:"exclusions" schema:"max=500,items=50"`
	ProgramDays int          `json:"program_days" schema:"required,min=1,max=10000"`
	Reference   string       `json:"reference" schema:"max=200"`
}

// TenderRate prices one line.
type TenderRate struct {
	LineID    ids.ID `json:"line_id" schema:"required"`
	RateMinor int64  `json:"rate_minor" schema:"required,min=1"`
}

// Variation changes the approved cost. It counts only after the client
// approved this exact version.
type Variation struct {
	Title       string  `json:"title" schema:"required,min=3,max=200"`
	Reason      string  `json:"reason" schema:"required,min=5,max=2000"`
	AmountMinor int64   `json:"amount_minor" schema:"min=-9000000000000,max=9000000000000"`
	DelayDays   int     `json:"delay_days" schema:"min=0,max=5000"`
	DrawingID   *ids.ID `json:"drawing_id"`
}

// Actual is work measured or money confirmed by its owner.
type Actual struct {
	LineID      *ids.ID   `json:"line_id"`
	Kind        string    `json:"kind" schema:"required,enum=COMMITTED|CERTIFIED|INVOICED|PAID|REFUNDED|RETAINED"`
	AmountMinor int64     `json:"amount_minor" schema:"required,min=1"`
	OnDate      core.Date `json:"on_date" schema:"required,format=date"`
	Source      string    `json:"source" schema:"required,enum=PAYMENT|VENDOR_ARTISAN|PROPERTY_OPERATIONS|CONTRACT|SITE_MEASUREMENT"`
	Reference   string    `json:"reference" schema:"required,min=3,max=200"`
}

// amount is the exact cost of a line with waste, rounded once.
func (l BOQLine) amount(rate int64) (int64, error) {
	q, err := core.Rat(l.Quantity)
	if err != nil || q.Sign() <= 0 {
		return 0, core.Bad("INVALID_QUANTITY", "The quantity must be above zero.")
	}
	v := new(big.Rat).Mul(q, core.Whole(rate))
	v.Mul(v, big.NewRat(10000+l.WasteBPS, 10000))
	if l.HirePeriods > 0 {
		v.Mul(v, core.Whole(l.HirePeriods))
	}
	return core.Round(v)
}

func drawing(c *core.C, k Case, id *ids.ID) error {
	if id == nil {
		return nil
	}
	state := ""
	ok, err := c.Scan([]any{&state}, `SELECT e.state FROM case_entries e JOIN mandates a ON a.id=e.mandate_id JOIN mandates b ON b.id=$2 WHERE e.id=$1 AND e.kind='DRAWING' AND (a.id=b.id OR a.project_ref=b.project_ref AND a.party_id=b.party_id OR a.property_ref=b.property_ref AND a.party_id=b.party_id)`, id, k.MandateID)
	if err != nil {
		return err
	}
	if !ok {
		return core.Bad("WRONG_PROJECT", "This drawing does not belong to the project.")
	}
	if state != "APPROVED" {
		return core.Refuse("DRAWING_NOT_APPROVED", "Use an approved, current drawing. This one is "+state+".")
	}
	return nil
}

func init() {
	register(discipline{kind: "COST", tag: "Quantity surveying", reports: []string{"COST_REPORT", "COST_CERTIFICATE", "GENERAL_REPORT"}, assess: assessCost, routes: func(m *Module) []core.Route {
		m.on("VARIATION", decided)
		m.on("BOQ", func(c *core.C, a Approval) error {
			k, err := core.One[Case](c, "case", `cases WHERE id=$1 FOR UPDATE`, a.SubjectID)
			if err != nil || a.State != "APPROVED" {
				return err
			}
			f, err := load(c, k)
			if err != nil {
				return err
			}
			if into[billed](a.Detail).Bill != bill(f) {
				return core.Refuse("TERMS_CHANGED", "The bill changed after it was sent to you. Ask for the new version.")
			}
			return nil
		})
		return slices.Concat(
			header("COST", "cost", func(c *core.C, _ engagements.Mandate, d *CostData) error { return past(c, d.RatesOn) }),
			kindOf[BOQLine]{kase: "COST", path: "lines", kind: "BOQ_LINE", summary: "a bill of quantities line", check: func(c *core.C, k Case, v *BOQLine) error {
				if (v.Type == "EQUIPMENT_HIRE") != (v.HirePeriods > 0) {
					return core.Bad("INVALID_HIRE", "Give hire periods for hired equipment only.")
				}
				if v.Deposit > 0 && v.Type != "EQUIPMENT_HIRE" {
					return core.Bad("INVALID_DEPOSIT", "Only hired equipment has a refundable deposit.")
				}
				if _, err := v.amount(v.RateMinor); err != nil {
					return err
				}
				if err := baseline(c, k); err != nil {
					return err
				}
				return drawing(c, k, v.DrawingID)
			}}.routes(m),
			kindOf[Tender]{kase: "COST", path: "tenders", kind: "TENDER", summary: "a tender for comparison", proof: true, check: func(c *core.C, k Case, v *Tender) error {
				seen := map[ids.ID]bool{}
				for _, x := range v.Rates {
					if ok, err := c.Exists(`case_entries WHERE id=$1 AND case_id=$2 AND kind='BOQ_LINE' AND state<>'REMOVED'`, x.LineID, k.ID); err != nil || !ok || seen[x.LineID] {
						return core.Bad("UNKNOWN_LINE", "A tender rate is for an unknown or repeated line.")
					}
					seen[x.LineID] = true
				}
				return nil
			}}.routes(m),
			kindOf[Variation]{kase: "COST", path: "variations", kind: "VARIATION", summary: "a variation; it counts after the client approves it", check: func(c *core.C, k Case, v *Variation) error {
				if v.AmountMinor == 0 && v.DelayDays == 0 {
					return core.Bad("EMPTY_VARIATION", "Give an amount or a delay.")
				}
				return drawing(c, k, v.DrawingID)
			}, added: func(c *core.C, _ *Module, k Case, e Entry, v Variation) error {
				man, err := core.One[engagements.Mandate](c, "mandate", `mandates WHERE id=$1`, k.MandateID)
				if err != nil {
					return err
				}
				d := into[CostData](k.Data)
				f, err := load(c, k)
				if err != nil {
					return err
				}
				t := total(f, d)
				after := t.net + t.variations + v.AmountMinor
				if d.CeilingMinor > 0 && after > d.CeilingMinor {
					return core.Refuse("OVER_CEILING", "This variation passes the approved ceiling. The property's owner must raise the ceiling first.")
				}
				_, err = Ask(c, man, "VARIATION", e.ID, v.Title, map[string]any{"version": e.Version, "variation": v, "cost_before_minor": t.net + t.variations, "cost_after_minor": after, "ceiling_minor": d.CeilingMinor}, v.AmountMinor, d.Currency)
				return err
			}}.routes(m),
			kindOf[Actual]{kase: "COST", path: "actuals", kind: "ACTUAL", summary: "a committed, certified, invoiced or paid amount with its source", proof: true, check: func(c *core.C, k Case, v *Actual) error {
				if (v.Kind == "PAID" || v.Kind == "REFUNDED") && v.Source != "PAYMENT" && v.Source != "PROPERTY_OPERATIONS" {
					return core.Bad("WRONG_SOURCE", "Paid amounts come from a payment record.")
				}
				if dup, err := c.Exists(`case_entries WHERE case_id=$1 AND kind='ACTUAL' AND state<>'REMOVED' AND data->>'kind'=$2 AND data->>'reference'=$3 AND id IS DISTINCT FROM $4`, k.ID, v.Kind, v.Reference, c.ID("entry_id")); err != nil || dup {
					if err != nil {
						return err
					}
					return core.Refuse("DUPLICATE", "This reference is already recorded.")
				}
				return past(c, v.OnDate)
			}}.routes(m),
			[]core.Route{core.Post("/cases/{id}/cost/submit", "case.edit", "Ask the client to approve this exact bill as the baseline", func(c *core.C, _ core.None) (Approval, error) {
				k, man, err := editable(c, c.ID("id"), "COST")
				if err != nil {
					return Approval{}, err
				}
				f, r, err := m.assess(c, k)
				if err != nil {
					return Approval{}, err
				}
				if len(r.Missing) > 0 {
					return Approval{}, core.Refuse("CASE_NOT_READY", r.Missing[0].Detail)
				}
				d := into[CostData](k.Data)
				t := total(f, d)
				if d.CeilingMinor > 0 && t.net > d.CeilingMinor {
					return Approval{}, core.Refuse("OVER_CEILING", "The bill passes the approved ceiling.")
				}
				return Ask(c, man, "BOQ", k.ID, "Bill of quantities: "+k.Title, map[string]any{"total_minor": t.net, "deposits_minor": t.deposits, "currency": d.Currency, "bill_digest": bill(f)}, t.net, d.Currency)
			})},
		)
	}})
}

// billed is what an approval pins.
type billed struct {
	Version int64  `json:"version"`
	Bill    string `json:"bill_digest"`
}

func baseline(c *core.C, k Case) error {
	ok, err := c.Exists(`approvals WHERE subject_type='BOQ' AND subject_id=$1 AND state='APPROVED'`, k.ID)
	if err == nil && ok {
		err = core.Refuse("BASELINE_APPROVED", "The client approved this bill. Record a variation.")
	}
	return err
}

// decided closes a variation as its client answered.
func decided(c *core.C, a Approval) error {
	e, err := core.One[Entry](c, "record", `case_entries WHERE id=$1 FOR UPDATE`, a.SubjectID)
	if err != nil {
		return err
	}
	if into[billed](a.Detail).Version != e.Version || e.State != "OPEN" {
		return core.Refuse("TERMS_CHANGED", "The variation changed. Read the new version.")
	}
	to := "REMOVED"
	if a.State == "APPROVED" {
		to = "APPROVED"
	}
	_, err = core.Transition[Entry](c, "case_entries", e.Base, to, core.Set{"resolution": "Client: " + a.State, "resolved_at": c.Now()})
	return err
}

func (m *Module) on(subject string, f func(*core.C, Approval) error) {
	if m.Decided == nil {
		m.Decided = map[string]func(*core.C, Approval) error{}
	}
	m.Decided[subject] = f
}

type totals struct {
	lines, contingency, tax, net, deposits, variations int64
	perLine                                            map[ids.ID]int64
	delay                                              int
}

// bill is the digest of the lines that an approval covers.
func bill(f File) string {
	lines := f.of("BOQ_LINE")
	out := make([]any, 0, len(lines))
	for _, l := range lines {
		out = append(out, []any{l.ID, l.Version, l.Data})
	}
	return security.SHA256Hex(encode([]any{f.Data, out}))
}

func total(f File, d CostData) (t totals) {
	t.perLine = map[ids.ID]int64{}
	var taxable int64
	lines, meta := records[BOQLine](f, "BOQ_LINE")
	for i, l := range lines {
		v, err := l.amount(l.RateMinor)
		if err != nil {
			continue
		}
		t.perLine[meta[i].ID] = v
		t.lines += v
		t.deposits += l.Deposit
		if !l.TaxExempt {
			taxable += v
		}
	}
	t.contingency, _ = core.BPS(t.lines, d.ContingencyBPS)
	t.tax, _ = core.BPS(taxable, d.TaxBPS)
	t.net = t.lines + t.contingency + t.tax
	vars, meta := records[Variation](f, "VARIATION")
	for i, v := range vars {
		if meta[i].State == "APPROVED" {
			t.variations += v.AmountMinor
			t.delay += v.DelayDays
		}
	}
	return t
}

func assessCost(f File) (r Result) {
	d := into[CostData](f.Data)
	lines, meta := records[BOQLine](f, "BOQ_LINE")
	if len(lines) == 0 {
		r.missing(nil, "NO_LINES", "Add the bill of quantities.")
	}
	for i, l := range lines {
		if l.DrawingID != nil && f.stale[l.DrawingID.String()] {
			r.missing(&meta[i].ID, "STALE_DRAWING", "%s uses a drawing that was replaced.", l.Description)
		}
	}
	vars, meta := records[Variation](f, "VARIATION")
	open := 0
	for i, v := range vars {
		if meta[i].State == "OPEN" {
			open++
			r.adverse(&meta[i].ID, "VARIATION_OPEN", "The client has not decided on “%s”.", v.Title)
		}
		if meta[i].State == "APPROVED" && v.DrawingID != nil && f.stale[v.DrawingID.String()] {
			r.missing(&meta[i].ID, "STALE_DRAWING", "“%s” uses a drawing that was replaced.", v.Title)
		}
	}
	t := total(f, d)
	revised := t.net + t.variations
	if d.CeilingMinor > 0 && revised > d.CeilingMinor {
		r.adverse(nil, "OVER_CEILING", "The cost passes the approved ceiling.")
	}
	sums := map[string]int64{"COMMITTED": 0, "CERTIFIED": 0, "INVOICED": 0, "PAID": 0, "REFUNDED": 0, "RETAINED": 0}
	actuals, _ := records[Actual](f, "ACTUAL")
	for _, a := range actuals {
		sums[a.Kind] += a.AmountMinor
	}
	if sums["CERTIFIED"] > revised {
		r.adverse(nil, "OVER_CERTIFIED", "More work is certified than the approved cost.")
	}
	netPaid := sums["PAID"] - sums["REFUNDED"]
	if netPaid > sums["CERTIFIED"] && sums["CERTIFIED"] > 0 {
		r.adverse(nil, "PAID_AHEAD", "More is paid than certified.")
	}
	if d.Stage == "FINAL_ACCOUNT" {
		if open > 0 {
			r.missing(nil, "VARIATION_OPEN", "Decide every variation before the final account.")
		}
		if sums["CERTIFIED"] == 0 {
			r.missing(nil, "NOTHING_CERTIFIED", "Record the certified work.")
		}
	}
	compared := []map[string]any{}
	tenders, meta := records[Tender](f, "TENDER")
	for i, x := range tenders {
		row := map[string]any{"tender_id": meta[i].ID, "bidder": x.Bidder, "program_days": x.ProgramDays, "exclusions": len(x.Exclusions)}
		rates := map[ids.ID]int64{}
		for _, q := range x.Rates {
			rates[q.LineID] = q.RateMinor
		}
		var priced, filled int64
		gaps := 0
		for j, m := range f.of("BOQ_LINE") {
			if rate, ok := rates[m.ID]; ok {
				v, _ := lines[j].amount(rate)
				priced += v
			} else { // an unpriced line takes our own estimate, so bids compare
				gaps++
				filled += t.perLine[m.ID]
			}
		}
		row["priced_minor"], row["normalised_minor"], row["unpriced_lines"] = priced, priced+filled, gaps
		row["difference_bps"] = ratio(priced+filled-t.lines, t.lines)
		compared = append(compared, row)
	}
	slices.SortStableFunc(compared, func(a, b map[string]any) int {
		return int(max(-1, min(1, a["normalised_minor"].(int64)-b["normalised_minor"].(int64))))
	})
	r.Computed = map[string]any{"currency": d.Currency, "stage": d.Stage, "lines_minor": t.lines, "contingency_minor": t.contingency, "tax_minor": t.tax, "baseline_minor": t.net, "approved_variations_minor": t.variations, "revised_minor": revised, "refundable_deposits_minor": t.deposits, "delay_days": t.delay,
		"actual": sums, "net_paid_minor": netPaid, "cost_to_complete_minor": max(0, revised-sums["CERTIFIED"]), "balance_due_minor": sums["CERTIFIED"] - sums["RETAINED"] - netPaid, "tenders": compared, "bill_digest": bill(f), "note": "Evidence only. It approves no spending and moves no money."}
	r.judge("WITHIN_APPROVED_COST", "NEEDS_DECISION")
	return r
}

// MonitoringData names the project a monitor follows.
type MonitoringData struct {
	Currency     string    `json:"currency" schema:"required,format=currency"`
	BudgetMinor  int64     `json:"budget_minor" schema:"required,min=1"`
	StartsOn     core.Date `json:"starts_on" schema:"required,format=date"`
	EndsOn       core.Date `json:"ends_on" schema:"required,format=date"`
	StageRef     *ids.ID   `json:"stage_ref"` // the stage in its own service
	StageVersion int64     `json:"stage_version" schema:"min=0"`
}

// Stage is one part of the approved program.
type Stage struct {
	Name        string    `json:"name" schema:"required,min=2,max=200"`
	StartsOn    core.Date `json:"starts_on" schema:"required,format=date"`
	EndsOn      core.Date `json:"ends_on" schema:"required,format=date"`
	BudgetMinor int64     `json:"budget_minor" schema:"required,min=1"`
}

// Progress is an independent observation of one stage.
type Progress struct {
	StageID     ids.ID    `json:"stage_id" schema:"required"`
	ObservedOn  core.Date `json:"observed_on" schema:"required,format=date"`
	CompleteBPS int64     `json:"complete_bps" schema:"min=0,max=10000"`
	SpentMinor  int64     `json:"spent_minor" schema:"min=0"`
	SpentSource string    `json:"spent_source" schema:"required,min=3,max=200"`
	Quality     string    `json:"quality" schema:"required,enum=ACCEPTABLE|REWORK|NOT_ASSESSED"`
	Note        string    `json:"note" schema:"max=2000"`
}

// Release is an opinion on one drawdown or stage payment.
type Release struct {
	StageID          ids.ID `json:"stage_id" schema:"required"`
	RequestedMinor   int64  `json:"requested_minor" schema:"required,min=1"`
	RecommendedMinor int64  `json:"recommended_minor" schema:"min=0"`
	Reason           string `json:"reason" schema:"required,min=5,max=2000"`
}

func init() {
	stepRules["BOQ_LINE"] = func(c *core.C, k Case, _ Entry, _ Step) error { return baseline(c, k) }
	stepRules["VARIATION"] = func(_ *core.C, _ Case, e Entry, in Step) error {
		if e.State != "OPEN" || in.State != "REMOVED" {
			return core.Denied("CLIENT_DECIDES", "The client decides on a variation.")
		}
		return nil
	}
	inCase := func(c *core.C, k Case, id ids.ID) error {
		if ok, err := c.Exists(`case_entries WHERE id=$1 AND case_id=$2 AND kind='STAGE' AND state<>'REMOVED'`, id, k.ID); err != nil || !ok {
			if err != nil {
				return err
			}
			return core.Missing("stage")
		}
		return nil
	}
	register(discipline{kind: "MONITORING", tag: "Development monitoring", reports: []string{"MONITORING_REPORT", "STAGE_CERTIFICATE", "HANDOVER_REPORT", "GENERAL_REPORT"}, assess: assessMonitoring, routes: func(m *Module) []core.Route {
		return slices.Concat(
			header("MONITORING", "monitoring", func(_ *core.C, _ engagements.Mandate, d *MonitoringData) error {
				if d.EndsOn <= d.StartsOn {
					return core.Bad("INVALID_DATES", "The end must be after the start.")
				}
				return nil
			}),
			kindOf[Stage]{kase: "MONITORING", path: "stages", kind: "STAGE", summary: "a stage of the approved program", proof: true, check: func(_ *core.C, _ Case, v *Stage) error {
				if v.EndsOn < v.StartsOn {
					return core.Bad("INVALID_DATES", "The end must be after the start.")
				}
				return nil
			}}.routes(m),
			kindOf[Progress]{kase: "MONITORING", path: "observations", kind: "PROGRESS", summary: "observed progress", proof: true, check: func(c *core.C, k Case, v *Progress) error {
				if err := inCase(c, k, v.StageID); err != nil {
					return err
				}
				return past(c, v.ObservedOn)
			}}.routes(m),
			kindOf[Release]{kase: "MONITORING", path: "releases", kind: "RELEASE", summary: "a recommendation on a stage payment", check: func(c *core.C, k Case, v *Release) error {
				if err := inCase(c, k, v.StageID); err != nil {
					return err
				}
				if v.RecommendedMinor > v.RequestedMinor {
					return core.Bad("INVALID_AMOUNT", "You cannot recommend more than was requested.")
				}
				f, err := load(c, k)
				if err != nil {
					return err
				}
				earned := observe(f)[v.StageID].earned
				if v.RecommendedMinor > earned {
					return core.Refuse("NOT_EARNED", "The observed work does not support this amount.")
				}
				return nil
			}}.routes(m),
		)
	}})
}

type observed struct {
	planned, complete, earned, spent, due int64
	quality                               string
	on                                    core.Date
}

// observe is the latest observation of every stage, with the value that the
// program expected by today.
func observe(f File) map[ids.ID]observed {
	out := map[ids.ID]observed{}
	stages, meta := records[Stage](f, "STAGE")
	for i, s := range stages {
		o := observed{planned: s.BudgetMinor}
		a, b := core.Day(s.StartsOn), core.Day(s.EndsOn).AddDate(0, 0, 1)
		switch {
		case !f.now.Before(b):
			o.due = s.BudgetMinor
		case f.now.After(*a):
			o.due, _ = core.BPS(s.BudgetMinor, int64(10000*f.now.Sub(*a)/b.Sub(*a)))
		}
		out[meta[i].ID] = o
	}
	seen, _ := records[Progress](f, "PROGRESS")
	for _, p := range seen {
		o, ok := out[p.StageID]
		if !ok || p.ObservedOn < o.on {
			continue
		}
		o.on, o.complete, o.spent, o.quality = p.ObservedOn, p.CompleteBPS, p.SpentMinor, p.Quality
		o.earned, _ = core.BPS(o.planned, p.CompleteBPS)
		if p.Quality != "ACCEPTABLE" {
			o.earned = 0 // work that needs redoing earns nothing yet
		}
		out[p.StageID] = o
	}
	return out
}

func assessMonitoring(f File) (r Result) {
	d := into[MonitoringData](f.Data)
	stages, meta := records[Stage](f, "STAGE")
	if len(stages) == 0 {
		r.missing(nil, "NO_STAGES", "Record the stages of the approved program.")
	}
	var planned, due, earned, spent int64
	seen := observe(f)
	rows := []map[string]any{}
	for i, s := range stages {
		o := seen[meta[i].ID]
		planned, due, earned, spent = planned+o.planned, due+o.due, earned+o.earned, spent+o.spent
		rows = append(rows, map[string]any{"stage_id": meta[i].ID, "name": s.Name, "complete_bps": o.complete, "expected_minor": o.due, "earned_minor": o.earned, "spent_minor": o.spent, "quality": o.quality, "observed_on": o.on})
		if o.on == "" && s.StartsOn <= f.now.Format("2006-01-02") {
			r.missing(&meta[i].ID, "NOT_OBSERVED", "Record the progress of %s.", s.Name)
		}
		if o.quality == "REWORK" || o.quality == "NOT_ASSESSED" {
			r.adverse(&meta[i].ID, "QUALITY", "%s: quality is %s.", s.Name, o.quality)
		}
		if o.complete < 10000 && s.EndsOn < f.now.Format("2006-01-02") {
			r.adverse(&meta[i].ID, "STAGE_LATE", "%s is late and %d.%02d%% complete.", s.Name, o.complete/100, o.complete%100)
		}
	}
	if planned > d.BudgetMinor {
		r.adverse(nil, "OVER_BUDGET", "The stages cost more than the approved budget.")
	}
	defects(f, "DEFECT", &r)
	issues(f, &r)
	out := map[string]any{"currency": d.Currency, "budget_minor": d.BudgetMinor, "expected_minor": due, "earned_minor": earned, "spent_minor": spent, "schedule_variance_minor": earned - due, "cost_variance_minor": earned - spent, "schedule_index_bps": ratio(earned, due), "cost_index_bps": ratio(earned, spent), "stages": rows, "method": "Earned value from independent observations. The forecast divides the budget by the cost index."}
	if spent > 0 && earned > 0 {
		out["forecast_minor"], _ = core.Round(new(big.Rat).SetFrac(new(big.Int).Mul(big.NewInt(planned), big.NewInt(spent)), big.NewInt(earned)))
	}
	r.Computed = out
	r.judge("STAGE_CONFIRMED", "STAGE_NOT_CONFIRMED")
	return r
}
