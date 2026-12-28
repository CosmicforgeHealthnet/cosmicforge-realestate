// Package casework holds the specialist files behind signed reports: legal,
// title, survey, valuation, inspection, cost, monitoring, assessment, design
// and planning. Every discipline declares typed records and a function that
// computes, from those records alone, what is still missing and what follows.
package casework

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/credentials"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/engagements"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/evidence"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

func init() {
	core.Machine("cases", "OPEN>CLOSED,CLOSED>OPEN")
	core.Machine("case_entries", "OPEN>DONE,OPEN>WAIVED,OPEN>REMOVED,OPEN>REPAIRED,OPEN>APPROVED,DONE>OPEN,WAIVED>OPEN,REPAIRED>OPEN,REPAIRED>DONE,APPROVED>SUPERSEDED,OPEN>SUPERSEDED")
	core.Machine("case_templates", "DRAFT>PUBLISHED,PUBLISHED>RETIRED,DRAFT>RETIRED")
	core.Machine("approvals", "PENDING>APPROVED,PENDING>DECLINED,PENDING>STALE,APPROVED>STALE")
	core.Machine("escalations", "OPEN>ACKNOWLEDGED,OPEN>RESOLVED,ACKNOWLEDGED>RESOLVED")
}

// Module runs case files.
type Module struct {
	// Decided lets a module react to a client's decision about its subject.
	Decided map[string]func(c *core.C, a Approval) error
}

// Case is one specialist file.
type Case struct {
	core.Base
	MandateID   ids.ID          `json:"mandate_id"`
	Kind        string          `json:"kind"`
	Service     string          `json:"service"`
	Title       string          `json:"title"`
	PropertyRef *ids.ID         `json:"property_ref"`
	TemplateID  *ids.ID         `json:"template_id"`
	PreviousID  *ids.ID         `json:"previous_id"`
	Data        json.RawMessage `json:"data"`
	Conclusion  json.RawMessage `json:"conclusion"`
	CreatedBy   ids.ID          `json:"created_by"`
}

// Entry is one record of a file.
type Entry struct {
	core.Base
	CaseID      ids.ID          `json:"case_id"`
	MandateID   ids.ID          `json:"mandate_id"`
	Kind        string          `json:"kind"`
	Data        json.RawMessage `json:"data"`
	Severity    string          `json:"severity"`
	DueOn       *time.Time      `json:"due_on"`
	EvidenceIDs []ids.ID        `json:"evidence_ids"`
	AuthorID    ids.ID          `json:"author_id"`
	Resolution  string          `json:"resolution"`
	ResolvedBy  *ids.ID         `json:"resolved_by"`
	ResolvedAt  *time.Time      `json:"resolved_at"`
	ClientRef   *ids.ID         `json:"client_ref"`
	RemindedAt  *time.Time      `json:"reminded_at"`
}

// Blocker is one reason a file is not ready, or a positive conclusion is not
// supported.
type Blocker struct {
	Code    string  `json:"code"`
	Detail  string  `json:"detail"`
	EntryID *ids.ID `json:"entry_id"`
}

// Result is what follows from the records.
type Result struct {
	// Missing stops a signed conclusion of any kind.
	Missing []Blocker `json:"missing"`
	// Adverse facts stop a favourable outcome. They can and should be reported.
	Adverse []Blocker `json:"adverse"`
	Outcome string    `json:"outcome"`
	// Favourable is false for anything negative, unknown or out of date.
	Favourable bool `json:"favourable"`
	Computed   any  `json:"computed"`
}

func (r *Result) missing(id *ids.ID, code, format string, a ...any) {
	r.Missing = append(r.Missing, Blocker{code, fmt.Sprintf(format, a...), id})
}

func (r *Result) adverse(id *ids.ID, code, format string, a ...any) {
	r.Adverse = append(r.Adverse, Blocker{code, fmt.Sprintf(format, a...), id})
}

func (r *Result) judge(good, bad string) {
	r.Favourable = len(r.Missing) == 0 && len(r.Adverse) == 0
	r.Outcome = bad
	if r.Favourable {
		r.Outcome = good
	}
}

// File is a case with its live records.
type File struct {
	Case
	now     time.Time
	entries []Entry
	content Content // of the template
	// stale holds approved drawings that these records rely on and that a
	// newer approved revision has replaced.
	stale map[string]bool
	// vendor holds the last known outcome of linked supplies.
	vendor map[string]string
}

func (f File) of(kind string) []Entry {
	var out []Entry
	for _, e := range f.entries {
		if e.Kind == kind {
			out = append(out, e)
		}
	}
	return out
}

// records decodes the live records of one kind.
func records[T any](f File, kind string) (list []T, meta []Entry) {
	for _, e := range f.of(kind) {
		var v T
		if json.Unmarshal(e.Data, &v) == nil {
			list, meta = append(list, v), append(meta, e)
		}
	}
	return list, meta
}

func into[T any](raw json.RawMessage) (v T) {
	_ = json.Unmarshal(raw, &v) // written by this service from a validated T
	return v
}

type discipline struct {
	kind    string
	tag     string
	reports []string
	assess  func(f File) Result
	routes  func(m *Module) []core.Route
}

var disciplines = map[string]discipline{}

func register(d discipline) { disciplines[d.kind] = d }

// open loads a case the principal works on. A specialist sees the files of
// their own discipline; the lead and reviewers see all of the mandate.
func open(c *core.C, id ids.ID, lock bool) (Case, engagements.Mandate, error) {
	q := `cases WHERE id=$1 AND workspace_id=$2 AND ($3 OR EXISTS(SELECT 1 FROM mandate_members k WHERE k.mandate_id=cases.mandate_id AND k.account_id=$4 AND k.active AND (k.role IN ('LEAD','REVIEWER') OR k.discipline=cases.service)))`
	if lock {
		q += " FOR UPDATE"
	}
	v, err := core.One[Case](c, "case", q, id, c.P.Workspace, c.P.Can("engagement.view_all") && !lock, c.P.Account)
	if err != nil {
		return v, engagements.Mandate{}, err
	}
	man, err := core.One[engagements.Mandate](c, "mandate", `mandates WHERE id=$1`, v.MandateID)
	return v, man, err
}

