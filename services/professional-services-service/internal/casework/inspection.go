package casework

import (
	"math/big"
	"slices"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/engagements"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// InspectionData describes the visit.
type InspectionData struct {
	Type        string    `json:"type" schema:"required,enum=PRE_PURCHASE|PRE_RENTAL|MOVE_IN|MOVE_OUT|HANDOVER|MAINTENANCE|SAFETY|INSURANCE|REINSPECTION"`
	InspectedOn core.Date `json:"inspected_on" schema:"format=date"`
	Access      string    `json:"access_limits" schema:"max=2000"`
	Weather     string    `json:"weather" schema:"max=200"`
}

// Check answers one checklist item.
type Check struct {
	Code   string `json:"code" schema:"required,format=code"`
	Room   string `json:"room" schema:"max=100"`
	Result string `json:"result" schema:"required,enum=PASS|FAIL|NOT_INSPECTED|NOT_APPLICABLE"`
	Note   string `json:"note" schema:"max=2000"`
}

// Reading is a meter reading.
type Reading struct {
	Meter  string    `json:"meter" schema:"required,min=2,max=100"`
	Serial string    `json:"serial" schema:"max=100"`
	Value  string    `json:"value" schema:"required,format=decimal"`
	Unit   string    `json:"unit" schema:"required,min=1,max=20"`
	ReadOn core.Date `json:"read_on" schema:"required,format=date"`
}

// Defect is something wrong. Danger warns people at once.
type Defect struct {
	Title       string `json:"title" schema:"required,min=3,max=200"`
	Location    string `json:"location" schema:"required,min=2,max=200"`
	Detail      string `json:"detail" schema:"required,min=3,max=3000"`
	Severity    string `json:"severity" schema:"required,enum=LOW|MEDIUM|HIGH|CRITICAL"`
	Priority    string `json:"priority" schema:"required,enum=ROUTINE|SOON|URGENT"`
	Responsible string `json:"responsible" schema:"required,enum=OWNER|TENANT|LANDLORD|DEVELOPER|CONTRACTOR|MANAGER|UNKNOWN"`
	Danger      bool   `json:"immediate_danger"`
	Advice      string `json:"advice" schema:"required,min=3,max=2000"`
}

// Referral asks someone else to act; it creates no order or payment.
type Referral struct {
	EntryID ids.ID `json:"entry_id" schema:"required"`
	To      string `json:"to" schema:"required,enum=OWNER|PROPERTY_MANAGER|VENDOR_ARTISAN|SPECIALIST|CONTRACTOR"`
	Service string `json:"specialist_service" schema:"format=code"`
	Scope   string `json:"scope" schema:"required,min=3,max=2000"`
	Outside string `json:"external_reference" schema:"max=200"`
}

// AssessmentData names the assessment and its method.
type AssessmentData struct {
	Type       string `json:"type" schema:"required,enum=FLOOD|DRAINAGE|ENVIRONMENTAL|CONTAMINATION|STRUCTURAL|FIRE|ACCESSIBILITY|ENERGY|PEST|GEOTECHNICAL|GENERAL_SAFETY"`
	Method     string `json:"method" schema:"required,min=3,max=500"`
	DataSource string `json:"data_source" schema:"max=500"`
	Licence    string `json:"data_licence" schema:"max=300"`
	SiteVisit  bool   `json:"site_visited"`
	ValidDays  int    `json:"valid_days" schema:"required,min=1,max=1825"`
}

// Measurement is one observation against the method's limits.
type Measurement struct {
	Parameter  string    `json:"parameter" schema:"required,format=code"`
	Value      string    `json:"value" schema:"required,format=decimal"`
	Unit       string    `json:"unit" schema:"required,min=1,max=30"`
	Location   string    `json:"location" schema:"required,min=2,max=200"`
	Instrument string    `json:"instrument" schema:"required,min=2,max=200"`
	Calibrated core.Date `json:"calibrated_until" schema:"format=date"`
	TakenOn    core.Date `json:"taken_on" schema:"required,format=date"`
}

func defect(c *core.C, _ *Module, k Case, e Entry, v Defect) error {
	if !v.Danger {
		return nil
	}
	return escalate(c, k, e, v.Title, v.Advice)
}

func danger(_ *core.C, _ Case, v *Defect) error {
	if v.Danger && v.Severity != "CRITICAL" {
		return core.Bad("INVALID_SEVERITY", "An immediate danger is always critical.")
	}
	return nil
}

// shared declares the records that several disciplines keep.
func shared(m *Module) []core.Route {
	return slices.Concat(
		kindOf[Issue]{kase: "LEGAL|TITLE|MONITORING", path: "issues", kind: "ISSUE", summary: "an issue or risk", severity: bySeverity}.routes(m),
		kindOf[Defect]{kase: "INSPECTION|MONITORING|PROJECT", path: "defects", kind: "DEFECT", summary: "a defect", severity: func(v Defect) string { return v.Severity }, check: danger, added: defect}.routes(m),
		referral().routes(m),
	)
}

func referral() kindOf[Referral] {
	return kindOf[Referral]{kase: "INSPECTION|MONITORING|ASSESSMENT|PROJECT", path: "referrals", kind: "REFERRAL", summary: "a referral to someone who can act", check: func(c *core.C, k Case, v *Referral) error {
		if ok, err := c.Exists(`case_entries WHERE id=$1 AND case_id=$2 AND kind IN ('DEFECT','HAZARD')`, v.EntryID, k.ID); err != nil || !ok {
			if err != nil {
				return err
			}
			return core.Missing("defect")
		}
		if v.To == "SPECIALIST" {
			if ok, err := c.Exists(`current_services WHERE code=$1 AND active`, v.Service); err != nil || !ok {
				return core.Bad("SERVICE_NOT_OFFERED", "Name the specialist service.")
			}
		}
		return nil
	}}
}

// reinspected closes a defect only after a repair, on new evidence, and never
// by the person who reported the repair in a firm that has someone else.
func reinspected(c *core.C, k Case, e Entry, in Step) error {
	switch in.State {
	case "REPAIRED":
		if len(in.EvidenceIDs) == 0 {
			return core.Bad("EVIDENCE_REQUIRED", "Attach what shows the repair.")
		}
	case "DONE":
		if e.State != "REPAIRED" {
			return core.Refuse("REPAIR_REQUIRED", "Record the repair first, then reinspect it.")
		}
		fresh := 0
		for _, id := range in.EvidenceIDs {
			if !slices.Contains(e.EvidenceIDs, id) {
				fresh++
			}
		}
		if fresh == 0 {
			return core.Bad("REINSPECTION_REQUIRED", "Attach new evidence of the reinspection.")
		}
		if e.ResolvedBy != nil && *e.ResolvedBy == c.P.Account && c.P.Kind == "FIRM" {
			return core.Denied("INDEPENDENT_REINSPECTION", "Another inspector of the team must reinspect.")
		}
		m, err := core.One[engagements.Mandate](c, "mandate", `mandates WHERE id=$1`, k.MandateID)
		if err != nil {
			return err
		}
		return engagements.Independence(c, m, c.P.Account)
	}
	return nil
}

func defects(f File, kind string, r *Result) {
	list, meta := records[Defect](f, kind)
	for i, x := range list {
		if s := meta[i].State; s != "DONE" && s != "WAIVED" && (x.Severity == "HIGH" || x.Severity == "CRITICAL") {
			r.adverse(&meta[i].ID, kind+"_OPEN", "%s (%s): %s.", x.Title, x.Severity, x.Location)
		}
	}
}

func init() {
	stepRules["DEFECT"], stepRules["HAZARD"] = reinspected, reinspected
	register(discipline{kind: "INSPECTION", tag: "Inspections", reports: []string{"INSPECTION_REPORT", "HANDOVER_REPORT", "GENERAL_REPORT"}, assess: assessInspection, routes: func(m *Module) []core.Route {
		return slices.Concat(
			header("INSPECTION", "inspection", func(c *core.C, _ engagements.Mandate, d *InspectionData) error { return past(c, d.InspectedOn) }),
			kindOf[Check]{kase: "INSPECTION", path: "checks", kind: "CHECK", summary: "a checklist answer", check: func(c *core.C, k Case, v *Check) error {
				if v.Result != "PASS" && v.Note == "" {
					return core.Bad("NOTE_REQUIRED", "Explain this answer.")
				}
				f, err := load(c, k)
				if err != nil || k.TemplateID == nil {
					return err
				}
				if !slices.ContainsFunc(f.content.Items, func(i ItemSpec) bool { return i.Code == v.Code }) {
					return core.Bad("UNKNOWN_ITEM", "The checklist has no item %s.", v.Code)
				}
				return nil
			}}.routes(m),
			kindOf[Reading]{kase: "INSPECTION", path: "readings", kind: "READING", summary: "a meter reading", check: func(c *core.C, _ Case, v *Reading) error {
				if _, err := core.Rat(v.Value); err != nil {
					return err
				}
				return past(c, v.ReadOn)
			}}.routes(m),
		)
	}})
	register(discipline{kind: "ASSESSMENT", tag: "Specialist assessments", reports: []string{"ASSESSMENT_REPORT", "GENERAL_REPORT"}, assess: assessAssessment, routes: func(m *Module) []core.Route {
		return slices.Concat(
			header[AssessmentData]("ASSESSMENT", "assessment", func(_ *core.C, _ engagements.Mandate, d *AssessmentData) error {
				if d.DataSource != "" && d.Licence == "" {
					return core.Bad("LICENCE_REQUIRED", "Name the licence of the data source.")
				}
				return nil
			}),
			kindOf[Measurement]{kase: "ASSESSMENT", path: "measurements", kind: "MEASUREMENT", summary: "a measurement", proof: true, check: func(c *core.C, k Case, v *Measurement) error {
				if _, err := core.Rat(v.Value); err != nil {
					return err
				}
				if v.Calibrated != "" && v.Calibrated < v.TakenOn {
					return core.Bad("NOT_CALIBRATED", "The calibration of the instrument had lapsed.")
				}
				f, err := load(c, k)
				if err != nil {
					return err
				}
				for _, t := range f.content.Thresholds {
					if t.Parameter == v.Parameter && t.Unit != v.Unit {
						return core.Bad("UNIT_MISMATCH", "The method gives %s in %s.", t.Parameter, t.Unit)
					}
				}
				return past(c, v.TakenOn)
			}}.routes(m),
			kindOf[Defect]{kase: "ASSESSMENT", path: "hazards", kind: "HAZARD", summary: "a hazard", severity: func(v Defect) string { return v.Severity }, check: danger, added: defect}.routes(m),
		)
	}})
}

func assessInspection(f File) (r Result) {
	d := into[InspectionData](f.Data)
	if d.InspectedOn == "" {
		r.missing(nil, "NOT_INSPECTED", "Give the date of the inspection.")
	}
	if f.TemplateID == nil && d.Type != "REINSPECTION" {
		r.missing(nil, "CHECKLIST_REQUIRED", "Use a checklist.")
	}
	if d.Type == "REINSPECTION" && f.PreviousID == nil {
		r.missing(nil, "EARLIER_CASE", "Link the inspection that this one follows.")
	}
	checks, meta := records[Check](f, "CHECK")
	count := map[string]int{}
	seen := map[string]bool{}
	for i, x := range checks {
		seen[x.Code] = true
		count[x.Result]++
		if x.Result == "FAIL" {
			r.adverse(&meta[i].ID, "CHECK_FAILED", "%s: %s", x.Code, x.Note)
		}
		if x.Result == "NOT_INSPECTED" {
			r.adverse(&meta[i].ID, "NOT_INSPECTED", "%s was not inspected: %s", x.Code, x.Note)
		}
	}
	for _, i := range f.content.Items {
		if i.Required && !seen[i.Code] {
			r.missing(nil, "CHECK_MISSING", "Checklist item not answered: %s.", i.Label)
		}
	}
	defects(f, "DEFECT", &r)
	r.Computed = map[string]any{"checks": count, "defects": len(f.of("DEFECT")), "readings": len(f.of("READING")), "note": "Findings on the day of the visit. This is no guarantee of safety."}
	r.judge("ACCEPTABLE", "PROBLEMS_FOUND")
	return r
}

func assessAssessment(f File) (r Result) {
	d := into[AssessmentData](f.Data)
	if !d.SiteVisit {
		r.missing(nil, "SITE_VISIT", "Confirm the site visit.")
	}
	if len(f.content.Thresholds) == 0 {
		r.missing(nil, "METHOD_REQUIRED", "Use a published method with its limits.")
	}
	list, meta := records[Measurement](f, "MEASUREMENT")
	rows := []map[string]any{}
	seen := map[string]bool{}
	for i, x := range list {
		v, err := core.Rat(x.Value)
		if err != nil {
			continue
		}
		result := "NO_LIMIT"
		for _, t := range f.content.Thresholds {
			if t.Parameter != x.Parameter {
				continue
			}
			seen[t.Parameter] = true
			result = "WITHIN"
			if lim, err := core.Rat(t.Min); err == nil && v.Cmp(lim) < 0 {
				result = "BELOW"
			}
			if lim, err := core.Rat(t.Max); err == nil && v.Cmp(lim) > 0 {
				result = "ABOVE"
			}
			if result != "WITHIN" {
				r.adverse(&meta[i].ID, "OUTSIDE_LIMIT", "%s is %s %s at %s, %s the limit in %s.", x.Parameter, x.Value, x.Unit, x.Location, map[string]string{"BELOW": "below", "ABOVE": "above"}[result], t.Source)
			}
		}
		rows = append(rows, map[string]any{"parameter": x.Parameter, "value": v.FloatString(4), "unit": x.Unit, "location": x.Location, "result": result})
	}
	for _, t := range f.content.Thresholds {
		if !seen[t.Parameter] {
			r.missing(nil, "MEASUREMENT_MISSING", "The method needs a measurement of %s.", t.Parameter)
		}
	}
	defects(f, "HAZARD", &r)
	r.Computed = map[string]any{"measurements": rows, "method": d.Method, "template_id": f.TemplateID, "valid_days": d.ValidDays}
	r.judge("WITHIN_LIMITS", "ACTION_NEEDED")
	return r
}

// ratio is part/whole in basis points, zero when whole is zero.
func ratio(part, whole int64) int64 {
	if whole == 0 {
		return 0
	}
	v, _ := core.Round(new(big.Rat).SetFrac(new(big.Int).Mul(big.NewInt(part), big.NewInt(10000)), big.NewInt(whole)))
	return v
}
