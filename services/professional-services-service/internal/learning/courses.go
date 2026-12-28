// Package learning runs training, CPD records, mentorship and the portfolio
// of real assignments. Its certificates say that somebody took part in
// training. They are not licences: no eligibility check reads this package.
package learning

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/credentials"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/engagements"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/finance"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/reports"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/workspaces"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

// Service is the code of a mandate that only carries the fee of a course. It
// is not in the catalogue, so nobody can quote or sign professional work on it.
const Service = "TRAINING"

// hold is how long an unpaid place stays reserved.
const hold = 24 * time.Hour

// CertificateChanged lets other services withdraw what they show.
var CertificateChanged = core.Event("professional.certificate.changed.v1", "certificate", map[string]any{"certificate_id": core.UUID, "account_id": core.UUID, "workspace_id": core.UUID, "kind": core.Str, "state": core.Str, "badge": core.Bool})

func init() {
	core.Machine("cpd_rules", "ACTIVE>RETIRED")
	core.Machine("courses", "DRAFT>PUBLISHED,DRAFT>CANCELLED,PUBLISHED>CLOSED,PUBLISHED>CANCELLED")
	core.Machine("enrolments", "WAITLISTED>PAYMENT_DUE,WAITLISTED>ENROLLED,WAITLISTED>CANCELLED,PAYMENT_DUE>ENROLLED,PAYMENT_DUE>EXPIRED,PAYMENT_DUE>CANCELLED,ENROLLED>COMPLETED,ENROLLED>NOT_COMPLETED,NOT_COMPLETED>COMPLETED,ENROLLED>CANCELLED")
	core.Machine("certificates", "VALID>SUPERSEDED,VALID>REVOKED")
	core.Machine("cpd_plans", "ACTIVE>ENDED")
	core.Machine("cpd_entries", "CLAIMED>VERIFIED,CLAIMED>REJECTED,VERIFIED>REVOKED")
	core.Machine("mentorships", "PROPOSED>ACTIVE,PROPOSED>DECLINED,ACTIVE>ENDED")
	core.Machine("portfolio_items", "REQUESTED>PERMITTED,REQUESTED>REFUSED,REQUESTED>WITHDRAWN,PERMITTED>WITHDRAWN")
}

// Module runs learning.
type Module struct {
	Engagements *engagements.Module
	Finance     *finance.Module
	Signer      *reports.Signer
}

