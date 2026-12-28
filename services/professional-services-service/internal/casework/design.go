package casework

import (
	"errors"
	"math/big"
	"slices"
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/engagements"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// DesignData is the brief.
type DesignData struct {
	Brief        string   `json:"brief" schema:"required,min=10,max=5000"`
	Spaces       []string `json:"spaces" schema:"max=300,items=200"`
	BudgetMinor  int64    `json:"budget_minor" schema:"min=0"`
	Currency     string   `json:"currency" schema:"format=currency"`
	Constraints  string   `json:"constraints" schema:"max=3000"`
	Standards    []string `json:"standards" schema:"max=300,items=50"` // as the professional states them
	Deliverables []string `json:"deliverables" schema:"required,max=300,items=100"`
}

// Drawing is one revision in the register. An approved revision is final.
type Drawing struct {
	Number     string `json:"number" schema:"required,min=1,max=60"`
	Revision   string `json:"revision" schema:"required,min=1,max=10"`
	Title      string `json:"title" schema:"required,min=3,max=200"`
	Discipline string `json:"discipline" schema:"required,enum=ARCHITECTURE|STRUCTURE|CIVIL|MECHANICAL|ELECTRICAL|PLUMBING|GEOTECHNICAL|INTERIOR|LANDSCAPE"`
	Kind       string `json:"kind" schema:"required,enum=DRAWING|MODEL|SPECIFICATION|SCHEDULE"`
	Format     string `json:"format" schema:"required,enum=PDF|IMAGE|DWG|DXF|IFC"`
	Scale      string `json:"scale" schema:"max=30"`
	Release    string `json:"release" schema:"required,enum=ISSUED_FOR_REVIEW|ISSUED_FOR_CONSTRUCTION|AS_BUILT"`
	ChangeNote string `json:"change_note" schema:"max=2000"`
}

// Calculation is one engineering check with its inputs. The service repeats
// the arithmetic of demand against capacity; it certifies no design.
type Calculation struct {
	Reference   string   `json:"reference" schema:"required,min=1,max=60"`
	Element     string   `json:"element" schema:"required,min=2,max=200"`
	Method      string   `json:"method" schema:"required,min=3,max=300"`
	MethodV     string   `json:"method_version" schema:"required,min=1,max=60"`
	Assumptions []string `json:"assumptions" schema:"required,max=500,items=50"`
	Demand      string   `json:"demand" schema:"required,format=decimal"`
	Capacity    string   `json:"capacity" schema:"required,format=decimal"`
	Unit        string   `json:"unit" schema:"required,min=1,max=30"`
	DrawingID   ids.ID   `json:"drawing_id" schema:"required"`
	Software    string   `json:"software" schema:"max=200"`
}

// Markup is a remark on one exact drawing revision.
type Markup struct {
	DrawingID ids.ID `json:"drawing_id" schema:"required"`
	Kind      string `json:"kind" schema:"required,enum=COMMENT|RFI|CLASH|SUBMITTAL"`
	Sheet     string `json:"sheet" schema:"max=60"`
	X         string `json:"x" schema:"format=decimal"`
	Y         string `json:"y" schema:"format=decimal"`
	Text      string `json:"text" schema:"required,min=3,max=3000"`
	Severity  string `json:"severity" schema:"required,enum=LOW|MEDIUM|HIGH|CRITICAL"`
	For       string `json:"for_discipline" schema:"max=60"`
}

// Decision approves a drawing or calculation.
type Decision struct {
	Version int64  `json:"version" schema:"required,min=1"`
	Notes   string `json:"notes" schema:"required,min=3,max=2000"`
}

func init() {
	onDrawing := func(c *core.C, k Case, id ids.ID) error {
		e, err := core.One[Entry](c, "drawing", `case_entries WHERE id=$1 AND kind='DRAWING' AND mandate_id=$2`, id, k.MandateID)
		if err != nil {
			return err
		}
		if e.State == "SUPERSEDED" || e.State == "REMOVED" {
			return core.Refuse("DRAWING_SUPERSEDED", "This revision was replaced. Use the current one.")
		}
		return nil
	}
	register(discipline{kind: "DESIGN", tag: "Architecture and engineering", reports: []string{"DESIGN_RELEASE", "CALCULATION_PACKAGE", "GENERAL_REPORT"}, assess: assessDesign, routes: func(m *Module) []core.Route {
		m.on("DRAWING", func(c *core.C, a Approval) error {
			e, err := core.One[Entry](c, "drawing", `case_entries WHERE id=$1 FOR UPDATE`, a.SubjectID)
			if err != nil {
				return err
			}
			if a.State == "APPROVED" && e.State != "APPROVED" {
				return core.Refuse("DRAWING_SUPERSEDED", "This revision was replaced. Decide on the current one.")
			}
			return nil
		})
		return slices.Concat(
			header[DesignData]("DESIGN", "design", nil),
			kindOf[Drawing]{kase: "DESIGN", path: "drawings", kind: "DRAWING", summary: "a drawing or model revision", proof: true, proven: inFormat, check: func(c *core.C, k Case, v *Drawing) error {
				dup, err := c.Exists(`case_entries WHERE mandate_id=$1 AND kind='DRAWING' AND data->>'number'=$2 AND data->>'revision'=$3 AND state<>'REMOVED' AND id IS DISTINCT FROM $4`, k.MandateID, v.Number, v.Revision, c.ID("entry_id"))
				if err != nil {
					return err
				}
				if dup {
					return core.Refuse("REVISION_EXISTS", "Revision "+v.Revision+" of "+v.Number+" exists. A change needs a new revision.")
				}
				later, err := c.Exists(`case_entries WHERE mandate_id=$1 AND kind='DRAWING' AND data->>'number'=$2 AND state='APPROVED'`, k.MandateID, v.Number)
				if err == nil && later && v.ChangeNote == "" {
					err = core.Bad("CHANGE_NOTE_REQUIRED", "Say what changed since the approved revision.")
				}
				return err
			}}.routes(m),
			kindOf[Calculation]{kase: "DESIGN", path: "calculations", kind: "CALCULATION", summary: "an engineering calculation", proof: true, check: func(c *core.C, k Case, v *Calculation) error {
				if x, err := core.Rat(v.Capacity); err != nil || x.Sign() <= 0 {
					return core.Bad("INVALID_CAPACITY", "The capacity must be above zero.")
				}
				return onDrawing(c, k, v.DrawingID)
			}}.routes(m),
			kindOf[Markup]{kase: "DESIGN", path: "markups", kind: "MARKUP", summary: "a remark, question or clash on a drawing", severity: func(v Markup) string { return v.Severity }, check: func(c *core.C, k Case, v *Markup) error { return onDrawing(c, k, v.DrawingID) }}.routes(m),
			[]core.Route{
				core.Post("/cases/{id}/records/{entry_id}/approve", "case.edit", "Approve a drawing or calculation of a colleague; an approved drawing replaces its earlier revision", m.release),
				core.Post("/cases/{id}/records/{entry_id}/submit", "case.edit", "Ask the client to approve one exact drawing revision", func(c *core.C, _ core.None) (Approval, error) {
					k, man, err := editable(c, c.ID("id"), "DESIGN")
					if err != nil {
						return Approval{}, err
					}
					e, err := core.One[Entry](c, "drawing", `case_entries WHERE id=$1 AND case_id=$2 AND kind='DRAWING' FOR UPDATE`, c.ID("entry_id"), k.ID)
					if err != nil {
						return Approval{}, err
					}
					if e.State != "APPROVED" {
						return Approval{}, core.Refuse("DRAWING_NOT_APPROVED", "The design team must approve the drawing first.")
					}
					d := into[Drawing](e.Data)
					files := []string{}
					for _, id := range e.EvidenceIDs {
						var sha string
						if ok, err := c.Scan([]any{&sha}, `SELECT sha256 FROM evidence_items WHERE id=$1`, id); err != nil || !ok {
							return Approval{}, errors.Join(err, core.Missing("evidence"))
						}
						files = append(files, sha)
					}
					return Ask(c, man, "DRAWING", e.ID, d.Number+" revision "+d.Revision+": "+d.Title, map[string]any{"version": e.Version, "drawing": d, "files": files}, 0, "")
				}),
			},
		)
	}})
	stepRules["DRAWING"] = func(_ *core.C, _ Case, _ Entry, in Step) error {
		if in.State != "REMOVED" {
			return core.Bad("INVALID_STATE", "Use approve, or add a new revision.")
		}
		return nil
	}
	stepRules["CALCULATION"] = func(_ *core.C, k Case, _ Entry, in Step) error {
		if k.Kind == "DESIGN" && in.State != "REMOVED" {
			return core.Bad("INVALID_STATE", "A second engineer approves a calculation.")
		}
		return nil
	}
	register(discipline{kind: "PLANNING", tag: "Planning and permits", reports: []string{"PLANNING_REPORT", "GENERAL_REPORT"}, assess: assessPlanning, routes: func(m *Module) []core.Route {
		return slices.Concat(
			header("PLANNING", "planning", func(_ *core.C, v engagements.Mandate, d *PlanningData) error {
				if !strings.HasPrefix(d.Jurisdiction, v.Jurisdiction) && !strings.HasPrefix(v.Jurisdiction, d.Jurisdiction) {
					return core.Bad("WRONG_JURISDICTION", "The mandate is for %s.", v.Jurisdiction)
				}
				return nil
			}),
			kindOf[Submission]{kase: "PLANNING", path: "submissions", kind: "SUBMISSION", summary: "a submission or query with its receipt", proof: true, check: func(c *core.C, k Case, v *Submission) error {
				if err := drawing(c, k, v.DrawingID); err != nil {
					return err
				}
				return past(c, v.OnDate)
			}}.routes(m),
			kindOf[Permit]{kase: "PLANNING", path: "permits", kind: "PERMIT", summary: "the authority's decision", check: func(c *core.C, k Case, v *Permit) error {
				if v.Status == "GRANTED" && (v.Reference == "" || v.IssuedOn == "") {
					return core.Bad("OFFICIAL_EVIDENCE_REQUIRED", "A granted permit needs its official number, date and document.")
				}
				if v.ExpiresOn != "" && v.ExpiresOn <= v.IssuedOn {
					return core.Bad("INVALID_DATES", "The permit expires before it starts.")
				}
				if err := drawing(c, k, v.DrawingID); err != nil {
					return err
				}
				return past(c, v.IssuedOn)
			}, added: func(_ *core.C, _ *Module, _ Case, e Entry, v Permit) error {
				if v.Status == "GRANTED" && len(e.EvidenceIDs) == 0 {
					return core.Bad("OFFICIAL_EVIDENCE_REQUIRED", "Attach the permit that the authority issued.")
				}
				return nil
			}}.routes(m),
			kindOf[PermitCondition]{kase: "PLANNING", path: "permit-conditions", kind: "PERMIT_CONDITION", summary: "a condition of a permit"}.routes(m),
		)
	}})
	stepRules["PERMIT_CONDITION"] = func(_ *core.C, _ Case, _ Entry, in Step) error {
		if in.State == "WAIVED" {
			return core.Denied("NOT_WAIVABLE", "Only the authority can lift a condition.")
		}
		if in.State == "DONE" && len(in.EvidenceIDs) == 0 {
			return core.Bad("EVIDENCE_REQUIRED", "Attach the proof that the condition is met.")
		}
		return nil
	}
}

// release approves a colleague's work.
func (m *Module) release(c *core.C, in Decision) (Entry, error) {
	k, v, err := editable(c, c.ID("id"), "DESIGN")
	if err != nil {
		return Entry{}, err
	}
	e, err := core.One[Entry](c, "record", `case_entries WHERE id=$1 AND case_id=$2 AND kind IN ('DRAWING','CALCULATION') FOR UPDATE`, c.ID("entry_id"), k.ID)
	if err != nil {
		return e, err
	}
	if err = core.Expect(e.Version, in.Version); err != nil {
		return e, err
	}
	if e.AuthorID == c.P.Account && c.P.Kind == "FIRM" {
		return e, core.Denied("SECOND_READER_REQUIRED", "A colleague must check your work.")
	}
	if e.Kind == "DRAWING" {
		if open, err := c.Exists(`case_entries WHERE case_id=$1 AND kind='MARKUP' AND state='OPEN' AND severity IN ('HIGH','CRITICAL') AND data->>'drawing_id'=$2::text`, k.ID, e.ID.String()); err != nil || open {
			if err != nil {
				return e, err
			}
			return e, core.Refuse("REVIEW_OPEN", "An important remark on this drawing is open.")
		}
	} else if x := into[Calculation](e.Data); over(x) {
		return e, core.Refuse("CAPACITY_EXCEEDED", "The demand is above the capacity.")
	}
	if e, err = core.Transition[Entry](c, "case_entries", e.Base, "APPROVED", core.Set{"resolution": in.Notes, "resolved_by": c.P.Account, "resolved_at": c.Now()}); err != nil || e.Kind != "DRAWING" {
		return e, err
	}
	// The earlier revision, its calculations and its approvals stop counting.
	old, err := core.All[Entry](c, `case_entries WHERE mandate_id=$1 AND kind='DRAWING' AND state='APPROVED' AND data->>'number'=$2 AND id<>$3 FOR UPDATE`, k.MandateID, into[Drawing](e.Data).Number, e.ID)
	if err != nil {
		return e, err
	}
	for _, o := range old {
		if _, err = core.Transition[Entry](c, "case_entries", o.Base, "SUPERSEDED", core.Set{"resolution": "Replaced by revision " + into[Drawing](e.Data).Revision}); err != nil {
			return e, err
		}
		if _, err = c.Exec(`UPDATE case_entries SET state='SUPERSEDED',version=version+1,updated_at=now() WHERE mandate_id=$1 AND kind='CALCULATION' AND state IN ('OPEN','APPROVED') AND data->>'drawing_id'=$2::text`, v.ID, o.ID.String()); err != nil {
			return e, err
		}
		// An approved bill that used the old drawing needs approval again.
		if _, err = c.Exec(`UPDATE approvals SET state='STALE',version=version+1,updated_at=now() WHERE state IN ('PENDING','APPROVED') AND (subject_type='DRAWING' AND subject_id=$1 OR subject_type='BOQ' AND subject_id IN (SELECT case_id FROM case_entries WHERE kind='BOQ_LINE' AND state<>'REMOVED' AND data->>'drawing_id'=$2::text))`, o.ID, o.ID.String()); err != nil {
			return e, err
		}
		c.Audit("design.superseded", "case", k.ID, map[string]any{"drawing_id": o.ID, "replaced_by": e.ID})
	}
	c.Audit("design.approved", "case", k.ID, map[string]any{"drawing_id": e.ID})
	return e, nil
}

func over(x Calculation) bool {
	d, err1 := core.Rat(x.Demand)
	k, err2 := core.Rat(x.Capacity)
	return err1 != nil || err2 != nil || d.Cmp(k) > 0
}

func assessDesign(f File) (r Result) {
	list, meta := records[Drawing](f, "DRAWING")
	current, structural := []map[string]any{}, map[ids.ID]string{}
	for i, x := range list {
		switch meta[i].State {
		case "APPROVED":
			current = append(current, map[string]any{"id": meta[i].ID, "number": x.Number, "revision": x.Revision, "discipline": x.Discipline, "release": x.Release})
			if x.Discipline == "STRUCTURE" && x.Kind == "DRAWING" {
				structural[meta[i].ID] = x.Number
			}
		case "OPEN":
			r.missing(&meta[i].ID, "DRAWING_NOT_APPROVED", "%s revision %s is not approved.", x.Number, x.Revision)
		}
	}
	if len(current) == 0 {
		r.missing(nil, "NO_DRAWINGS", "No drawing is approved.")
	}
	calcs, meta := records[Calculation](f, "CALCULATION")
	used := []map[string]any{}
	for i, x := range calcs {
		if meta[i].State == "SUPERSEDED" {
			continue
		}
		if meta[i].State != "APPROVED" {
			r.missing(&meta[i].ID, "CALCULATION_NOT_CHECKED", "Calculation %s is not checked.", x.Reference)
		}
		if over(x) {
			r.adverse(&meta[i].ID, "CAPACITY_EXCEEDED", "%s: demand is above capacity.", x.Element)
		}
		delete(structural, x.DrawingID)
		d, _ := core.Rat(x.Demand)
		k, _ := core.Rat(x.Capacity)
		used = append(used, map[string]any{"reference": x.Reference, "element": x.Element, "utilisation": new(big.Rat).Quo(d, k).FloatString(3), "drawing_id": x.DrawingID})
	}
	for id, number := range structural {
		r.missing(&id, "CALCULATION_REQUIRED", "Structural drawing %s has no calculation.", number)
	}
	marks, meta := records[Markup](f, "MARKUP")
	for i, x := range marks {
		if meta[i].State == "OPEN" && x.Severity != "LOW" {
			r.adverse(&meta[i].ID, x.Kind+"_OPEN", "%s", x.Text)
		}
	}
	r.Computed = map[string]any{"current_drawings": current, "calculations": used, "note": "The signing professionals answer for the design. The service only repeats the arithmetic they recorded."}
	r.judge("RELEASED", "NOT_RELEASED")
	return r
}

// PlanningData names the authority and application.
type PlanningData struct {
	Jurisdiction string `json:"jurisdiction" schema:"required,format=region"`
	Authority    string `json:"authority" schema:"required,min=3,max=200"`
	Application  string `json:"application" schema:"required,enum=FEASIBILITY|DEVELOPMENT_PERMIT|BUILDING_PERMIT|CHANGE_OF_USE|DEMOLITION|RENEWAL|COMPLETION_CERTIFICATE|OTHER"`
	Applicant    string `json:"applicant" schema:"required,min=2,max=200"`
	LandUse      string `json:"land_use" schema:"required,min=2,max=200"`
	Requirements string `json:"requirements" schema:"max=3000"`
}

// Submission is one exchange with the authority.
type Submission struct {
	Kind      string    `json:"kind" schema:"required,enum=APPLICATION|QUERY|RESPONSE|FEE|INSPECTION|WITHDRAWAL"`
	Reference string    `json:"official_reference" schema:"max=200"`
	OnDate    core.Date `json:"on_date" schema:"required,format=date"`
	FeeMinor  int64     `json:"official_fee_minor" schema:"min=0"`
	Currency  string    `json:"currency" schema:"format=currency"`
	Detail    string    `json:"detail" schema:"required,min=3,max=2000"`
	DrawingID *ids.ID   `json:"drawing_id"`
}

// Permit is what the authority decided. The platform grants nothing.
type Permit struct {
	Status    string    `json:"status" schema:"required,enum=PENDING|GRANTED|REFUSED|WITHDRAWN|REVOKED|UNKNOWN"`
	Reference string    `json:"official_reference" schema:"max=200"`
	IssuedOn  core.Date `json:"issued_on" schema:"format=date"`
	ExpiresOn core.Date `json:"expires_on" schema:"format=date"`
	DrawingID *ids.ID   `json:"drawing_id"`
	Scope     string    `json:"scope" schema:"required,min=3,max=1000"`
}

// PermitCondition limits a permit.
type PermitCondition struct {
	PermitID ids.ID `json:"permit_id" schema:"required"`
	Text     string `json:"text" schema:"required,min=3,max=2000"`
	Before   string `json:"before" schema:"required,enum=START|STAGE|OCCUPATION|NONE"`
}

func assessPlanning(f File) (r Result) {
	d := into[PlanningData](f.Data)
	permits, meta := records[Permit](f, "PERMIT")
	out := map[string]any{"authority": d.Authority, "application": d.Application, "note": "Only the authority grants a permit. This file records its documents."}
	if len(permits) == 0 {
		r.missing(nil, "NO_DECISION", "Record the authority's position, even if it is unknown.")
	} else {
		i := len(permits) - 1
		p, id := permits[i], &meta[i].ID
		out["status"], out["official_reference"], out["expires_on"], out["permit_id"] = p.Status, p.Reference, p.ExpiresOn, id
		switch {
		case p.Status != "GRANTED":
			r.adverse(id, "NOT_GRANTED", "The permit is %s.", p.Status)
		case len(meta[i].EvidenceIDs) == 0:
			r.adverse(id, "NO_OFFICIAL_EVIDENCE", "The official permit is not attached.")
		case p.ExpiresOn != "" && p.ExpiresOn < f.now.Format("2006-01-02"):
			r.adverse(id, "PERMIT_EXPIRED", "The permit expired on %s.", p.ExpiresOn)
		}
		if p.DrawingID != nil && f.stale[p.DrawingID.String()] {
			r.adverse(id, "DESIGN_CHANGED", "The design changed after the permit. Check whether a new application is needed.")
		}
		conditions, meta := records[PermitCondition](f, "PERMIT_CONDITION")
		for j, x := range conditions {
			if x.PermitID == *id && meta[j].State != "DONE" && x.Before != "NONE" {
				r.adverse(&meta[j].ID, "CONDITION_OPEN", "Before %s: %s", strings.ToLower(x.Before), x.Text)
			}
		}
	}
	r.Computed = out
	r.judge("PERMITTED", "NOT_PERMITTED")
	return r
}

// formats are the content types that Media finds in a file of each format.
var formats = map[string][]string{
	"PDF": {"application/pdf"}, "IMAGE": {"image/jpeg", "image/png", "image/webp", "image/heic"},
	"DWG": {"image/vnd.dwg"}, "DXF": {"image/vnd.dxf"}, "IFC": {"application/x-step"},
}

// inFormat finds the drawing itself among the attached files.
func inFormat(c *core.C, v Drawing, evidence []ids.ID) error {
	ok, err := c.Exists(`evidence_items WHERE id=ANY($1) AND mime_type=ANY($2)`, evidence, formats[v.Format])
	if err == nil && !ok {
		err = core.Bad("DRAWING_FILE_MISSING", "Attach the file of this revision in the stated format.")
	}
	return err
}