// editable is open for a change: the mandate must still run.
func editable(c *core.C, id ids.ID, kind string) (Case, engagements.Mandate, error) {
	v, m, err := open(c, id, true)
	if err != nil {
		return v, m, err
	}
	if kind != "" && !slices.Contains(strings.Split(kind, "|"), v.Kind) {
		return v, m, core.Missing("case")
	}
	if v.State != "OPEN" {
		return v, m, core.Refuse("CASE_CLOSED", "The case is closed. Reopen it first.")
	}
	_, err = engagements.Active(c, v.MandateID, false)
	return v, m, err
}

// New opens a case of a discipline.
type New[T any] struct {
	Title      string  `json:"title" schema:"required,min=3,max=200"`
	Service    string  `json:"service" schema:"required,format=code"`
	TemplateID *ids.ID `json:"template_id"`
	PreviousID *ids.ID `json:"previous_id"`
	Data       T       `json:"data" schema:"required"`
}

// Change replaces the header of a case.
type Change[T any] struct {
	Version int64 `json:"version" schema:"required,min=1"`
	Data    T     `json:"data" schema:"required"`
}

func encode(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

// header declares the routes that open a case and change its typed header.
func header[T any](kind, path string, check func(*core.C, engagements.Mandate, *T) error) []core.Route {
	ok := func(c *core.C, m engagements.Mandate, v *T) error {
		if check == nil {
			return nil
		}
		return check(c, m, v)
	}
	return []core.Route{
		core.Post("/mandates/{id}/cases/"+path, "case.edit", "Open a "+strings.ToLower(kind)+" case", func(c *core.C, in New[T]) (Case, error) {
			v, err := engagements.Active(c, c.ID("id"), false)
			if err != nil {
				return Case{}, err
			}
			who, err := engagements.MemberOf(c, v.ID, c.P.Account)
			if err != nil {
				return Case{}, err
			}
			s, err := core.One[credentials.ServiceType](c, "service", `current_services WHERE code=$1`, in.Service)
			if err != nil {
				return Case{}, err
			}
			if s.CaseKind == nil || *s.CaseKind != kind {
				return Case{}, core.Bad("WRONG_DISCIPLINE", "The service %s does not use this kind of case.", in.Service)
			}
			// Another discipline joins by being on the team for it.
			if in.Service != v.Service && who.Role != "LEAD" && who.Discipline != in.Service {
				return Case{}, core.Denied("WRONG_DISCIPLINE", "You are on this mandate for another discipline.")
			}
			if in.TemplateID != nil {
				if ok, err := c.Exists(`case_templates WHERE id=$1 AND kind=$2 AND state='PUBLISHED' AND (workspace_id IS NULL OR workspace_id=$3)`, in.TemplateID, kind, c.P.Workspace); err != nil || !ok {
					return Case{}, errors.Join(err, core.Missing("template"))
				}
			}
			if in.PreviousID != nil {
				if ok, err := c.Exists(`cases WHERE id=$1 AND workspace_id=$2 AND kind=$3 AND property_ref IS NOT DISTINCT FROM $4`, in.PreviousID, c.P.Workspace, kind, v.PropertyRef); err != nil || !ok {
					return Case{}, errors.Join(err, core.Missing("earlier case"))
				}
			}
			if err = ok(c, v, &in.Data); err != nil {
				return Case{}, err
			}
			k, err := core.Insert(c, "cases", Case{Base: c.New("OPEN"), MandateID: v.ID, Kind: kind, Service: in.Service, Title: in.Title, PropertyRef: v.PropertyRef, TemplateID: in.TemplateID, PreviousID: in.PreviousID, Data: encode(in.Data), Conclusion: json.RawMessage(`{}`), CreatedBy: c.P.Account})
			c.Audit("case.opened", "case", k.ID, map[string]any{"kind": kind})
			return k, err
		}, core.Status(201)),
		core.Put("/cases/{id}/"+path, "case.edit", "Change the "+strings.ToLower(kind)+" case details", func(c *core.C, in Change[T]) (Case, error) {
			k, v, err := editable(c, c.ID("id"), kind)
			if err == nil {
				err = ok(c, v, &in.Data)
			}
			if err != nil {
				return k, err
			}
			return core.Update[Case](c, "cases", k.ID, in.Version, core.Set{"data": encode(in.Data)})
		}),
	}
}

// Record is one typed record. client_ref makes an offline draft safe to send
// again: the same reference with the same content is the same record.
type Record[T any] struct {
	Version     int64     `json:"version" schema:"min=0"`
	Data        T         `json:"data" schema:"required"`
	EvidenceIDs []ids.ID  `json:"evidence_ids" schema:"items=50"`
	DueOn       core.Date `json:"due_on" schema:"format=date"`
	ClientRef   *ids.ID   `json:"client_ref"`
}

// kindOf declares a kind of record.
type kindOf[T any] struct {
	kase, path, kind, summary string
	proof                     bool // needs at least one document
	check                     func(c *core.C, k Case, v *T) error
	proven                    func(c *core.C, v T, evidence []ids.ID) error // whether the documents fit the record
	severity                  func(T) string
	added                     func(c *core.C, m *Module, k Case, e Entry, v T) error
}

func proofs(c *core.C, k Case, list []ids.ID) error {
	for _, id := range list {
		i, err := core.One[evidence.Item](c, "evidence", `evidence_items WHERE id=$1 AND mandate_id=$2`, id, k.MandateID)
		if err != nil {
			return core.Bad("EVIDENCE_NOT_FOUND", "A cited document does not belong to this mandate.")
		}
		if i.State != "PROVIDED" && i.State != "ACCEPTED" {
			return core.Refuse("EVIDENCE_NOT_USABLE", "The document “"+i.Label+"” is "+i.State+".")
		}
	}
	return nil
}

func (d kindOf[T]) routes(m *Module) []core.Route {
	level := func(v T) string {
		if d.severity == nil {
			return ""
		}
		return d.severity(v)
	}
	check := func(c *core.C, k Case, in *Record[T]) error {
		if d.proof && len(in.EvidenceIDs) == 0 {
			return core.Bad("EVIDENCE_REQUIRED", "Attach the document that supports this record.")
		}
		if err := proofs(c, k, in.EvidenceIDs); err != nil {
			return err
		}
		if d.proven != nil {
			if err := d.proven(c, in.Data, in.EvidenceIDs); err != nil {
				return err
			}
		}
		if d.check == nil {
			return nil
		}
		return d.check(c, k, &in.Data)
	}
	return []core.Route{
		core.Post("/cases/{id}/"+d.path, "case.edit", "Record "+d.summary, func(c *core.C, in Record[T]) (Entry, error) {
			k, _, err := editable(c, c.ID("id"), d.kase)
			if err != nil {
				return Entry{}, err
			}
			if in.ClientRef != nil {
				old, err := core.All[Entry](c, `case_entries WHERE case_id=$1 AND client_ref=$2`, k.ID, in.ClientRef)
				if err != nil {
					return Entry{}, err
				}
				if len(old) == 1 {
					same, err := c.Exists(`case_history WHERE subject_id=$1 AND version=1 AND data=$2::jsonb`, old[0].ID, encode(in.Data))
					if err == nil && !same {
						err = core.Refuse("SYNC_CONFLICT", "This draft was already sent with other content. Open the saved record and change it.")
					}
					return old[0], err
				}
			}
			if err = check(c, k, &in); err != nil {
				return Entry{}, err
			}
			e, err := core.Insert(c, "case_entries", Entry{Base: c.New("OPEN"), CaseID: k.ID, MandateID: k.MandateID, Kind: d.kind, Data: encode(in.Data), Severity: level(in.Data), DueOn: core.Day(in.DueOn), EvidenceIDs: in.EvidenceIDs, AuthorID: c.P.Account, ClientRef: in.ClientRef})
			if err == nil && d.added != nil {
				err = d.added(c, m, k, e, in.Data)
			}
			return e, err
		}, core.Status(201)),
		core.Put("/cases/{id}/"+d.path+"/{entry_id}", "case.edit", "Change "+d.summary, func(c *core.C, in Record[T]) (Entry, error) {
			k, _, err := editable(c, c.ID("id"), d.kase)
			if err != nil {
				return Entry{}, err
			}
			e, err := core.One[Entry](c, "record", `case_entries WHERE id=$1 AND case_id=$2 AND kind=$3 FOR UPDATE`, c.ID("entry_id"), k.ID, d.kind)
			if err != nil {
				return e, err
			}
			if e.State != "OPEN" {
				return e, core.Refuse("RECORD_CLOSED", "Reopen the record before you change it.")
			}
			if err = check(c, k, &in); err != nil {
				return e, err
			}
			e, err = core.Update[Entry](c, "case_entries", e.ID, in.Version, core.Set{"data": encode(in.Data), "severity": level(in.Data), "due_on": core.Day(in.DueOn), "evidence_ids": append([]ids.ID{}, in.EvidenceIDs...), "reminded_at": nil})
			if err == nil && d.added != nil {
				err = d.added(c, m, k, e, in.Data)
			}
			return e, err
		}),
	}
}

// Step moves a record.
type Step struct {
	Version     int64    `json:"version" schema:"required,min=1"`
	State       string   `json:"state" schema:"required,enum=OPEN|DONE|WAIVED|REMOVED|REPAIRED"`
	Resolution  string   `json:"resolution" schema:"max=2000"`
	EvidenceIDs []ids.ID `json:"evidence_ids" schema:"items=50"`
}

// step moves one record. A waiver needs a reason and the lead; closing a
// defect needs an independent look after the repair.
func (m *Module) step(c *core.C, in Step) (Entry, error) {
	k, v, err := editable(c, c.ID("id"), "")
	if err != nil {
		return Entry{}, err
	}
	e, err := core.One[Entry](c, "record", `case_entries WHERE id=$1 AND case_id=$2 FOR UPDATE`, c.ID("entry_id"), k.ID)
	if err != nil {
		return e, err
	}
	if err = core.Expect(e.Version, in.Version); err != nil {
		return e, err
	}
	if in.State != "OPEN" && in.State != "DONE" && len(in.Resolution) < 3 {
		return e, core.Bad("REASON_REQUIRED", "Give a reason.")
	}
	if in.State == "WAIVED" {
		if v.LeadID != c.P.Account {
			return e, core.Denied("LEAD_REQUIRED", "The lead professional decides a waiver.")
		}
		if e.Severity == "CRITICAL" || slices.Contains(neverWaived, e.Kind) {
			return e, core.Denied("NOT_WAIVABLE", "This record cannot be waived. Resolve it.")
		}
	}
	if err = proofs(c, k, in.EvidenceIDs); err != nil {
		return e, err
	}
	if f := stepRules[e.Kind]; f != nil {
		if err = f(c, k, e, in); err != nil {
			return e, err
		}
	}
	if in.State == "REPAIRED" && e.Kind != "DEFECT" && e.Kind != "HAZARD" {
		return e, core.Bad("INVALID_STATE", "Only a defect can be marked as repaired.")
	}
	set := core.Set{"resolution": in.Resolution, "resolved_by": nil, "resolved_at": nil}
	if in.State != "OPEN" {
		set["resolved_by"], set["resolved_at"] = c.P.Account, c.Now()
	}
	if len(in.EvidenceIDs) > 0 {
		set["evidence_ids"] = append(slices.Clone(e.EvidenceIDs), in.EvidenceIDs...)
	}
	e, err = core.Transition[Entry](c, "case_entries", e.Base, in.State, set)
	c.Audit("case.record_"+strings.ToLower(in.State), "case", k.ID, map[string]any{"entry_id": e.ID, "kind": e.Kind})
	return e, err
}

var (
	neverWaived = []string{"SEARCH", "TITLE_LINK", "IDENTITY", "COMPARABLE", "CALCULATION", "GEOMETRY", "BASELINE", "VARIATION", "RELEASE", "PERMIT", "BOQ_LINE", "DRAWING", "STAGE"}
	stepRules   = map[string]func(c *core.C, k Case, e Entry, in Step) error{}
)

// load reads the whole file for an assessment.
func load(c *core.C, k Case) (File, error) {
	f := File{Case: k, now: c.Now()}
	var err error
	if f.entries, err = core.All[Entry](c, `case_entries WHERE case_id=$1 AND state<>'REMOVED' ORDER BY id LIMIT 5000`, k.ID); err != nil {
		return f, err
	}
	old, err := core.All[Entry](c, `case_entries WHERE state<>'APPROVED' AND id IN (SELECT (data->>'drawing_id')::uuid FROM case_entries WHERE case_id=$1 AND state<>'REMOVED' AND data->>'drawing_id' IS NOT NULL)`, k.ID)
	if err != nil {
		return f, err
	}
	f.stale = map[string]bool{}
	for _, e := range old {
		f.stale[e.ID.String()] = true
	}
	if k.Kind == "PROJECT" {
		if f.vendor, err = vendorStates(c, k); err != nil {
			return f, err
		}
		built, err := c.Exists(`case_entries e JOIN mandates a ON a.id=e.mandate_id JOIN mandates b ON b.id=$1 WHERE e.kind='DRAWING' AND e.state='APPROVED' AND e.data->>'release'='AS_BUILT' AND (a.id=b.id OR a.party_id=b.party_id AND a.party_domain=b.party_domain AND (a.project_ref=b.project_ref OR a.property_ref=b.property_ref))`, k.MandateID)
		if err != nil {
			return f, err
		}
		f.stale["AS_BUILT"] = !built
	}
	if k.TemplateID != nil {
		t, err := core.One[Template](c, "template", `case_templates WHERE id=$1`, k.TemplateID)
		if err != nil {
			return f, err
		}
		f.content = t.Content
	}
	return f, nil
}

func (m *Module) assess(c *core.C, k Case) (File, Result, error) {
	f, err := load(c, k)
	if err != nil {
		return f, Result{}, err
	}
	r := disciplines[k.Kind].assess(f)
	for _, l := range []*[]Blocker{&r.Missing, &r.Adverse} {
		if *l == nil {
			*l = []Blocker{}
		}
	}
	return f, r, nil
}

// Snapshot is the content a report freezes. It refuses while required work
// is missing; an unfavourable result is a result and can be signed.
func (m *Module) Snapshot(c *core.C, v engagements.Mandate, id ids.ID, kind string, signing []string) (any, string, bool, error) {
	k, err := core.One[Case](c, "case", `cases WHERE id=$1 AND mandate_id=$2 FOR SHARE`, id, v.ID)
	if err != nil {
		return nil, "", false, err
	}
	if !slices.Contains(disciplines[k.Kind].reports, kind) {
		return nil, "", false, core.Bad("WRONG_REPORT_KIND", "A %s case supports %s.", k.Kind, strings.Join(disciplines[k.Kind].reports, ", "))
	}
	if !slices.Contains(signing, k.Service) {
		return nil, "", false, core.Bad("WRONG_SIGNER", "A professional for %s must sign this case.", k.Service)
	}
	f, r, err := m.assess(c, k)
	if err != nil {
		return nil, "", false, err
	}
	if len(r.Missing) > 0 {
		return nil, "", false, core.Refuse("CASE_NOT_READY", "The case is not complete: "+r.Missing[0].Detail)
	}
	type row struct {
		ID         ids.ID          `json:"id"`
		Version    int64           `json:"version"`
		Kind       string          `json:"kind"`
		State      string          `json:"state"`
		Severity   string          `json:"severity"`
		Data       json.RawMessage `json:"data"`
		Evidence   []ids.ID        `json:"evidence_ids"`
		Resolution string          `json:"resolution"`
	}
	rows := make([]row, 0, len(f.entries))
	for _, e := range f.entries {
		rows = append(rows, row{e.ID, e.Version, e.Kind, e.State, e.Severity, e.Data, e.EvidenceIDs, e.Resolution})
	}
	return map[string]any{"case_id": k.ID, "case_version": k.Version, "kind": k.Kind, "service": k.Service, "data": k.Data, "conclusion": k.Conclusion, "records": rows, "result": r}, r.Outcome, !r.Favourable, nil
}

// Detail is a case with its assessment.
type Detail struct {
	Case
	Result Result `json:"result"`
}

// ItemSpec is one line of a checklist template.
type ItemSpec struct {
	Code     string `json:"code" schema:"required,format=code"`
	Area     string `json:"area" schema:"required,max=100"`
	Label    string `json:"label" schema:"required,min=3,max=300"`
	Required bool   `json:"required"`
}

// Threshold is a limit of an assessment method. Limits come from the
// operator's method and carry their source; the service invents none.
type Threshold struct {
	Parameter string `json:"parameter" schema:"required,format=code"`
	Unit      string `json:"unit" schema:"required,min=1,max=30"`
	Min       string `json:"min" schema:"format=decimal"`
	Max       string `json:"max" schema:"format=decimal"`
	Source    string `json:"source" schema:"required,min=5,max=300"`
}

// Content is a template.
type Content struct {
	Items      []ItemSpec  `json:"items" schema:"items=300"`
	Thresholds []Threshold `json:"thresholds" schema:"items=200"`
}

// Template is a versioned checklist or method.
type Template struct {
	ID          ids.ID    `json:"id"`
	Version     int64     `json:"version"`
	WorkspaceID *ids.ID   `json:"workspace_id"`
	Kind        string    `json:"kind"`
	Code        string    `json:"code"`
	Revision    int       `json:"revision"`
	Title       string    `json:"title"`
	Method      string    `json:"method"`
	Content     Content   `json:"content"`
	State       string    `json:"state"`
	CreatedBy   *ids.ID   `json:"created_by"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// TemplateInput publishes a new revision.
type TemplateInput struct {
	Kind    string  `json:"kind" schema:"required,enum=INSPECTION|ASSESSMENT"`
	Code    string  `json:"code" schema:"required,format=code"`
	Title   string  `json:"title" schema:"required,min=3,max=200"`
	Method  string  `json:"method" schema:"required,min=5,max=2000"`
	Content Content `json:"content" schema:"required"`
}

func (m *Module) template(c *core.C, in TemplateInput) (Template, error) {
	if len(in.Content.Items)+len(in.Content.Thresholds) == 0 {
		return Template{}, core.Bad("EMPTY_TEMPLATE", "Add checklist items or thresholds.")
	}
	seen := map[string]bool{}
	for _, i := range in.Content.Items {
		if seen[i.Code] {
			return Template{}, core.Bad("DUPLICATE_ITEM", "Item code %s appears twice.", i.Code)
		}
		seen[i.Code] = true
	}
	for _, t := range in.Content.Thresholds {
		if t.Min == "" && t.Max == "" {
			return Template{}, core.Bad("INVALID_THRESHOLD", "Threshold %s has no limit.", t.Parameter)
		}
	}
	t := Template{ID: ids.New(), WorkspaceID: &c.P.Workspace, Kind: in.Kind, Code: in.Code, Title: in.Title, Method: in.Method, Content: in.Content, State: "PUBLISHED", CreatedBy: &c.P.Account}
	if _, err := c.Exec(`UPDATE case_templates SET state='RETIRED',version=version+1,updated_at=now() WHERE workspace_id=$1 AND kind=$2 AND code=$3 AND state='PUBLISHED'`, c.P.Workspace, in.Kind, in.Code); err != nil {
		return t, err
	}
	if _, err := c.Scan([]any{&t.Revision}, `SELECT coalesce(max(revision),0)+1 FROM case_templates WHERE workspace_id=$1 AND kind=$2 AND code=$3`, c.P.Workspace, in.Kind, in.Code); err != nil {
		return t, err
	}
	c.Audit("template.published", "template", t.ID, map[string]any{"code": t.Code, "revision": t.Revision})
	return core.Insert(c, "case_templates", t)
}

// Approval is a client's decision about one exact thing.
type Approval struct {
	core.Base
	MandateID   ids.ID          `json:"mandate_id"`
	SubjectType string          `json:"subject_type"`
	SubjectID   ids.ID          `json:"subject_id"`
	Title       string          `json:"title"`
	Detail      json.RawMessage `json:"detail"`
	Digest      string          `json:"digest"`
	AmountMinor int64           `json:"amount_minor"`
	Currency    string          `json:"currency"`
	RequestedBy ids.ID          `json:"requested_by"`
	DecidedBy   string          `json:"decided_by"`
	DecidedAt   *time.Time      `json:"decided_at"`
	Reason      string          `json:"reason"`
}

// Ask requests a client's approval of detail. An older open request for the
// same subject becomes stale. An approval never moves money.
func Ask(c *core.C, v engagements.Mandate, subjectType string, subject ids.ID, title string, detail any, amount int64, currency string) (Approval, error) {
	if _, err := c.Exec(`UPDATE approvals SET state='STALE',version=version+1,updated_at=now() WHERE subject_type=$1 AND subject_id=$2 AND state='PENDING'`, subjectType, subject); err != nil {
		return Approval{}, err
	}
	raw := encode(detail)
	a, err := core.Insert(c, "approvals", Approval{Base: core.Base{ID: ids.New(), WorkspaceID: v.WorkspaceID, State: "PENDING"}, MandateID: v.ID, SubjectType: subjectType, SubjectID: subject, Title: title, Detail: raw, Digest: security.SHA256Hex([]byte(subjectType + "\n" + subject.String() + "\n" + string(raw))), AmountMinor: amount, Currency: currency, RequestedBy: c.P.Account})
	if err != nil {
		return a, err
	}
	c.Audit("approval.requested", strings.ToLower(subjectType), subject, map[string]any{"approval_id": a.ID, "digest": a.Digest, "amount_minor": amount})
	return a, engagements.TellClient(c, v.ClientID, "Your approval is needed", "approval", a.ID, "approval:"+a.ID.String())
}

// Decide answers one exact request.
type Decide struct {
	Digest  string `json:"digest" schema:"required,min=64,max=64"`
	Approve *bool  `json:"approve" schema:"required"`
	Reason  string `json:"reason" schema:"max=1000"`
}

func (m *Module) decide(c *core.C, p engagements.Party, in Decide) (Approval, error) {
	a, err := core.One[Approval](c, "approval", `approvals WHERE id=$1 FOR UPDATE`, c.ID("id"))
	if err != nil {
		return a, err
	}
	v, err := engagements.ForParty(c, p, a.MandateID, false)
	if err != nil {
		return Approval{}, core.Missing("approval")
	}
	if a.Digest != in.Digest {
		return a, core.Refuse("TERMS_CHANGED", "This is not what you were shown.")
	}
	if v.State != "ACTIVE" && v.State != "PAUSED" {
		return a, core.Refuse("MANDATE_NOT_ACTIVE", "The mandate has ended.")
	}
	to := "DECLINED"
	if *in.Approve {
		to = "APPROVED"
	}
	if a, err = core.Transition[Approval](c, "approvals", a.Base, to, core.Set{"decided_by": p.Name(), "decided_at": c.Now(), "reason": in.Reason}); err != nil {
		return a, err
	}
	c.Audit("approval."+strings.ToLower(to), strings.ToLower(a.SubjectType), a.SubjectID, map[string]any{"approval_id": a.ID, "digest": a.Digest, "by": p.Name()})
	if f := m.Decided[a.SubjectType]; f != nil {
		if err = f(c, a); err != nil {
			return a, err
		}
	}
	return a, c.Notify(core.Notice{Kind: "APPROVAL", Account: a.RequestedBy, Workspace: a.WorkspaceID, Title: "A client answered your request", Message: "Open the app to see the decision.", LinkType: "approval", Link: a.ID, Dedupe: "approval-answer:" + a.ID.String()})
}

// Approved reports whether subject has an approval with this exact detail.
func Approved(c *core.C, subjectType string, subject ids.ID) (Approval, bool, error) {
	l, err := core.All[Approval](c, `approvals WHERE subject_type=$1 AND subject_id=$2 AND state='APPROVED' ORDER BY id DESC LIMIT 1`, subjectType, subject)
	if err != nil || len(l) == 0 {
		return Approval{}, false, err
	}
	return l[0], true, nil
}

// Escalation is an immediate danger that someone must confirm.
type Escalation struct {
	core.Base
	MandateID      ids.ID     `json:"mandate_id"`
	CaseID         ids.ID     `json:"case_id"`
	EntryID        ids.ID     `json:"entry_id"`
	Title          string     `json:"title"`
	Advice         string     `json:"advice"`
	RaisedBy       ids.ID     `json:"raised_by"`
	AcknowledgedBy string     `json:"acknowledged_by"`
	AcknowledgedAt *time.Time `json:"acknowledged_at"`
	Resolution     string     `json:"resolution"`
	ResolvedAt     *time.Time `json:"resolved_at"`
	Reminders      int        `json:"reminders"`
	NextReminderAt time.Time  `json:"next_reminder_at"`
}

// escalate warns the client and the lead at once, outside any report. A
// record that is edited while its escalation runs raises no second one.
func escalate(c *core.C, k Case, e Entry, title, advice string) error {
	n, err := c.Exec(`INSERT INTO escalations(id,workspace_id,mandate_id,case_id,entry_id,title,advice,raised_by,next_reminder_at,state) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,'OPEN') ON CONFLICT (entry_id) DO NOTHING`, ids.New(), k.WorkspaceID, k.MandateID, k.ID, e.ID, title, advice, c.P.Account, c.Now().Add(time.Hour))
	if err != nil || n == 0 {
		return err
	}
	c.Audit("safety.escalated", "case", k.ID, map[string]any{"entry_id": e.ID})
	return warn(c, k.MandateID, e.ID, 0)
}

func warn(c *core.C, mandate, entry ids.ID, round int) error {
	v, err := core.One[engagements.Mandate](c, "mandate", `mandates WHERE id=$1`, mandate)
	if err != nil {
		return err
	}
	key := fmt.Sprintf("danger:%s:%d", entry, round)
	k, err := core.One[engagements.Client](c, "client", `clients WHERE id=$1`, v.ClientID)
	if err != nil {
		return err
	}
	const title, message = "Urgent safety warning about your property", "Keep people away from the reported danger. Open the app or your private link and confirm that you have read it."
	n := core.Notice{Kind: "SAFETY", Urgent: true, Title: title, Message: message, LinkType: "mandate", Link: v.ID, Dedupe: key + ":client", Email: k.Email}
	if k.PartyID != nil {
		n.Domain, n.Recipient, n.Email = platform.Domain(k.PartyDomain), *k.PartyID, ""
	}
	if k.PartyID != nil || k.Email != "" {
		if err = c.Notify(n); err != nil {
			return err
		}
	}
	return c.Notify(core.Notice{Kind: "SAFETY", Urgent: true, Account: v.LeadID, Workspace: v.WorkspaceID, Title: "Urgent safety finding", Message: "Make sure the client has been told. Open the case.", LinkType: "mandate", Link: v.ID, Dedupe: key + ":lead"})
}

// Close ends an escalation with evidence of what made the place safe.
type Close struct {
	Resolution  string   `json:"resolution" schema:"required,min=10,max=2000"`
	EvidenceIDs []ids.ID `json:"evidence_ids" schema:"required,items=20"`
}

func (m *Module) resolveDanger(c *core.C, in Close) (Escalation, error) {
	x, err := core.Lock[Escalation](c, "escalations", "escalation", c.ID("id"))
	if err != nil {
		return x, err
	}
	k, _, err := editable(c, x.CaseID, "")
	if err != nil {
		return x, err
	}
	if len(in.EvidenceIDs) == 0 {
		return x, core.Bad("EVIDENCE_REQUIRED", "Show what made the place safe.")
	}
	if err = proofs(c, k, in.EvidenceIDs); err != nil {
		return x, err
	}
	if ok, err := c.Exists(`case_entries WHERE id=$1 AND state='DONE'`, x.EntryID); err != nil || !ok {
		return x, errors.Join(err, core.Refuse("DANGER_OPEN", "Close the finding after a reinspection first."))
	}
	x, err = core.Transition[Escalation](c, "escalations", x.Base, "RESOLVED", core.Set{"resolution": in.Resolution, "resolved_at": c.Now()})
	c.Audit("safety.resolved", "case", x.CaseID, map[string]any{"entry_id": x.EntryID})
	return x, err
}

func (m *Module) acknowledge(c *core.C, x Escalation, by string) (Escalation, error) {
	x, err := core.Transition[Escalation](c, "escalations", x.Base, "ACKNOWLEDGED", core.Set{"acknowledged_by": by, "acknowledged_at": c.Now()})
	c.Audit("safety.acknowledged", "case", x.CaseID, map[string]any{"by": by})
	return x, err
}

// Sweep repeats unconfirmed warnings and reminds of deadlines.
func (m *Module) Sweep(c *core.C) error {
	return c.InTx(func() error {
		list, err := core.All[Escalation](c, `escalations WHERE state='OPEN' AND next_reminder_at<=$1 AND reminders<48 ORDER BY next_reminder_at LIMIT 100 FOR UPDATE SKIP LOCKED`, c.Now())
		if err != nil {
			return err
		}
		for _, x := range list {
			if x, err = core.Update[Escalation](c, "escalations", x.ID, x.Version, core.Set{"reminders": x.Reminders + 1, "next_reminder_at": c.Now().Add(4 * time.Hour)}); err != nil {
				return err
			}
			if err = warn(c, x.MandateID, x.EntryID, x.Reminders); err != nil {
				return err
			}
		}
		due, err := core.All[Entry](c, `case_entries WHERE state='OPEN' AND reminded_at IS NULL AND due_on<=(($1::timestamptz)+interval '3 days')::date ORDER BY due_on LIMIT 200 FOR UPDATE SKIP LOCKED`, c.Now())
		if err != nil {
			return err
		}
		for _, e := range due {
			if _, err = core.Update[Entry](c, "case_entries", e.ID, e.Version, core.Set{"reminded_at": c.Now()}); err != nil {
				return err
			}
			if err = c.Notify(core.Notice{Kind: "DEADLINE", Account: e.AuthorID, Workspace: e.WorkspaceID, Title: "A case deadline is close", Message: "Open the case to see what is due.", LinkType: "case", Link: e.CaseID, Dedupe: fmt.Sprintf("case-due:%s:%d", e.ID, e.Version)}); err != nil {
				return err
			}
		}
		return nil
	})
}

// Conclude records the professional's judgement; the discipline refuses one
// that contradicts its own records.
type Conclude struct {
	Version        int64    `json:"version" schema:"required,min=1"`
	Recommendation string   `json:"recommendation" schema:"required,enum=PROCEED|PROCEED_WITH_CONDITIONS|DO_NOT_PROCEED|NO_RECOMMENDATION"`
	Risk           string   `json:"risk" schema:"required,enum=LOW|MEDIUM|HIGH"`
	Conditions     []string `json:"conditions" schema:"max=1000,items=50"`
	Rationale      string   `json:"rationale" schema:"required,min=10,max=5000"`
}

func (m *Module) conclude(c *core.C, in Conclude) (Detail, error) {
	k, _, err := editable(c, c.ID("id"), "")
	if err != nil {
		return Detail{}, err
	}
	_, r, err := m.assess(c, k)
	if err != nil {
		return Detail{}, err
	}
	if in.Recommendation == "PROCEED" && (len(r.Adverse) > 0 || in.Risk == "HIGH") {
		return Detail{}, core.Refuse("CONCLUSION_CONTRADICTED", "The case still has open problems, so an unconditional recommendation is not possible.")
	}
	if in.Recommendation == "PROCEED_WITH_CONDITIONS" && len(in.Conditions) == 0 {
		return Detail{}, core.Bad("CONDITIONS_REQUIRED", "Name the conditions.")
	}
	version := in.Version
	in.Version = 0
	if k, err = core.Update[Case](c, "cases", k.ID, version, core.Set{"conclusion": encode(in)}); err != nil {
		return Detail{}, err
	}
	_, r, err = m.assess(c, k)
	c.Audit("case.concluded", "case", k.ID, map[string]any{"recommendation": in.Recommendation, "risk": in.Risk})
	return Detail{Case: k, Result: r}, err
}

// Routes declares the case API.
func (m *Module) Routes() []core.Route {
	common := core.Tagged("Specialist cases",
		core.Get("/mandates/{id}/cases", "case.view", "Cases of a mandate", func(c *core.C) (core.Page[Case], error) {
			return core.List[Case](c, "cases", `mandate_id=$1 AND workspace_id=$2 AND ($3 OR EXISTS(SELECT 1 FROM mandate_members k WHERE k.mandate_id=cases.mandate_id AND k.account_id=$4 AND k.active AND (k.role IN ('LEAD','REVIEWER') OR k.discipline=cases.service)))`, c.ID("id"), c.P.Workspace, c.P.Can("engagement.view_all"), c.P.Account)
		}, core.Paging()),
		core.Get("/cases/{id}", "case.view", "One case with what is missing and what follows from its records", func(c *core.C) (Detail, error) {
			k, _, err := open(c, c.ID("id"), false)
			if err != nil {
				return Detail{}, err
			}
			_, r, err := m.assess(c, k)
			return Detail{Case: k, Result: r}, err
		}),
		core.Get("/cases/{id}/records", "case.view", "Records of a case", func(c *core.C) (core.Page[Entry], error) {
			k, _, err := open(c, c.ID("id"), false)
			if err != nil {
				return core.Page[Entry]{}, err
			}
			return core.List[Entry](c, "case_entries", "case_id=$1 AND ($2='' OR kind=$2) AND ($3='' OR state=$3)", k.ID, c.Query("kind"), c.Query("state"))
		}, core.Q("kind", "Only this kind."), core.Q("state", "Only this state."), core.Paging()),
		core.Get("/cases/{id}/records/{entry_id}/history", "case.view", "Every earlier version of a record", func(c *core.C) (History, error) {
			k, _, err := open(c, c.ID("id"), false)
			if err != nil {
				return History{}, err
			}
			v, err := core.All[Past](c, `case_history WHERE subject_id=(SELECT id FROM case_entries WHERE id=$1 AND case_id=$2) ORDER BY version`, c.ID("entry_id"), k.ID)
			return History{Items: v}, err
		}),
		core.Post("/cases/{id}/records/{entry_id}/state", "case.edit", "Complete, waive, reopen or remove a record", m.step),
		core.Post("/cases/{id}/conclusion", "case.edit", "Record the professional conclusion", m.conclude),
		core.Post("/cases/{id}/close", "case.edit", "Close a case", func(c *core.C, _ core.None) (Case, error) {
			k, _, err := editable(c, c.ID("id"), "")
			if err != nil {
				return k, err
			}
			if open, err := c.Exists(`escalations WHERE case_id=$1 AND state<>'RESOLVED'`, k.ID); err != nil || open {
				return k, errors.Join(err, core.Refuse("DANGER_OPEN", "A safety finding is not resolved."))
			}
			return core.Transition[Case](c, "cases", k.Base, "CLOSED", nil)
		}),
		core.Post("/cases/{id}/reopen", "case.edit", "Reopen a case", func(c *core.C, _ core.None) (Case, error) {
			k, v, err := open(c, c.ID("id"), true)
			if err == nil {
				_, err = engagements.Active(c, v.ID, false)
			}
			if err != nil {
				return k, err
			}
			return core.Transition[Case](c, "cases", k.Base, "OPEN", nil)
		}),
		core.Get("/case-templates", "case.view", "Checklists and methods", func(c *core.C) (core.Page[Template], error) {
			return core.List[Template](c, "case_templates", "(workspace_id IS NULL OR workspace_id=$1) AND ($2='' OR kind=$2) AND state='PUBLISHED'", c.P.Workspace, c.Query("kind"))
		}, core.Q("kind", "Only this kind."), core.Paging()),
		core.Post("/case-templates", "engagement.manage", "Publish a checklist or method; the previous revision retires", m.template, core.Status(201)),
		core.Get("/escalations", "case.view", "Safety warnings of my mandates", func(c *core.C) (core.Page[Escalation], error) {
			return core.List[Escalation](c, "escalations", `workspace_id=$1 AND ($2 OR EXISTS(SELECT 1 FROM mandate_members k WHERE k.mandate_id=escalations.mandate_id AND k.account_id=$3 AND k.active))`, c.P.Workspace, c.P.Can("engagement.view_all"), c.P.Account)
		}, core.Paging()),
		core.Post("/escalations/{id}/resolve", "case.edit", "Resolve a safety warning with evidence", m.resolveDanger),
		core.Get("/mandates/{id}/approvals", "case.view", "What the client was asked to approve", func(c *core.C) (core.Page[Approval], error) {
			if _, err := engagements.Working(c, c.ID("id"), false); err != nil {
				return core.Page[Approval]{}, err
			}
			return core.List[Approval](c, "approvals", "mandate_id=$1", c.ID("id"))
		}, core.Paging()),
	)
	for _, k := range []string{"LEGAL", "TITLE", "SURVEY", "VALUATION", "INSPECTION", "COST", "MONITORING", "ASSESSMENT", "DESIGN", "PLANNING", "PROJECT"} {
		d := disciplines[k]
		common = append(common, core.Tagged(d.tag, d.routes(m)...)...)
	}
	common = append(common, core.Tagged("Specialist cases", shared(m)...)...)
	client := slices.Concat(
		engagements.Reads("/mandates/{id}/approvals", "What I am asked to approve", func(c *core.C, p engagements.Party) (core.Page[Approval], error) {
			v, err := engagements.ForParty(c, p, c.ID("id"), false)
			if err != nil {
				return core.Page[Approval]{}, err
			}
			return core.List[Approval](c, "approvals", "mandate_id=$1", v.ID)
		}, core.Paging()),
		engagements.Both("/approvals/{id}/decide", "Approve or decline one exact request; this does not authorise a payment", m.decide),
		engagements.Reads("/mandates/{id}/escalations", "Safety warnings about my property", func(c *core.C, p engagements.Party) (core.Page[Escalation], error) {
			v, err := engagements.ForParty(c, p, c.ID("id"), false)
			if err != nil {
				return core.Page[Escalation]{}, err
			}
			return core.List[Escalation](c, "escalations", "mandate_id=$1", v.ID)
		}, core.Paging()),
		engagements.Both("/escalations/{id}/acknowledge", "Confirm that I read a safety warning", func(c *core.C, p engagements.Party, _ core.None) (Escalation, error) {
			x, err := core.One[Escalation](c, "escalation", `escalations WHERE id=$1 FOR UPDATE`, c.ID("id"))
			if err != nil {
				return x, err
			}
			if _, err = engagements.ForParty(c, p, x.MandateID, false); err != nil {
				return Escalation{}, core.Missing("escalation")
			}
			return m.acknowledge(c, x, p.Name())
		}),
	)
	return append(common, core.Tagged("Clients of professionals", client...)...)
}

// Past is an earlier version.
type Past struct {
	Version   int64           `json:"version"`
	State     string          `json:"state"`
	Data      json.RawMessage `json:"data"`
	ChangedAt time.Time       `json:"changed_at"`
}

// History lists versions, oldest first.
type History struct {
	Items []Past `json:"items"`
}
