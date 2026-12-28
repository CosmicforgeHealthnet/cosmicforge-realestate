package casework

import (
	"errors"
	"math/big"
	"slices"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/engagements"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

// ProjectData heads a construction workbench. The property's own service
// keeps the contract, the budget and the approvals; these are its figures at
// source_version.
type ProjectData struct {
	Currency      string     `json:"currency" schema:"required,format=currency"`
	BudgetMinor   int64      `json:"budget_minor" schema:"required,min=1"`
	StartsOn      core.Date  `json:"starts_on" schema:"required,format=date"`
	EndsOn        core.Date  `json:"ends_on" schema:"required,format=date"`
	SourceVersion int64      `json:"source_version" schema:"min=0"`
	Resources     []Resource `json:"resources" schema:"items=100"`
}

// Resource is how much of a crew or machine the project has at once.
type Resource struct {
	Name  string `json:"name" schema:"required,min=2,max=100"`
	Units int    `json:"units" schema:"required,min=1,max=10000"`
}

// Activity is one node of the program.
type Activity struct {
	Code         string `json:"code" schema:"required,min=1,max=40"`
	Name         string `json:"name" schema:"required,min=2,max=200"`
	Level        string `json:"level" schema:"required,enum=PHASE|TASK|MILESTONE"`
	DurationDays int    `json:"duration_days" schema:"min=0,max=5000"`
	After        []Wait `json:"after" schema:"items=100"`
	BudgetMinor  int64  `json:"budget_minor" schema:"min=0"`
	Resource     string `json:"resource" schema:"max=100"`
	Units        int    `json:"units" schema:"min=0,max=10000"`
}

// Wait makes an activity wait for another one.
type Wait struct {
	Code    string `json:"code" schema:"required,min=1,max=40"`
	LagDays int    `json:"lag_days" schema:"min=0,max=1000"`
}

// Advance is measured progress of one activity.
type Advance struct {
	Code        string    `json:"code" schema:"required,min=1,max=40"`
	OnDate      core.Date `json:"on_date" schema:"required,format=date"`
	CompleteBPS int64     `json:"complete_bps" schema:"min=0,max=10000"`
	StartedOn   core.Date `json:"started_on" schema:"required,format=date"`
	SpentMinor  int64     `json:"spent_minor" schema:"min=0"`
	SpentSource string    `json:"spent_source" schema:"required,min=3,max=200"`
}

// Diary is one day on the site.
type Diary struct {
	OnDate        core.Date `json:"on_date" schema:"required,format=date"`
	Weather       string    `json:"weather" schema:"max=200"`
	WeatherSource string    `json:"weather_source" schema:"max=200"`
	Crew          []Crew    `json:"crew" schema:"items=100"`
	Work          string    `json:"work" schema:"required,min=3,max=5000"`
	Delays        string    `json:"delays" schema:"max=2000"`
	Latitude      string    `json:"latitude" schema:"format=decimal"`
	Longitude     string    `json:"longitude" schema:"format=decimal"`
	AccuracyM     int       `json:"accuracy_m" schema:"min=0,max=100000"`
}

// Crew summarises people on site; Vendor & Artisan owns the assignments.
type Crew struct {
	Trade     string `json:"trade" schema:"required,min=2,max=100"`
	People    int    `json:"people" schema:"required,min=1,max=10000"`
	Reference string `json:"vendor_reference" schema:"max=200"`
}

// Supply follows one need from plan to use. Vendor & Artisan owns the stock,
// the order and the delivery; reference names its record.
type Supply struct {
	Item           string    `json:"item" schema:"required,min=2,max=200"`
	Unit           string    `json:"unit" schema:"required,min=1,max=30"`
	Code           string    `json:"activity_code" schema:"required,min=1,max=40"`
	Planned        string    `json:"planned" schema:"required,format=decimal"`
	Ordered        string    `json:"ordered" schema:"format=decimal"`
	Received       string    `json:"received" schema:"format=decimal"`
	Used           string    `json:"used" schema:"format=decimal"`
	RequiredBy     core.Date `json:"required_by" schema:"required,format=date"`
	LeadDays       int       `json:"lead_days" schema:"min=0,max=1000"`
	CommittedMinor int64     `json:"committed_minor" schema:"min=0"`
	Reference      string    `json:"vendor_reference" schema:"max=200"`
	// An approved purchasing contract and its line. Vendor & Artisan then
	// says whether the need is met; the figures above only plan it.
	ContractID *ids.ID `json:"vendor_contract_id"`
	LineID     *ids.ID `json:"vendor_line_id"`
}

// ordered accepts only a line of the practice's own approved contract for
// the same property of the same client.
func ordered(c *core.C, k Case, v *Supply) error {
	if v.ContractID == nil && v.LineID == nil {
		return nil
	}
	if v.ContractID == nil || v.LineID == nil {
		return core.Bad("INVALID_VENDOR_LINE", "Name both the purchasing contract and its line.")
	}
	ok, err := c.Exists(`professional_supply_contracts s JOIN professional_supply_boq b ON b.contract_id=s.id AND b.revision=s.boq_version JOIN mandates m ON m.id=$1
 WHERE s.id=$2 AND s.state='APPROVED' AND s.property_id=m.property_ref AND s.source_domain=m.party_domain AND b.schedule->'lines' @> jsonb_build_array(jsonb_build_object('id',$3::text))
 AND EXISTS(SELECT FROM workspace_memberships w WHERE w.workspace_id=m.workspace_id AND w.state='ACTIVE' AND w.account_id IN (s.contractor,s.inspector))`, k.MandateID, *v.ContractID, v.LineID.String())
	if err == nil && !ok {
		err = core.Bad("INVALID_VENDOR_LINE", "That line is not in your approved purchasing contract for this property.")
	}
	return err
}

// vendorStates reads the last signed progress of each linked line. Silence,
// an expired contract or a newer bill of quantities is never a delivery.
func vendorStates(c *core.C, k Case) (out map[string]string, err error) {
	_, err = c.Scan([]any{&out}, `SELECT coalesce(jsonb_object_agg(e.id,CASE WHEN s.state<>'APPROVED' OR o.state IS NULL OR o.state IN ('PENDING','AUTHORITY_CHANGED','UNAVAILABLE','EXPIRED') THEN 'UNKNOWN'
 ELSE coalesce((SELECT x->>'state' FROM jsonb_array_elements(o.progress->'lines') x WHERE x->>'line_id'=e.data->>'vendor_line_id'),'UNKNOWN') END),'{}'::jsonb)
 FROM case_entries e LEFT JOIN professional_supply_contracts s ON s.id=(e.data->>'vendor_contract_id')::uuid LEFT JOIN professional_supply_observations o ON o.contract_id=s.id AND o.revision=s.boq_version
 WHERE e.case_id=$1 AND e.kind='SUPPLY' AND e.state<>'REMOVED' AND e.data->>'vendor_contract_id' IS NOT NULL`, k.ID)
	return out, err
}

// Risk is something that could go wrong.
type Risk struct {
	Title       string `json:"title" schema:"required,min=3,max=200"`
	Likelihood  int    `json:"likelihood" schema:"required,min=1,max=5"`
	Impact      int    `json:"impact" schema:"required,min=1,max=5"`
	CostMinor   int64  `json:"cost_minor" schema:"min=0"`
	DelayDays   int    `json:"delay_days" schema:"min=0,max=5000"`
	Response    string `json:"response" schema:"required,min=3,max=2000"`
	Responsible string `json:"responsible" schema:"required,min=2,max=200"`
}

func (r Risk) level() string {
	switch n := r.Likelihood * r.Impact; {
	case n >= 20:
		return "CRITICAL"
	case n >= 12:
		return "HIGH"
	case n >= 6:
		return "MEDIUM"
	}
	return "LOW"
}

// Incident is a safety event. Danger warns people at once.
type Incident struct {
	Kind       string    `json:"kind" schema:"required,enum=NEAR_MISS|INJURY|DAMAGE|ENVIRONMENTAL"`
	Title      string    `json:"title" schema:"required,min=3,max=200"`
	HappenedOn core.Date `json:"happened_on" schema:"required,format=date"`
	Severity   string    `json:"severity" schema:"required,enum=LOW|MEDIUM|HIGH|CRITICAL"`
	Detail     string    `json:"detail" schema:"required,min=3,max=3000"`
	Action     string    `json:"required_action" schema:"required,min=3,max=2000"`
	Danger     bool      `json:"immediate_danger"`
}

// Question is a request for information or a submittal.
type Question struct {
	Kind      string  `json:"kind" schema:"required,enum=RFI|SUBMITTAL"`
	Text      string  `json:"text" schema:"required,min=3,max=3000"`
	To        string  `json:"to" schema:"required,min=2,max=200"`
	DrawingID *ids.ID `json:"drawing_id"`
}

// ChangeOrder proposes exact changes to an approved program. It takes effect
// only when the client approves this version.
type ChangeOrder struct {
	Title       string     `json:"title" schema:"required,min=3,max=200"`
	Reason      string     `json:"reason" schema:"required,min=5,max=2000"`
	AmountMinor int64      `json:"amount_minor" schema:"min=-9000000000000,max=9000000000000"`
	Set         []Activity `json:"set" schema:"items=200"` // adds or replaces by code
	Drop        []string   `json:"drop" schema:"max=40,items=200"`
	Affects     []string   `json:"affects" schema:"items=4,enum=DESIGN|BOQ|PERMIT|INSPECTION"`
	DrawingID   *ids.ID    `json:"drawing_id"`
}

// Gate is a check that a change order made necessary again.
type Gate struct {
	Kind          string `json:"kind"`
	ChangeOrderID ids.ID `json:"change_order_id"`
	Title         string `json:"title"`
}

// Acceptance rests on another practice's signed certificate.
type Acceptance struct {
	Code     string `json:"activity_code" schema:"required,min=1,max=40"`
	ReportID ids.ID `json:"report_id" schema:"required"`
	Note     string `json:"note" schema:"max=1000"`
}

// Warranty is a promise that outlives the work; due_on reminds before it ends.
type Warranty struct {
	Item      string    `json:"item" schema:"required,min=2,max=200"`
	Provider  string    `json:"provider" schema:"required,min=2,max=200"`
	StartsOn  core.Date `json:"starts_on" schema:"required,format=date"`
	EndsOn    core.Date `json:"ends_on" schema:"required,format=date"`
	Reference string    `json:"reference" schema:"max=200"`
	Terms     string    `json:"terms" schema:"max=2000"`
}

// node is an activity in the calculated program. Days count from the start;
// an activity occupies [start, finish).
type node struct {
	Activity
	ID                       ids.ID
	start, finish            int
	lateStart, lateFinish    int
	likelyStart, likelyEnd   int
	complete, spent, earned  int64
	started, on              core.Date
	accepted, critical, seen bool
}

// network calculates the critical path. It refuses unknown codes and loops.
func network(list []Activity) (map[string]*node, []*node, error) {
	all := map[string]*node{}
	for _, a := range list {
		if all[a.Code] != nil {
			return nil, nil, core.Bad("DUPLICATE_ACTIVITY", "The code %s is used twice.", a.Code)
		}
		if a.Level == "MILESTONE" && a.DurationDays != 0 || a.Level == "TASK" && a.DurationDays == 0 {
			return nil, nil, core.Bad("INVALID_DURATION", "%s: a task lasts at least a day; a milestone lasts none.", a.Code)
		}
		all[a.Code] = &node{Activity: a}
	}
	next, waits := map[string][]string{}, map[string]int{}
	var ready []string
	for _, a := range list {
		for _, l := range a.After {
			if all[l.Code] == nil {
				return nil, nil, core.Bad("UNKNOWN_ACTIVITY", "%s waits for %s, which is not in the program.", a.Code, l.Code)
			}
			next[l.Code] = append(next[l.Code], a.Code)
			waits[a.Code]++
		}
		if waits[a.Code] == 0 {
			ready = append(ready, a.Code)
		}
	}
	var order []*node
	for len(ready) > 0 {
		n := all[ready[0]]
		ready = ready[1:]
		order = append(order, n)
		for _, l := range n.After {
			n.start = max(n.start, all[l.Code].finish+l.LagDays)
		}
		n.finish = n.start + n.DurationDays
		for _, code := range next[n.Code] {
			if waits[code]--; waits[code] == 0 {
				ready = append(ready, code)
			}
		}
	}
	if len(order) != len(list) {
		return nil, nil, core.Bad("DEPENDENCY_CYCLE", "The program has activities that wait for each other.")
	}
	end := 0
	for _, n := range order {
		end = max(end, n.finish)
	}
	for _, n := range order {
		n.lateFinish = end
	}
	for i := len(order) - 1; i >= 0; i-- {
		n := order[i]
		n.lateStart = n.lateFinish - n.DurationDays
		n.critical = n.lateStart == n.start
		for _, l := range n.After {
			p := all[l.Code]
			p.lateFinish = min(p.lateFinish, n.lateStart-l.LagDays)
		}
	}
	return all, order, nil
}

func activities(f File) ([]Activity, []Entry) { return records[Activity](f, "ACTIVITY") }

func planDigest(list []Activity) string {
	list = slices.Clone(list)
	slices.SortFunc(list, func(a, b Activity) int { return strings.Compare(a.Code, b.Code) })
	return security.SHA256Hex(encode(list))
}

// amended is the program after a change order.
func amended(list []Activity, x ChangeOrder) ([]Activity, error) {
	out := slices.Clone(list)
	for _, code := range x.Drop {
		i := slices.IndexFunc(out, func(a Activity) bool { return a.Code == code })
		if i < 0 {
			return nil, core.Bad("UNKNOWN_ACTIVITY", "%s is not in the program.", code)
		}
		out = slices.Delete(out, i, i+1)
	}
	for _, a := range x.Set {
		if i := slices.IndexFunc(out, func(b Activity) bool { return a.Code == b.Code }); i >= 0 {
			out[i] = a
		} else {
			out = append(out, a)
		}
	}
	_, _, err := network(out)
	return out, err
}

func budget(list []Activity) (n int64) {
	for _, a := range list {
		n += a.BudgetMinor
	}
	return n
}

// program is the calculated state of a project.
type program struct {
	nodes                         map[string]*node
	order                         []*node
	start                         time.Time
	end, forecast, today          int
	planned, due, earned, spent   int64
	committed, changes, riskMinor int64
	over                          []string // resources with more work than units
}

func (p program) day(n int) string { return p.start.AddDate(0, 0, n).Format(time.DateOnly) }

func compute(f File) (program, error) {
	d := into[ProjectData](f.Data)
	list, meta := activities(f)
	p := program{start: *core.Day(d.StartsOn)}
	var err error
	if p.nodes, p.order, err = network(list); err != nil {
		return p, err
	}
	for i, a := range list {
		p.nodes[a.Code].ID = meta[i].ID
	}
	p.today = int(f.now.UTC().Truncate(24*time.Hour).Sub(p.start).Hours() / 24)
	seen, _ := records[Advance](f, "ADVANCE")
	for _, x := range seen {
		if n := p.nodes[x.Code]; n != nil && x.OnDate >= n.on {
			n.on, n.started, n.complete, n.spent, n.seen = x.OnDate, x.StartedOn, x.CompleteBPS, x.SpentMinor, true
			n.earned, _ = core.BPS(n.BudgetMinor, n.complete)
		}
	}
	accepted, _ := records[Acceptance](f, "ACCEPTANCE")
	for _, x := range accepted {
		if n := p.nodes[x.Code]; n != nil {
			n.accepted = true
		}
	}
	for _, n := range p.order {
		// What is done keeps its dates; the rest follows from today.
		for _, l := range n.After {
			n.likelyStart = max(n.likelyStart, p.nodes[l.Code].likelyEnd+l.LagDays)
		}
		if n.seen {
			n.likelyStart = int(core.Day(n.started).Sub(p.start).Hours() / 24)
		} else {
			n.likelyStart = max(n.likelyStart, p.today)
		}
		left := int((int64(n.DurationDays)*(10000-n.complete) + 9999) / 10000)
		switch {
		case n.complete == 10000:
			n.likelyEnd = int(core.Day(n.on).Sub(p.start).Hours() / 24)
			if n.DurationDays > 0 {
				n.likelyEnd++
			}
		case n.seen:
			n.likelyEnd = max(p.today, n.likelyStart) + left
		default:
			n.likelyEnd = n.likelyStart + n.DurationDays
		}
		p.end, p.forecast = max(p.end, n.finish), max(p.forecast, n.likelyEnd)
		p.planned, p.earned, p.spent = p.planned+n.BudgetMinor, p.earned+n.earned, p.spent+n.spent
		switch {
		case p.today >= n.finish:
			p.due += n.BudgetMinor
		case p.today > n.start:
			part, _ := core.Round(new(big.Rat).Mul(core.Whole(n.BudgetMinor), big.NewRat(int64(p.today-n.start), int64(n.DurationDays))))
			p.due += part
		}
	}
	supplies, _ := records[Supply](f, "SUPPLY")
	for _, s := range supplies {
		p.committed += s.CommittedMinor
	}
	orders, on := records[ChangeOrder](f, "CHANGE_ORDER")
	for i, x := range orders {
		if on[i].State == "APPROVED" {
			p.changes += x.AmountMinor
		}
	}
	for _, r := range d.Resources {
		// Demand only rises when an activity starts, so those days suffice.
		for _, a := range p.order {
			n := 0
			for _, b := range p.order {
				if b.Resource == r.Name && b.start <= a.start && a.start < b.finish {
					n += b.Units
				}
			}
			if n > r.Units {
				p.over = append(p.over, r.Name+" on "+p.day(a.start))
				break
			}
		}
	}
	return p, nil
}

func assessProject(f File) (r Result) {
	d := into[ProjectData](f.Data)
	p, err := compute(f)
	if err != nil {
		r.missing(nil, "INVALID_PROGRAM", "The program is not consistent.")
		r.judge("READY_FOR_HANDOVER", "IN_PROGRESS")
		return r
	}
	if len(p.order) == 0 {
		r.missing(nil, "NO_PROGRAM", "Record the activities of the program.")
	}
	rows := make([]map[string]any, 0, len(p.order))
	for _, n := range p.order {
		rows = append(rows, map[string]any{"activity_id": n.ID, "code": n.Code, "name": n.Name, "level": n.Level, "early_start": p.day(n.start), "early_finish": p.day(n.finish), "late_start": p.day(n.lateStart), "late_finish": p.day(n.lateFinish), "float_days": n.lateStart - n.start, "critical": n.critical,
			"complete_bps": n.complete, "observed_on": n.on, "forecast_start": p.day(n.likelyStart), "forecast_finish": p.day(n.likelyEnd), "budget_minor": n.BudgetMinor, "earned_minor": n.earned, "spent_minor": n.spent, "accepted": n.accepted})
		if n.complete < 10000 {
			r.adverse(&n.ID, "NOT_COMPLETE", "%s %s is %d.%02d%% complete.", n.Code, n.Name, n.complete/100, n.complete%100)
		}
		if n.Level == "MILESTONE" && !n.accepted {
			r.adverse(&n.ID, "NOT_ACCEPTED", "%s %s has no independent acceptance.", n.Code, n.Name)
		}
	}
	for _, s := range p.over {
		r.adverse(nil, "RESOURCE_CONFLICT", "The program needs more than is available: %s.", s)
	}
	today := f.now.Format(time.DateOnly)
	supplies, sm := records[Supply](f, "SUPPLY")
	for i, s := range supplies {
		n := func(v string) *big.Rat {
			if x, err := core.Rat(v); err == nil {
				return x
			}
			return new(big.Rat)
		}
		if n(s.Received).Cmp(n(s.Ordered)) > 0 || n(s.Used).Cmp(n(s.Received)) > 0 {
			r.adverse(&sm[i].ID, "SUPPLY_MISMATCH", "%s: orders, deliveries and use do not agree.", s.Item)
		}
		if n(s.Ordered).Cmp(n(s.Planned)) < 0 && core.Day(s.RequiredBy).AddDate(0, 0, -s.LeadDays).Format(time.DateOnly) <= today {
			r.adverse(&sm[i].ID, "ORDER_DUE", "%s must be ordered now to arrive by %s.", s.Item, s.RequiredBy)
		}
		if s.ContractID == nil {
			continue
		}
		switch f.vendor[sm[i].ID.String()] {
		case "DOCUMENTED":
		case "DISCREPANCY", "MISMATCH":
			r.adverse(&sm[i].ID, "VENDOR_DISCREPANCY", "%s: the vendor's record does not agree with the contract.", s.Item)
		case "", "UNKNOWN":
			r.missing(&sm[i].ID, "VENDOR_UNKNOWN", "%s: the vendor's progress is not known now.", s.Item)
		default:
			r.adverse(&sm[i].ID, "VENDOR_OPEN", "%s is not fully delivered, used and invoiced at the vendor.", s.Item)
		}
	}
	risks, rm := records[Risk](f, "RISK")
	for i, x := range risks {
		if rm[i].State != "OPEN" {
			continue
		}
		p.riskMinor += x.CostMinor * int64(x.Likelihood) / 5
		if l := x.level(); l == "HIGH" || l == "CRITICAL" {
			r.adverse(&rm[i].ID, "RISK_OPEN", "Open %s risk: %s.", l, x.Title)
		}
	}
	for _, e := range f.entries {
		if e.State != "OPEN" {
			continue
		}
		switch e.Kind {
		case "GATE":
			r.adverse(&e.ID, "CHECK_AGAIN", "%s", into[Gate](e.Data).Title)
		case "CHANGE_ORDER":
			r.adverse(&e.ID, "CHANGE_PENDING", "The client has not decided on “%s”.", into[ChangeOrder](e.Data).Title)
		case "INCIDENT":
			r.adverse(&e.ID, "INCIDENT_OPEN", "Required action after “%s” is open.", into[Incident](e.Data).Title)
		case "QUESTION":
			r.adverse(&e.ID, "QUESTION_OPEN", "A question to %s is not answered.", into[Question](e.Data).To)
		}
	}
	defects(f, "DEFECT", &r)
	if f.stale["AS_BUILT"] {
		r.adverse(nil, "NO_AS_BUILT", "No approved as-built drawing is on the project.")
	}
	total := d.BudgetMinor + p.changes
	list, _ := activities(f)
	out := map[string]any{"currency": d.Currency, "plan_digest": planDigest(list), "starts_on": p.day(0), "planned_finish": p.day(p.end), "contract_finish": d.EndsOn, "forecast_finish": p.day(p.forecast), "delay_days": max(0, p.forecast-p.end), "activities": rows,
		"budget_minor": d.BudgetMinor, "approved_changes_minor": p.changes, "revised_budget_minor": total, "estimated_minor": p.planned, "committed_minor": p.committed, "expected_minor": p.due, "earned_minor": p.earned, "spent_minor": p.spent, "schedule_variance_minor": p.earned - p.due, "cost_variance_minor": p.earned - p.spent,
		"schedule_index_bps": ratio(p.earned, p.due), "cost_index_bps": ratio(p.earned, p.spent), "risk_allowance_minor": p.riskMinor, "vendor_states": f.vendor,
		"method": "Critical path in calendar days from the recorded dependencies. Unfinished work continues from today at its planned pace. The cost forecast divides the estimate by the cost index; no outside price is used."}
	if p.spent > 0 && p.earned > 0 {
		forecast, _ := core.Round(new(big.Rat).SetFrac(new(big.Int).Mul(big.NewInt(p.planned), big.NewInt(p.spent)), big.NewInt(p.earned)))
		out["forecast_minor"] = forecast
		if forecast > total {
			r.adverse(nil, "FORECAST_OVER_BUDGET", "At the current pace the work costs more than the approved budget.")
		}
	}
	r.Computed = out
	r.judge("READY_FOR_HANDOVER", "IN_PROGRESS")
	return r
}

// planned is what an approval of a program pins.
type planned struct {
	Version    int64      `json:"version"`
	Digest     string     `json:"plan_digest"`
	Finish     string     `json:"planned_finish"`
	Budget     int64      `json:"estimated_minor"`
	Activities []Activity `json:"activities"`
}

func snapshot(f File, list []Activity, version int64) (planned, error) {
	_, order, err := network(list)
	end := 0
	for _, n := range order {
		end = max(end, n.finish)
	}
	return planned{version, planDigest(list), core.Day(into[ProjectData](f.Data).StartsOn).AddDate(0, 0, end).Format(time.DateOnly), budget(list), list}, err
}

func approvedPlan(c *core.C, k Case) (bool, error) {
	return c.Exists(`approvals WHERE subject_type='PROJECT_BASELINE' AND subject_id=$1 AND state='APPROVED'`, k.ID)
}

func frozenPlan(c *core.C, k Case) error {
	ok, err := approvedPlan(c, k)
	if err == nil && ok {
		err = core.Refuse("BASELINE_APPROVED", "The client approved this program. Record a change order.")
	}
	return err
}

func hasActivity(c *core.C, k Case, code string) error {
	ok, err := c.Exists(`case_entries WHERE case_id=$1 AND kind='ACTIVITY' AND state<>'REMOVED' AND data->>'code'=$2`, k.ID, code)
	if err == nil && !ok {
		err = core.Bad("UNKNOWN_ACTIVITY", "%s is not in the program.", code)
	}
	return err
}

// planBaseline checks that the client answered about the current program.
func planBaseline(c *core.C, a Approval) error {
	k, err := core.One[Case](c, "case", `cases WHERE id=$1 FOR UPDATE`, a.SubjectID)
	if err != nil || a.State != "APPROVED" {
		return err
	}
	f, err := load(c, k)
	if err != nil {
		return err
	}
	if list, _ := activities(f); planDigest(list) != into[planned](a.Detail).Digest {
		return core.Refuse("TERMS_CHANGED", "The program changed after it was sent to you. Ask for the new version.")
	}
	_, err = c.Exec(`UPDATE approvals SET state='STALE',version=version+1,updated_at=now() WHERE subject_type='PROJECT_BASELINE' AND subject_id=$1 AND state='APPROVED' AND id<>$2`, k.ID, a.ID)
	return err
}

// changeDecided applies an approved change order in one step: the program
// becomes exactly what the client saw, and dependent checks open again.
func changeDecided(c *core.C, a Approval) error {
	e, err := core.One[Entry](c, "record", `case_entries WHERE id=$1 FOR UPDATE`, a.SubjectID)
	if err != nil {
		return err
	}
	k, err := core.One[Case](c, "case", `cases WHERE id=$1 FOR UPDATE`, e.CaseID)
	if err != nil {
		return err
	}
	if into[planned](a.Detail).Version != e.Version || e.State != "OPEN" {
		return core.Refuse("TERMS_CHANGED", "The change order changed. Read the new version.")
	}
	set := core.Set{"resolution": "Client: " + a.State, "resolved_at": c.Now()}
	if a.State != "APPROVED" {
		_, err = core.Transition[Entry](c, "case_entries", e.Base, "REMOVED", set)
		return err
	}
	f, err := load(c, k)
	if err != nil {
		return err
	}
	x := into[ChangeOrder](e.Data)
	list, meta := activities(f)
	after, err := amended(list, x)
	if err != nil {
		return err
	}
	if planDigest(after) != into[planned](a.Detail).Digest {
		return core.Refuse("TERMS_CHANGED", "The program changed after this change order was sent. Ask for a new version.")
	}
	at := map[string]Entry{}
	for i, v := range list {
		at[v.Code] = meta[i]
	}
	for _, code := range x.Drop {
		if _, err = core.Transition[Entry](c, "case_entries", at[code].Base, "REMOVED", core.Set{"resolution": "Change order " + x.Title, "resolved_at": c.Now()}); err != nil {
			return err
		}
	}
	for _, v := range x.Set {
		if old, ok := at[v.Code]; ok && !slices.Contains(x.Drop, v.Code) {
			_, err = core.Update[Entry](c, "case_entries", old.ID, old.Version, core.Set{"data": encode(v)})
		} else {
			err = derive(c, k, "ACTIVITY", e.AuthorID, v)
		}
		if err != nil {
			return err
		}
	}
	for _, g := range x.Affects {
		if err = derive(c, k, "GATE", e.AuthorID, Gate{Kind: g, ChangeOrderID: e.ID, Title: "Check the " + strings.ToLower(g) + " again after “" + x.Title + "”."}); err != nil {
			return err
		}
	}
	if slices.Contains(x.Affects, "INSPECTION") {
		// An acceptance of changed work says nothing about the new work.
		for _, v := range x.Set {
			if _, err = c.Exec(`UPDATE case_entries SET state='SUPERSEDED',version=version+1,updated_at=now() WHERE case_id=$1 AND kind='ACCEPTANCE' AND state='OPEN' AND data->>'activity_code'=$2`, k.ID, v.Code); err != nil {
				return err
			}
		}
	}
	_, err = core.Transition[Entry](c, "case_entries", e.Base, "APPROVED", set)
	return err
}

// derive stores a record that the service itself derives.
func derive(c *core.C, k Case, kind string, author ids.ID, v any) error {
	b := core.Base{ID: ids.New(), WorkspaceID: k.WorkspaceID, State: "OPEN"}
	_, err := core.Insert(c, "case_entries", Entry{Base: b, CaseID: k.ID, MandateID: k.MandateID, Kind: kind, Data: encode(v), AuthorID: author, EvidenceIDs: []ids.ID{}})
	return err
}

// independent accepts only a favourable, current certificate that another
// practice signed for the same client and property or project.
func independent(c *core.C, k Case, id ids.ID) error {
	ok, err := c.Exists(`reports r JOIN mandates a ON a.id=r.mandate_id JOIN mandates b ON b.id=$2
 WHERE r.id=$1 AND r.state='SIGNED' AND r.delivered_at IS NOT NULL AND NOT r.blocking AND (r.valid_until IS NULL OR r.valid_until>=($3::timestamptz)::date) AND a.independent AND a.workspace_id<>b.workspace_id AND a.party_domain=b.party_domain AND (a.party_org=b.party_org OR a.party_org IS NULL AND b.party_org IS NULL AND a.party_id=b.party_id) AND (a.project_ref=b.project_ref OR a.property_ref=b.property_ref)
 AND NOT EXISTS(SELECT 1 FROM report_signatures s JOIN workspace_memberships w ON w.account_id=s.account_id AND w.state='ACTIVE' WHERE s.report_id=r.id AND w.workspace_id=b.workspace_id)`, id, k.MandateID, c.Now())
	if err == nil && !ok {
		err = core.Refuse("INDEPENDENT_CERTIFICATE_REQUIRED", "Name a delivered, favourable certificate that an independent professional signed for this project.")
	}
	return err
}

func init() {
	stepRules["ACTIVITY"] = func(c *core.C, k Case, e Entry, in Step) error {
		if in.State != "REMOVED" {
			return core.Bad("INVALID_STATE", "Record progress instead.")
		}
		if err := frozenPlan(c, k); err != nil {
			return err
		}
		used, err := c.Exists(`case_entries WHERE case_id=$1 AND kind='ACTIVITY' AND state<>'REMOVED' AND data->'after' @> jsonb_build_array(jsonb_build_object('code',$2::text))`, k.ID, into[Activity](e.Data).Code)
		if err == nil && used {
			err = core.Refuse("ACTIVITY_IN_USE", "Another activity waits for this one.")
		}
		return err
	}
	stepRules["CHANGE_ORDER"] = stepRules["VARIATION"]
	stepRules["GATE"] = func(_ *core.C, _ Case, _ Entry, in Step) error {
		if in.State == "DONE" && len(in.EvidenceIDs) == 0 {
			return core.Bad("EVIDENCE_REQUIRED", "Attach what shows that the check was made again.")
		}
		return nil
	}
	stepRules["INCIDENT"] = stepRules["GATE"]
	stepRules["ADVANCE"] = func(_ *core.C, _ Case, _ Entry, in Step) error {
		if in.State != "REMOVED" {
			return core.Bad("INVALID_STATE", "A measurement can only be withdrawn.")
		}
		return nil
	}
	stepRules["ACCEPTANCE"] = stepRules["ADVANCE"]
	neverWaived = append(neverWaived, "ACTIVITY", "ADVANCE", "ACCEPTANCE", "CHANGE_ORDER", "INCIDENT", "GATE")
	register(discipline{kind: "PROJECT", tag: "Construction projects", reports: []string{"MONITORING_REPORT", "HANDOVER_REPORT", "GENERAL_REPORT"}, assess: assessProject, routes: projectRoutes})
}

func projectRoutes(m *Module) []core.Route {
	m.on("PROJECT_BASELINE", planBaseline)
	m.on("CHANGE_ORDER", changeDecided)
	m.on("PROJECT_HANDOVER", func(c *core.C, a Approval) error {
		k, err := core.One[Case](c, "case", `cases WHERE id=$1 FOR UPDATE`, a.SubjectID)
		if err != nil || a.State != "APPROVED" {
			return err
		}
		if _, r, err := m.assess(c, k); err != nil || !r.Favourable {
			return errors.Join(err, core.Refuse("NOT_READY", "The project changed and is not ready to hand over."))
		}
		return nil
	})
	k := "PROJECT"
	return slices.Concat(
		header(k, "project", func(_ *core.C, _ engagements.Mandate, d *ProjectData) error {
			if d.EndsOn <= d.StartsOn {
				return core.Bad("INVALID_DATES", "The end must be after the start.")
			}
			return nil
		}),
		kindOf[Activity]{kase: k, path: "activities", kind: "ACTIVITY", summary: "an activity of the program", check: func(c *core.C, k Case, v *Activity) error {
			if err := frozenPlan(c, k); err != nil {
				return err
			}
			f, err := load(c, k)
			if err != nil {
				return err
			}
			list, meta := activities(f)
			if i := slices.IndexFunc(meta, func(e Entry) bool { return e.ID == c.ID("entry_id") }); i >= 0 {
				list[i] = *v
			} else if list = append(list, *v); len(list) > 1000 {
				return core.Bad("TOO_MANY_ACTIVITIES", "A program has at most 1000 activities.")
			}
			_, _, err = network(list)
			return err
		}}.routes(m),
		kindOf[Advance]{kase: k, path: "progress", kind: "ADVANCE", summary: "measured progress of an activity", proof: true, check: func(c *core.C, k Case, v *Advance) error {
			if v.StartedOn > v.OnDate {
				return core.Bad("INVALID_DATES", "Work cannot start after it was measured.")
			}
			return errors.Join(past(c, v.OnDate), hasActivity(c, k, v.Code))
		}}.routes(m),
		kindOf[Diary]{kase: k, path: "diary", kind: "DIARY", summary: "a site diary day", check: func(c *core.C, _ Case, v *Diary) error {
			if v.Weather != "" && v.WeatherSource == "" {
				return core.Bad("SOURCE_REQUIRED", "Say where the weather comes from.")
			}
			return errors.Join(past(c, v.OnDate), position(v.Latitude, v.Longitude))
		}}.routes(m),
		kindOf[Supply]{kase: k, path: "supplies", kind: "SUPPLY", summary: "a material, crew or equipment need and its fulfilment", check: func(c *core.C, k Case, v *Supply) error {
			for _, s := range []string{v.Planned, v.Ordered, v.Received, v.Used} {
				if x, err := core.Rat(s); s != "" && (err != nil || x.Sign() < 0) {
					return core.Bad("INVALID_QUANTITY", "Quantities cannot be below zero.")
				}
			}
			if v.Reference == "" && (v.Received != "" || v.CommittedMinor > 0) {
				return core.Bad("REFERENCE_REQUIRED", "Name the vendor's order.")
			}
			return errors.Join(hasActivity(c, k, v.Code), ordered(c, k, v))
		}}.routes(m),
		kindOf[Risk]{kase: k, path: "risks", kind: "RISK", summary: "a risk", severity: Risk.level}.routes(m),
		kindOf[Incident]{kase: k, path: "incidents", kind: "INCIDENT", summary: "a safety incident or near miss", severity: func(v Incident) string { return v.Severity }, check: func(c *core.C, _ Case, v *Incident) error {
			if v.Danger && v.Severity != "CRITICAL" {
				return core.Bad("INVALID_SEVERITY", "An immediate danger is always critical.")
			}
			return past(c, v.HappenedOn)
		}, added: func(c *core.C, _ *Module, k Case, e Entry, v Incident) error {
			if !v.Danger {
				return nil
			}
			return escalate(c, k, e, v.Title, v.Action)
		}}.routes(m),
		kindOf[Question]{kase: k, path: "questions", kind: "QUESTION", summary: "a request for information or a submittal", check: func(c *core.C, k Case, v *Question) error {
			return drawing(c, k, v.DrawingID)
		}}.routes(m),
		kindOf[ChangeOrder]{kase: k, path: "change-orders", kind: "CHANGE_ORDER", summary: "a change order; it takes effect when the client approves it", check: func(c *core.C, k Case, v *ChangeOrder) error {
			if ok, err := approvedPlan(c, k); err != nil || !ok {
				return errors.Join(err, core.Refuse("NO_BASELINE", "The program is not approved yet. Change it directly."))
			}
			if len(v.Set)+len(v.Drop) == 0 && v.AmountMinor == 0 {
				return core.Bad("EMPTY_CHANGE", "Change the program or the amount.")
			}
			return drawing(c, k, v.DrawingID)
		}, added: func(c *core.C, _ *Module, k Case, e Entry, v ChangeOrder) error {
			man, err := core.One[engagements.Mandate](c, "mandate", `mandates WHERE id=$1`, k.MandateID)
			if err != nil {
				return err
			}
			f, err := load(c, k)
			if err != nil {
				return err
			}
			list, _ := activities(f)
			after, err := amended(list, v)
			if err != nil {
				return err
			}
			before, err := snapshot(f, list, 0)
			if err != nil {
				return err
			}
			next, err := snapshot(f, after, e.Version)
			if err != nil {
				return err
			}
			_, err = Ask(c, man, "CHANGE_ORDER", e.ID, v.Title, map[string]any{"version": e.Version, "plan_digest": next.Digest, "change": v, "finish_before": before.Finish, "planned_finish": next.Finish, "estimate_before_minor": before.Budget, "estimated_minor": next.Budget, "activities": []any{}}, v.AmountMinor, into[ProjectData](k.Data).Currency)
			return err
		}}.routes(m),
		kindOf[Acceptance]{kase: k, path: "acceptances", kind: "ACCEPTANCE", summary: "independent acceptance of an activity", check: func(c *core.C, k Case, v *Acceptance) error {
			if err := hasActivity(c, k, v.Code); err != nil {
				return err
			}
			return independent(c, k, v.ReportID)
		}}.routes(m),
		kindOf[Warranty]{kase: k, path: "warranties", kind: "WARRANTY", summary: "a warranty or defect-liability period", check: func(_ *core.C, _ Case, v *Warranty) error {
			if v.EndsOn <= v.StartsOn {
				return core.Bad("INVALID_DATES", "The end must be after the start.")
			}
			return nil
		}}.routes(m),
		[]core.Route{
			core.Post("/cases/{id}/project/baseline", "case.edit", "Ask the client to approve this exact program", func(c *core.C, _ core.None) (Approval, error) {
				k, man, err := editable(c, c.ID("id"), "PROJECT")
				if err != nil {
					return Approval{}, err
				}
				if err = frozenPlan(c, k); err != nil {
					return Approval{}, err
				}
				f, err := load(c, k)
				if err != nil {
					return Approval{}, err
				}
				list, _ := activities(f)
				d := into[ProjectData](k.Data)
				if len(list) == 0 {
					return Approval{}, core.Refuse("CASE_NOT_READY", "Record the activities of the program.")
				}
				p, err := snapshot(f, list, k.Version)
				if err != nil {
					return Approval{}, err
				}
				if p.Budget > d.BudgetMinor {
					return Approval{}, core.Refuse("OVER_BUDGET", "The program costs more than the approved budget.")
				}
				return Ask(c, man, "PROJECT_BASELINE", k.ID, "Program: "+k.Title, p, p.Budget, d.Currency)
			}),
			core.Post("/cases/{id}/project/handover", "case.edit", "Offer the finished project to the client", func(c *core.C, _ core.None) (Approval, error) {
				k, man, err := editable(c, c.ID("id"), "PROJECT")
				if err != nil {
					return Approval{}, err
				}
				f, r, err := m.assess(c, k)
				if err != nil {
					return Approval{}, err
				}
				if b := append(r.Missing, r.Adverse...); len(b) > 0 {
					return Approval{}, core.Refuse("NOT_READY", b[0].Detail)
				}
				w, _ := records[Warranty](f, "WARRANTY")
				a, _ := records[Acceptance](f, "ACCEPTANCE")
				return Ask(c, man, "PROJECT_HANDOVER", k.ID, "Handover: "+k.Title, map[string]any{"result": r, "warranties": w, "acceptances": a, "note": "Approval accepts the work. It transfers no title, appoints no manager and pays nothing."}, 0, "")
			}),
			core.Get("/projects", "case.view", "Construction and monitoring projects with their current figures", m.portfolio, core.Paging()),
		},
	)
}

func position(lat, long string) error {
	if lat == "" && long == "" {
		return nil
	}
	a, err := core.Rat(lat)
	b, err2 := core.Rat(long)
	if err != nil || err2 != nil || a.Cmp(core.Whole(90)) > 0 || a.Cmp(core.Whole(-90)) < 0 || b.Cmp(core.Whole(180)) > 0 || b.Cmp(core.Whole(-180)) < 0 {
		return core.Bad("INVALID_POSITION", "Give a latitude and a longitude in degrees.")
	}
	return nil
}

// Summary is one line of the portfolio.
type Summary struct {
	Case
	Outcome  string         `json:"outcome"`
	Problems int            `json:"open_problems"`
	Figures  map[string]any `json:"figures"`
}

func (m *Module) portfolio(c *core.C) (core.Page[Summary], error) {
	page, err := core.List[Case](c, "cases", `workspace_id=$1 AND kind IN ('PROJECT','MONITORING') AND ($2 OR EXISTS(SELECT 1 FROM mandate_members k WHERE k.mandate_id=cases.mandate_id AND k.account_id=$3 AND k.active AND (k.role IN ('LEAD','REVIEWER') OR k.discipline=cases.service)))`, c.P.Workspace, c.P.Can("engagement.view_all"), c.P.Account)
	out := core.Page[Summary]{Items: []Summary{}, NextCursor: page.NextCursor}
	for _, k := range page.Items {
		_, r, e := m.assess(c, k)
		if e != nil {
			return out, e
		}
		s := Summary{Case: k, Outcome: r.Outcome, Problems: len(r.Missing) + len(r.Adverse), Figures: map[string]any{}}
		if all, ok := r.Computed.(map[string]any); ok {
			for n, v := range all {
				if n != "activities" && n != "stages" && n != "method" {
					s.Figures[n] = v
				}
			}
		}
		out.Items = append(out.Items, s)
	}
	return out, err
}