// Personal is the common part of records that belong to a person and not to
// a workspace.
type Personal struct {
	ID        ids.ID    `json:"id"`
	Version   int64     `json:"version"`
	State     string    `json:"state"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (p Personal) base() core.Base { return core.Base{ID: p.ID, Version: p.Version, State: p.State} }

func fresh(c *core.C, state string) Personal {
	b := c.New(state)
	return Personal{ID: b.ID, Version: b.Version, State: b.State, CreatedAt: b.CreatedAt, UpdatedAt: b.UpdatedAt}
}

// Course is one run of a course, workshop or community event.
type Course struct {
	core.Base
	Kind                string     `json:"kind"`
	Title               string     `json:"title"`
	Summary             string     `json:"summary"`
	TrainerID           ids.ID     `json:"trainer_id"`
	Service             string     `json:"service"`
	Region              string     `json:"region"`
	Language            string     `json:"language"`
	Mode                string     `json:"mode"`
	Place               string     `json:"place"`
	Accessibility       string     `json:"accessibility"`
	Timezone            string     `json:"timezone"`
	Materials           []ids.ID   `json:"materials"`
	Capacity            int        `json:"capacity"`
	SeatsTaken          int        `json:"seats_taken"`
	PriceMinor          int64      `json:"price_minor"`
	Currency            string     `json:"currency"`
	RefundDays          int        `json:"refund_days"`
	MinAttendance       int        `json:"min_attendance"`
	PassScore           *int       `json:"pass_score"`
	CPDRuleID           *ids.ID    `json:"cpd_rule_id"`
	CreditTenths        int        `json:"credit_tenths"`
	AccreditationMedia  *ids.ID    `json:"accreditation_media"`
	Accreditation       string     `json:"accreditation"`
	AccreditationBy     string     `json:"accreditation_by"`
	AccreditationReason string     `json:"accreditation_reason"`
	StartsAt            *time.Time `json:"starts_at"`
	EndsAt              *time.Time `json:"ends_at"`
	Digest              string     `json:"digest"`
	PublishedBy         *ids.ID    `json:"published_by"`
	PublishedAt         *time.Time `json:"published_at"`
	Reason              string     `json:"reason"`
}

// Session is one meeting of a course.
type Session struct {
	ID       ids.ID    `json:"id"`
	CourseID ids.ID    `json:"course_id"`
	Title    string    `json:"title"`
	StartsAt time.Time `json:"starts_at"`
	EndsAt   time.Time `json:"ends_at"`
}

// CourseDetail is a course with its schedule.
type CourseDetail struct {
	Course
	Provider  string    `json:"provider"`
	Trainer   string    `json:"trainer"`
	SeatsLeft int       `json:"seats_left"`
	Sessions  []Session `json:"sessions"`
	Notice    string    `json:"notice"`
}

const notice = "Completing training is not a licence and gives no right to do or sign regulated work."

// SessionInput is one meeting.
type SessionInput struct {
	Title    string    `json:"title" schema:"required,min=2,max=200"`
	StartsAt time.Time `json:"starts_at" schema:"required"`
	EndsAt   time.Time `json:"ends_at" schema:"required"`
}

// CourseInput describes a course before it is published.
type CourseInput struct {
	Kind               string         `json:"kind" schema:"required,enum=COURSE|WORKSHOP|EVENT"`
	Title              string         `json:"title" schema:"required,min=5,max=200"`
	Summary            string         `json:"summary" schema:"required,min=20,max=5000"`
	TrainerID          ids.ID         `json:"trainer_id" schema:"required"`
	Service            string         `json:"service" schema:"format=code"`
	Region             string         `json:"region" schema:"required,format=region"`
	Language           string         `json:"language" schema:"required,format=language"`
	Mode               string         `json:"mode" schema:"required,enum=ONLINE|IN_PERSON|HYBRID"`
	Place              string         `json:"place" schema:"max=500"`
	Accessibility      string         `json:"accessibility" schema:"required,min=5,max=1000"`
	Timezone           string         `json:"timezone" schema:"required,format=timezone"`
	Materials          []ids.ID       `json:"materials" schema:"items=50"`
	Capacity           int            `json:"capacity" schema:"required,min=1,max=10000"`
	PriceMinor         int64          `json:"price_minor" schema:"min=0"`
	Currency           string         `json:"currency" schema:"required,format=currency"`
	RefundDays         int            `json:"refund_days" schema:"min=0,max=90"`
	MinAttendance      int            `json:"min_attendance" schema:"required,min=1,max=100"`
	PassScore          *int           `json:"pass_score" schema:"min=1,max=100"`
	CPDRuleID          *ids.ID        `json:"cpd_rule_id"`
	CreditTenths       int            `json:"credit_tenths" schema:"min=0,max=10000"`
	AccreditationMedia *ids.ID        `json:"accreditation_media"`
	Sessions           []SessionInput `json:"sessions" schema:"items=100"`
	Version            int64          `json:"version" schema:"min=0"`
}

// files checks that every attached file is the caller's own and clean.
func (m *Module) files(c *core.C, in CourseInput) (core.None, error) {
	list := slices.Clone(in.Materials)
	if in.AccreditationMedia != nil {
		list = append(list, *in.AccreditationMedia)
	}
	for _, id := range list {
		if _, err := c.File(id, platform.DomainProfessionalServices, c.P.Account); err != nil {
			// Files that another member attached before stay on the course.
			kept, e := c.Exists(`courses WHERE workspace_id=$1 AND ($2=ANY(materials) OR accreditation_media=$2)`, c.P.Workspace, id)
			if e != nil || !kept {
				return core.None{}, errors.Join(e, err)
			}
		}
	}
	return core.None{}, nil
}

func (m *Module) course(c *core.C, in CourseInput, b core.Base) (Course, error) {
	x := Course{Base: b, Kind: in.Kind, Title: in.Title, Summary: in.Summary, TrainerID: in.TrainerID, Service: in.Service, Region: in.Region, Language: in.Language, Mode: in.Mode, Place: in.Place, Accessibility: in.Accessibility, Timezone: in.Timezone, Materials: in.Materials, Capacity: in.Capacity,
		PriceMinor: in.PriceMinor, Currency: in.Currency, RefundDays: in.RefundDays, MinAttendance: in.MinAttendance, PassScore: in.PassScore, CPDRuleID: in.CPDRuleID, CreditTenths: in.CreditTenths, AccreditationMedia: in.AccreditationMedia, Accreditation: "NONE"}
	if x.Materials == nil {
		x.Materials = []ids.ID{}
	}
	if (in.CPDRuleID == nil) != (in.CreditTenths == 0) || in.CPDRuleID != nil && in.AccreditationMedia == nil {
		return x, core.Bad("ACCREDITATION_INCOMPLETE", "CPD credit needs a published rule, an amount and the approval document of the body.")
	}
	if in.CPDRuleID != nil {
		if ok, err := c.Exists(`cpd_rules WHERE id=$1 AND state='ACTIVE'`, *in.CPDRuleID); err != nil || !ok {
			return x, errors.Join(err, core.Missing("CPD rule"))
		}
		x.Accreditation = "PENDING"
	}
	if ok, err := c.Exists(`workspace_memberships WHERE workspace_id=$1 AND account_id=$2 AND state='ACTIVE'`, c.P.Workspace, in.TrainerID); err != nil || !ok {
		return x, errors.Join(err, core.Bad("TRAINER_NOT_A_MEMBER", "The trainer must be an active member of this workspace."))
	}
	for _, s := range in.Sessions {
		if !s.EndsAt.After(s.StartsAt) || s.EndsAt.Sub(s.StartsAt) > 24*time.Hour {
			return x, core.Bad("INVALID_SESSION", "A session ends after it starts, within a day.")
		}
		if x.StartsAt == nil || s.StartsAt.Before(*x.StartsAt) {
			x.StartsAt = &s.StartsAt
		}
		if x.EndsAt == nil || s.EndsAt.After(*x.EndsAt) {
			x.EndsAt = &s.EndsAt
		}
	}
	return x, nil
}

func schedule(c *core.C, id ids.ID, in CourseInput) error {
	if _, err := c.Exec(`DELETE FROM course_sessions WHERE course_id=$1`, id); err != nil {
		return err
	}
	for _, s := range in.Sessions {
		if _, err := core.Insert(c, "course_sessions", Session{ids.New(), id, s.Title, s.StartsAt, s.EndsAt}); err != nil {
			return err
		}
	}
	return nil
}

func (m *Module) create(c *core.C, in CourseInput, _ core.None) (CourseDetail, error) {
	x, err := m.course(c, in, c.New("DRAFT"))
	if err != nil {
		return CourseDetail{}, err
	}
	if x, err = core.Insert(c, "courses", x); err != nil {
		return CourseDetail{}, err
	}
	if err = schedule(c, x.ID, in); err != nil {
		return CourseDetail{}, err
	}
	c.Audit("course.drafted", "course", x.ID, nil)
	return detail(c, x)
}

func (m *Module) change(c *core.C, in CourseInput, _ core.None) (CourseDetail, error) {
	old, err := core.Lock[Course](c, "courses", "course", c.ID("id"))
	if err != nil {
		return CourseDetail{}, err
	}
	if old.State != "DRAFT" {
		return CourseDetail{}, core.Refuse("COURSE_PUBLISHED", "Learners joined on the published terms. Publish a new run instead.")
	}
	x, err := m.course(c, in, old.Base)
	if err != nil {
		return CourseDetail{}, err
	}
	if x, err = core.Update[Course](c, "courses", old.ID, in.Version, core.Set{"kind": x.Kind, "title": x.Title, "summary": x.Summary, "trainer_id": x.TrainerID, "service": x.Service, "region": x.Region, "language": x.Language, "mode": x.Mode, "place": x.Place, "accessibility": x.Accessibility, "timezone": x.Timezone, "materials": x.Materials, "capacity": x.Capacity, "price_minor": x.PriceMinor,
		"currency": x.Currency, "refund_days": x.RefundDays, "min_attendance": x.MinAttendance, "pass_score": x.PassScore, "cpd_rule_id": x.CPDRuleID, "credit_tenths": x.CreditTenths, "accreditation_media": x.AccreditationMedia, "accreditation": x.Accreditation, "accreditation_by": "", "accreditation_reason": "", "starts_at": x.StartsAt, "ends_at": x.EndsAt}); err != nil {
		return CourseDetail{}, err
	}
	if err = schedule(c, x.ID, in); err != nil {
		return CourseDetail{}, err
	}
	return detail(c, x)
}

func detail(c *core.C, x Course) (CourseDetail, error) {
	d := CourseDetail{Course: x, SeatsLeft: x.Capacity - x.SeatsTaken, Notice: notice}
	if _, err := c.Scan([]any{&d.Provider, &d.Trainer}, `SELECT w.name,a.display_name FROM workspaces w,domain_accounts a WHERE w.id=$1 AND a.id=$2`, x.WorkspaceID, x.TrainerID); err != nil {
		return d, err
	}
	var err error
	d.Sessions, err = core.All[Session](c, `course_sessions WHERE course_id=$1 ORDER BY starts_at,id`, x.ID)
	return d, err
}

// qualified applies the trainer rules: a verified firm, a trainer who is
// allowed to do the work that is taught, or for a general topic a trainer
// with a current verified qualification.
func qualified(c *core.C, x Course) error {
	if err := workspaces.Verified(c); err != nil {
		return err
	}
	if x.Service != "" {
		e, err := credentials.Eligible(c, x.TrainerID, x.Service, x.Region, false)
		return errors.Join(err, e.Err())
	}
	ok, err := c.Exists(`credentials WHERE account_id=$1 AND state='VERIFIED' AND (expires_at IS NULL OR expires_at>$2)`, x.TrainerID, c.Now())
	if err == nil && !ok {
		err = core.Denied("TRAINER_NOT_ELIGIBLE", "The trainer needs a current verified qualification.")
	}
	return err
}

func digest(v any) string {
	raw, _ := json.Marshal(v) // plain values always encode
	return security.SHA256Hex(raw)
}

func (m *Module) publish(c *core.C, in engagements.Confirm) (CourseDetail, error) {
	x, err := core.Lock[Course](c, "courses", "course", c.ID("id"))
	if err != nil {
		return CourseDetail{}, err
	}
	if err = core.Expect(x.Version, in.Version); err != nil {
		return CourseDetail{}, err
	}
	if x.StartsAt == nil || !x.StartsAt.After(c.Now()) {
		return CourseDetail{}, core.Refuse("SCHEDULE_REQUIRED", "Give the course at least one session, in the future.")
	}
	if x.Mode != "ONLINE" && strings.TrimSpace(x.Place) == "" {
		return CourseDetail{}, core.Refuse("PLACE_REQUIRED", "Say where people meet.")
	}
	if err = qualified(c, x); err != nil {
		return CourseDetail{}, err
	}
	if x.PriceMinor > 0 {
		ok, err := c.Exists(`payees WHERE workspace_id=$1 AND currency=$2 AND state IN ('VERIFIED','PAYOUT_READY')`, x.WorkspaceID, x.Currency)
		if err != nil || !ok {
			return CourseDetail{}, errors.Join(err, core.Refuse("PAYEE_REQUIRED", "Set up where earnings go before you sell places."))
		}
	}
	d, err := detail(c, x)
	if err != nil {
		return d, err
	}
	sum := digest(map[string]any{"course": x.ID, "title": x.Title, "trainer": x.TrainerID, "sessions": d.Sessions, "price_minor": x.PriceMinor, "currency": x.Currency, "refund_days": x.RefundDays, "min_attendance": x.MinAttendance, "pass_score": x.PassScore, "cpd_rule_id": x.CPDRuleID, "credit_tenths": x.CreditTenths})
	if x, err = core.Transition[Course](c, "courses", x.Base, "PUBLISHED", core.Set{"digest": sum, "published_by": c.P.Account, "published_at": c.Now()}); err != nil {
		return d, err
	}
	c.Audit("course.published", "course", x.ID, map[string]any{"digest": sum, "price_minor": x.PriceMinor, "currency": x.Currency})
	return detail(c, x)
}

// EndCourse closes or cancels a course.
type EndCourse struct {
	Outcome string `json:"outcome" schema:"required,enum=CLOSED|CANCELLED"`
	Reason  string `json:"reason" schema:"required,min=5,max=1000"`
}

func (m *Module) end(c *core.C, in EndCourse) (CourseDetail, error) {
	x, err := core.Lock[Course](c, "courses", "course", c.ID("id"))
	if err != nil {
		return CourseDetail{}, err
	}
	if in.Outcome == "CLOSED" && x.State == "PUBLISHED" {
		if x.EndsAt.After(c.Now()) {
			return CourseDetail{}, core.Refuse("COURSE_NOT_OVER", "A course closes after its last session. Cancel it instead.")
		}
		if open, err := c.Exists(`enrolments WHERE course_id=$1 AND state='ENROLLED'`, x.ID); err != nil || open {
			return CourseDetail{}, errors.Join(err, core.Refuse("RESULTS_MISSING", "Record a result for every learner first."))
		}
	}
	if x, err = core.Transition[Course](c, "courses", x.Base, in.Outcome, core.Set{"reason": in.Reason}); err != nil {
		return CourseDetail{}, err
	}
	states := []string{"WAITLISTED", "PAYMENT_DUE"}
	if in.Outcome == "CANCELLED" {
		states = append(states, "ENROLLED")
	}
	list, err := core.All[Enrolment](c, `enrolments WHERE course_id=$1 AND state=ANY($2) ORDER BY id FOR UPDATE`, x.ID, states)
	if err != nil {
		return CourseDetail{}, err
	}
	for _, e := range list {
		if e, err = m.leave(c, e, "The course was "+strings.ToLower(in.Outcome)+": "+in.Reason, true); err != nil {
			return CourseDetail{}, err
		}
		if err = c.Notify(core.Notice{Kind: "LEARNING", Account: e.AccountID, Title: "Your place on a course ended", Message: "Open the app for details and any refund.", LinkType: "enrolment", Link: e.ID, Dedupe: "course-end:" + e.ID.String(), Urgent: true}); err != nil {
			return CourseDetail{}, err
		}
	}
	c.Audit("course."+strings.ToLower(in.Outcome), "course", x.ID, map[string]any{"reason": in.Reason, "learners": len(list)})
	x, err = core.One[Course](c, "course", `courses WHERE id=$1`, x.ID)
	return CourseDetail{Course: x, Notice: notice, Sessions: []Session{}}, err
}

// Catalogue lists open courses for everybody.
func catalogue(c *core.C) (core.Page[CourseDetail], error) {
	p, err := core.List[Course](c, "courses", `state='PUBLISHED' AND starts_at>$1 AND ($2='' OR kind=$2) AND ($3='' OR service=$3) AND ($4='' OR region=$4 OR region LIKE $4||'-%')`, c.Now(), c.Query("kind"), c.Query("service"), c.Query("region"))
	out := core.Page[CourseDetail]{Items: []CourseDetail{}, NextCursor: p.NextCursor}
	for _, x := range p.Items {
		d, e := detail(c, x)
		if e != nil {
			return out, e
		}
		out.Items = append(out.Items, public(d))
	}
	return out, err
}

// public leaves out what only the provider and learners may see.
func public(d CourseDetail) CourseDetail {
	d.Materials, d.AccreditationMedia, d.PublishedBy, d.AccreditationReason, d.AccreditationBy = []ids.ID{}, nil, nil, "", ""
	return d
}

func open(c *core.C) (CourseDetail, error) {
	x, err := core.One[Course](c, "course", `courses WHERE id=$1 AND state IN ('PUBLISHED','CLOSED')`, c.ID("id"))
	if err != nil {
		return CourseDetail{}, err
	}
	d, err := detail(c, x)
	return public(d), err
}

// Accredited is an administrator's decision about claimed CPD credit.
type Accredited struct {
	Version           int64  `json:"version" schema:"required,min=1"`
	Approve           *bool  `json:"approve" schema:"required"`
	Reason            string `json:"reason" schema:"required,min=10,max=1000"`
	DecisionReference string `json:"decision_reference" schema:"required,min=3,max=200"`
}

func accredit(c *core.C, in Accredited) (Course, error) {
	x, err := core.One[Course](c, "course", `courses WHERE id=$1 AND accreditation<>'NONE' FOR UPDATE`, c.ID("id"))
	if err != nil {
		return x, err
	}
	if x.State == "CANCELLED" {
		return x, core.Refuse("COURSE_CANCELLED", "This course was cancelled.")
	}
	to := "REJECTED"
	if *in.Approve {
		to = "APPROVED"
	}
	if x, err = core.Update[Course](c, "courses", x.ID, in.Version, core.Set{"accreditation": to, "accreditation_by": "admin:" + c.P.Delegated.ActorID.String(), "accreditation_reason": in.Reason}); err != nil {
		return x, err
	}
	c.Audit("course.accreditation_"+strings.ToLower(to), "course", x.ID, map[string]any{"reference": in.DecisionReference, "reason": in.Reason})
	return x, c.Notify(core.Notice{Kind: "LEARNING", Account: x.TrainerID, Workspace: x.WorkspaceID, Title: "The CPD credit of a course was decided", Message: "Open the course for details.", LinkType: "course", Link: x.ID, Dedupe: "accreditation:" + x.ID.String() + ":" + to})
}
