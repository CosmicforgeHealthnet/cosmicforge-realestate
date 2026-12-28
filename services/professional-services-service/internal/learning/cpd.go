package learning

import (
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/engagements"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// Rule is a documented CPD programme as an administrator recorded it. The
// platform counts by it; it gives no legal advice and invents no rule.
type Rule struct {
	Personal
	Code           string    `json:"code"`
	Revision       int       `json:"revision"`
	Body           string    `json:"body"`
	Profession     string    `json:"profession"`
	Region         string    `json:"region"`
	RequiredTenths int       `json:"required_tenths"`
	PeriodMonths   int       `json:"period_months"`
	Reference      string    `json:"reference"`
	EffectiveOn    time.Time `json:"effective_on"`
	PublishedBy    ids.ID    `json:"published_by"`
}

// RuleInput records a rule or its next revision.
type RuleInput struct {
	Code           string    `json:"code" schema:"required,format=code"`
	Body           string    `json:"body" schema:"required,min=3,max=200"`
	Profession     string    `json:"profession" schema:"required,format=code"`
	Region         string    `json:"region" schema:"required,format=region"`
	RequiredTenths int       `json:"required_tenths" schema:"required,min=1,max=10000"`
	PeriodMonths   int       `json:"period_months" schema:"required,min=1,max=120"`
	Reference      string    `json:"reference" schema:"required,min=5,max=1000"`
	EffectiveOn    core.Date `json:"effective_on" schema:"required"`
}

func putRule(c *core.C, in RuleInput) (Rule, error) {
	if c.P.Delegated.ActorID.IsZero() {
		return Rule{}, core.Denied("ADMIN_ACTOR_REQUIRED", "A named administrator records CPD rules.")
	}
	if _, err := c.Exec(`SELECT pg_advisory_xact_lock(hashtextextended('cpd-rule:'||$1,0))`, in.Code); err != nil {
		return Rule{}, err
	}
	var last int
	if _, err := c.Scan([]any{&last}, `SELECT coalesce(max(revision),0) FROM cpd_rules WHERE code=$1`, in.Code); err != nil {
		return Rule{}, err
	}
	if _, err := c.Exec(`UPDATE cpd_rules SET state='RETIRED',version=version+1,updated_at=now() WHERE code=$1 AND state='ACTIVE'`, in.Code); err != nil {
		return Rule{}, err
	}
	r, err := core.Insert(c, "cpd_rules", Rule{Personal: fresh(c, "ACTIVE"), Code: in.Code, Revision: last + 1, Body: in.Body, Profession: in.Profession, Region: in.Region, RequiredTenths: in.RequiredTenths, PeriodMonths: in.PeriodMonths, Reference: in.Reference, EffectiveOn: *core.Day(in.EffectiveOn), PublishedBy: c.P.Delegated.ActorID})
	if err == nil {
		c.Audit("cpd_rule.published", "cpd_rule", r.ID, map[string]any{"code": r.Code, "revision": r.Revision})
	}
	return r, err
}

// Entry is one CPD credit: from a certificate, or claimed with proof.
type Entry struct {
	Personal
	AccountID     ids.ID    `json:"account_id"`
	RuleID        ids.ID    `json:"rule_id"`
	CertificateID *ids.ID   `json:"certificate_id"`
	Title         string    `json:"title"`
	Provider      string    `json:"provider"`
	CreditTenths  int       `json:"credit_tenths"`
	DoneOn        time.Time `json:"done_on"`
	MediaID       *ids.ID   `json:"media_id"`
	MediaSHA      string    `json:"media_sha256"`
	DecidedBy     string    `json:"decided_by"`
	Reason        string    `json:"reason"`
}

// Claim is training done elsewhere. It counts only once a reviewer has
// accepted its proof.
type Claim struct {
	RuleID       ids.ID    `json:"rule_id" schema:"required"`
	Title        string    `json:"title" schema:"required,min=3,max=200"`
	Provider     string    `json:"provider" schema:"required,min=2,max=200"`
	CreditTenths int       `json:"credit_tenths" schema:"required,min=1,max=10000"`
	DoneOn       core.Date `json:"done_on" schema:"required"`
	MediaID      ids.ID    `json:"media_id" schema:"required"`
}

func claim(c *core.C, in Claim, f core.File) (Entry, error) {
	if ok, err := c.Exists(`cpd_rules WHERE id=$1`, in.RuleID); err != nil || !ok {
		return Entry{}, errors.Join(err, core.Missing("CPD rule"))
	}
	done := *core.Day(in.DoneOn)
	if done.After(c.Now()) {
		return Entry{}, core.Bad("DATE_IN_FUTURE", "Claim training after it took place.")
	}
	e, err := core.Insert(c, "cpd_entries", Entry{Personal: fresh(c, "CLAIMED"), AccountID: c.P.Account, RuleID: in.RuleID, Title: in.Title, Provider: in.Provider, CreditTenths: in.CreditTenths, DoneOn: done, MediaID: &f.ID, MediaSHA: f.SHA256})
	if err == nil {
		c.Audit("cpd.claimed", "cpd_entry", e.ID, map[string]any{"rule_id": e.RuleID, "credit_tenths": e.CreditTenths})
	}
	return e, err
}

// Ruling is a reviewer's decision about a claim.
type Ruling struct {
	Version           int64  `json:"version" schema:"required,min=1"`
	Outcome           string `json:"outcome" schema:"required,enum=VERIFIED|REJECTED|REVOKED"`
	Reason            string `json:"reason" schema:"required,min=10,max=1000"`
	DecisionReference string `json:"decision_reference" schema:"required,min=3,max=200"`
}

func rule(c *core.C, in Ruling) (Entry, error) {
	e, err := core.One[Entry](c, "CPD entry", `cpd_entries WHERE id=$1 AND certificate_id IS NULL FOR UPDATE`, c.ID("id"))
	if err != nil {
		return e, err
	}
	if err = core.Expect(e.Version, in.Version); err != nil {
		return e, err
	}
	if e, err = core.Transition[Entry](c, "cpd_entries", e.base(), in.Outcome, core.Set{"decided_by": "admin:" + c.P.Delegated.ActorID.String(), "reason": in.Reason}); err != nil {
		return e, err
	}
	c.Audit("cpd."+strings.ToLower(in.Outcome), "cpd_entry", e.ID, map[string]any{"reference": in.DecisionReference, "reason": in.Reason})
	return e, c.Notify(core.Notice{Kind: "LEARNING", Account: e.AccountID, Title: "A CPD claim was decided", Message: "Open the app for details.", LinkType: "cpd_entry", Link: e.ID, Dedupe: "cpd:" + e.ID.String() + ":" + in.Outcome})
}

// Plan is a professional's own CPD period under a rule.
type Plan struct {
	Personal
	AccountID  ids.ID     `json:"account_id"`
	RuleID     ids.ID     `json:"rule_id"`
	StartsOn   time.Time  `json:"starts_on"`
	EndsOn     time.Time  `json:"ends_on"`
	RemindedAt *time.Time `json:"reminded_at"`
}

// Progress is a plan with its counted credit.
type Progress struct {
	Plan
	Rule            Rule `json:"rule"`
	CreditedTenths  int  `json:"credited_tenths"`
	RemainingTenths int  `json:"remaining_tenths"`
	ClaimedTenths   int  `json:"claimed_tenths"`
}

// Record is everything a professional learned here.
type Ledger struct {
	Plans   []Progress `json:"plans"`
	Entries []Entry    `json:"entries"`
	Notice  string     `json:"notice"`
}

// PlanInput starts a CPD period.
type PlanInput struct {
	RuleID   ids.ID    `json:"rule_id" schema:"required"`
	StartsOn core.Date `json:"starts_on" schema:"required"`
}

func plan(c *core.C, in PlanInput) (Progress, error) {
	r, err := core.One[Rule](c, "CPD rule", `cpd_rules WHERE id=$1 AND state='ACTIVE'`, in.RuleID)
	if err != nil {
		return Progress{}, err
	}
	from := *core.Day(in.StartsOn)
	to := from.AddDate(0, r.PeriodMonths, 0)
	if from.After(c.Now().AddDate(1, 0, 0)) || to.Before(c.Now()) {
		return Progress{}, core.Bad("INVALID_PERIOD", "The period must include today or start within a year.")
	}
	p, err := core.Insert(c, "cpd_plans", Plan{Personal: fresh(c, "ACTIVE"), AccountID: c.P.Account, RuleID: r.ID, StartsOn: from, EndsOn: to})
	if err != nil {
		return Progress{}, err
	}
	return progress(c, p)
}

func progress(c *core.C, p Plan) (Progress, error) {
	g := Progress{Plan: p}
	var err error
	if g.Rule, err = core.One[Rule](c, "CPD rule", `cpd_rules WHERE id=$1`, p.RuleID); err != nil {
		return g, err
	}
	// Credit earned under any revision of the same rule counts.
	_, err = c.Scan([]any{&g.CreditedTenths, &g.ClaimedTenths}, `SELECT coalesce(sum(e.credit_tenths) FILTER (WHERE e.state='VERIFIED'),0)::int,coalesce(sum(e.credit_tenths) FILTER (WHERE e.state='CLAIMED'),0)::int FROM cpd_entries e JOIN cpd_rules r ON r.id=e.rule_id WHERE e.account_id=$1 AND r.code=$2 AND e.done_on>=$3 AND e.done_on<$4`, p.AccountID, g.Rule.Code, p.StartsOn, p.EndsOn)
	g.RemainingTenths = max(0, g.Rule.RequiredTenths-g.CreditedTenths)
	return g, err
}

func ledger(c *core.C) (Ledger, error) {
	l := Ledger{Plans: []Progress{}, Notice: "Your professional body decides whether you met its rules. " + notice}
	plans, err := core.All[Plan](c, `cpd_plans WHERE account_id=$1 AND state='ACTIVE' ORDER BY ends_on LIMIT 50`, c.P.Account)
	if err != nil {
		return l, err
	}
	for _, p := range plans {
		g, err := progress(c, p)
		if err != nil {
			return l, err
		}
		l.Plans = append(l.Plans, g)
	}
	l.Entries, err = core.All[Entry](c, `cpd_entries WHERE account_id=$1 ORDER BY done_on DESC,id DESC LIMIT 500`, c.P.Account)
	return l, err
}

// remind tells people with missing credit about the end of their period and
// closes periods that are over.
func (m *Module) remind(c *core.C) error {
	return c.InTx(func() error {
		plans, err := core.All[Plan](c, `cpd_plans WHERE state='ACTIVE' AND (ends_on<=($1::timestamptz)::date OR reminded_at IS NULL AND ends_on<=($1::timestamptz)::date+60) ORDER BY ends_on LIMIT 200 FOR UPDATE SKIP LOCKED`, c.Now())
		if err != nil {
			return err
		}
		for _, p := range plans {
			if !p.EndsOn.After(c.Now()) {
				if _, err = core.Transition[Plan](c, "cpd_plans", p.base(), "ENDED", nil); err != nil {
					return err
				}
				continue
			}
			g, err := progress(c, p)
			if err != nil {
				return err
			}
			if _, err = core.Update[Plan](c, "cpd_plans", p.ID, p.Version, core.Set{"reminded_at": c.Now()}); err != nil {
				return err
			}
			if g.RemainingTenths == 0 {
				continue
			}
			if err = c.Notify(core.Notice{Kind: "LEARNING", Account: p.AccountID, Title: "Your CPD period ends soon", Message: "Open the app to see the credit still missing under the rule you follow.", LinkType: "cpd_plan", Link: p.ID, Dedupe: "cpd-plan:" + p.ID.String()}); err != nil {
				return err
			}
		}
		return nil
	})
}

// Mentorship is an agreed learning relationship. It gives neither side access
// to the other's assignments.
type Mentorship struct {
	Personal
	MentorID   ids.ID    `json:"mentor_id"`
	LearnerID  ids.ID    `json:"learner_id"`
	Discipline string    `json:"discipline"`
	Goals      string    `json:"goals"`
	EndsOn     time.Time `json:"ends_on"`
	Reason     string    `json:"reason"`
}

// Meeting is a note both sides can read.
type Meeting struct {
	ID           ids.ID    `json:"id"`
	MentorshipID ids.ID    `json:"mentorship_id"`
	AccountID    ids.ID    `json:"account_id"`
	MetOn        time.Time `json:"met_on"`
	Note         string    `json:"note"`
	CreatedAt    time.Time `json:"created_at"`
}

// MentorshipDetail is a mentorship with its notes.
type MentorshipDetail struct {
	Mentorship
	Notes []Meeting `json:"notes"`
}

// MentorshipInput asks somebody to be a mentor. The person is found by the
// address they gave the learner, so accounts cannot be browsed.
type MentorshipInput struct {
	MentorEmail string    `json:"mentor_email" schema:"required,format=email"`
	Discipline  string    `json:"discipline" schema:"required,format=code"`
	Goals       string    `json:"goals" schema:"required,min=10,max=2000"`
	EndsOn      core.Date `json:"ends_on" schema:"required"`
}

func seekMentor(c *core.C, in MentorshipInput) (core.None, error) {
	var mentor ids.ID
	// A mentor needs a current qualification in the discipline. The answer is
	// the same when there is no such person.
	found, err := c.Scan([]any{&mentor}, `SELECT a.id FROM domain_accounts a WHERE a.email=lower($1) AND a.status='ACTIVE' AND EXISTS(SELECT 1 FROM credentials k WHERE k.account_id=a.id AND k.profession=$2 AND k.state='VERIFIED' AND (k.expires_at IS NULL OR k.expires_at>$3))`, in.MentorEmail, in.Discipline, c.Now())
	if err != nil || !found || mentor == c.P.Account {
		return core.None{}, err
	}
	ends := *core.Day(in.EndsOn)
	if !ends.After(c.Now()) {
		return core.None{}, core.Bad("INVALID_PERIOD", "The mentorship ends in the future.")
	}
	x, err := core.Insert(c, "mentorships", Mentorship{Personal: fresh(c, "PROPOSED"), MentorID: mentor, LearnerID: c.P.Account, Discipline: in.Discipline, Goals: in.Goals, EndsOn: ends})
	if err != nil {
		return core.None{}, err
	}
	c.Audit("mentorship.proposed", "mentorship", x.ID, nil)
	return core.None{}, c.Notify(core.Notice{Kind: "LEARNING", Account: mentor, Title: "Somebody asks you to be a mentor", Message: "Open the app to accept or decline.", LinkType: "mentorship", Link: x.ID, Dedupe: "mentor:" + x.ID.String()})
}

func pair(c *core.C, lock string) (Mentorship, error) {
	return core.One[Mentorship](c, "mentorship", `mentorships WHERE id=$1 AND $2 IN (mentor_id,learner_id)`+lock, c.ID("id"), c.P.Account)
}

// Turn answers or ends a mentorship.
type Turn struct {
	Outcome string `json:"outcome" schema:"required,enum=ACTIVE|DECLINED|ENDED"`
	Reason  string `json:"reason" schema:"max=1000"`
}

func turn(c *core.C, in Turn) (Mentorship, error) {
	x, err := pair(c, " FOR UPDATE")
	if err != nil {
		return x, err
	}
	if in.Outcome == "ACTIVE" && x.MentorID != c.P.Account {
		return x, core.Denied("MENTOR_ONLY", "The mentor accepts.")
	}
	if x, err = core.Transition[Mentorship](c, "mentorships", x.base(), in.Outcome, core.Set{"reason": in.Reason}); err != nil {
		return x, err
	}
	c.Audit("mentorship."+strings.ToLower(in.Outcome), "mentorship", x.ID, nil)
	other := x.MentorID
	if other == c.P.Account {
		other = x.LearnerID
	}
	return x, c.Notify(core.Notice{Kind: "LEARNING", Account: other, Title: "A mentorship changed", Message: "Open the app for details.", LinkType: "mentorship", Link: x.ID, Dedupe: "mentorship:" + x.ID.String() + ":" + in.Outcome})
}

// MeetingInput notes a meeting.
type MeetingInput struct {
	MetOn core.Date `json:"met_on" schema:"required"`
	Note  string    `json:"note" schema:"required,min=3,max=5000"`
}

func meet(c *core.C, in MeetingInput) (Meeting, error) {
	x, err := pair(c, "")
	if err != nil {
		return Meeting{}, err
	}
	if x.State != "ACTIVE" {
		return Meeting{}, core.Refuse("MENTORSHIP_NOT_ACTIVE", "This mentorship is not active.")
	}
	return core.Insert(c, "mentorship_notes", Meeting{ID: ids.New(), MentorshipID: x.ID, AccountID: c.P.Account, MetOn: *core.Day(in.MetOn), Note: in.Note})
}

// Item is experience from one real, finished assignment.
type Item struct {
	core.Base
	AccountID   ids.ID     `json:"account_id"`
	MandateID   ids.ID     `json:"mandate_id"`
	Service     string     `json:"service"`
	Role        string     `json:"role"`
	Region      string     `json:"region"`
	CompletedOn time.Time  `json:"completed_on"`
	Title       string     `json:"title"`
	Summary     string     `json:"summary"`
	Published   bool       `json:"published"`
	AnsweredBy  string     `json:"answered_by"`
	AnsweredAt  *time.Time `json:"answered_at"`
	Reason      string     `json:"reason"`
}

// ItemInput is what the professional wants to say about the assignment.
type ItemInput struct {
	MandateID ids.ID `json:"mandate_id" schema:"required"`
	Title     string `json:"title" schema:"required,min=5,max=200"`
	Summary   string `json:"summary" schema:"required,min=10,max=2000"`
}

func showcase(c *core.C, in ItemInput) (Item, error) {
	v, err := core.One[engagements.Mandate](c, "mandate", `mandates v WHERE id=$1 AND state IN ('COMPLETED','CLOSED') AND service<>$3 AND completed_at IS NOT NULL AND EXISTS(SELECT 1 FROM mandate_members WHERE mandate_id=v.id AND account_id=$2 AND role IN ('LEAD','MEMBER','REVIEWER'))`, in.MandateID, c.P.Account, Service)
	if err != nil {
		return Item{}, err
	}
	var role string
	if _, err = c.Scan([]any{&role}, `SELECT role FROM mandate_members WHERE mandate_id=$1 AND account_id=$2`, v.ID, c.P.Account); err != nil {
		return Item{}, err
	}
	b := c.New("REQUESTED")
	b.WorkspaceID = v.WorkspaceID
	x, err := core.Insert(c, "portfolio_items", Item{Base: b, AccountID: c.P.Account, MandateID: v.ID, Service: v.Service, Role: role, Region: v.Jurisdiction, CompletedOn: *v.CompletedAt, Title: in.Title, Summary: in.Summary})
	if err != nil {
		return x, err
	}
	c.Audit("portfolio.requested", "portfolio_item", x.ID, map[string]any{"mandate_id": v.ID})
	return x, engagements.TellClient(c, v.ClientID, "A professional asks to mention your finished work", "portfolio_item", x.ID, "portfolio:"+x.ID.String())
}

// Permission is the client's answer about the exact text.
type Permission struct {
	Allow  *bool  `json:"allow" schema:"required"`
	Reason string `json:"reason" schema:"max=1000"`
}

func clientItem(c *core.C, p engagements.Party, id ids.ID) (Item, error) {
	x, err := core.One[Item](c, "portfolio item", `portfolio_items WHERE id=$1 FOR UPDATE`, id)
	if err != nil {
		return x, err
	}
	if _, err = engagements.ForParty(c, p, x.MandateID, false); err != nil {
		return Item{}, core.Missing("portfolio item")
	}
	return x, nil
}

// permit answers a request, or takes a permission back at any time.
func permit(c *core.C, p engagements.Party, in Permission) (Item, error) {
	x, err := clientItem(c, p, c.ID("id"))
	if err != nil {
		return x, err
	}
	to := "REFUSED"
	if *in.Allow {
		to = "PERMITTED"
	} else if x.State == "PERMITTED" {
		to = "WITHDRAWN"
	}
	if x, err = core.Transition[Item](c, "portfolio_items", x.Base, to, core.Set{"answered_by": p.Name(), "answered_at": c.Now(), "reason": in.Reason, "published": false}); err != nil {
		return x, err
	}
	c.Audit("portfolio."+strings.ToLower(to), "portfolio_item", x.ID, map[string]any{"by": p.Name()})
	return x, c.Notify(core.Notice{Kind: "LEARNING", Account: x.AccountID, Title: "A client answered your portfolio request", Message: "Open the app for details.", LinkType: "portfolio_item", Link: x.ID, Dedupe: "portfolio:" + x.ID.String() + ":" + to})
}

// Publish shows or hides a permitted item, or withdraws it.
type Publish struct {
	Show     *bool `json:"show" schema:"required"`
	Withdraw bool  `json:"withdraw"`
}

func publishItem(c *core.C, in Publish) (Item, error) {
	x, err := core.One[Item](c, "portfolio item", `portfolio_items WHERE id=$1 AND account_id=$2 FOR UPDATE`, c.ID("id"), c.P.Account)
	if err != nil {
		return x, err
	}
	if in.Withdraw {
		return core.Transition[Item](c, "portfolio_items", x.Base, "WITHDRAWN", core.Set{"published": false, "reason": "Withdrawn by the professional."})
	}
	if *in.Show && x.State != "PERMITTED" {
		return x, core.Refuse("CLIENT_PERMISSION_REQUIRED", "The client has not permitted this text.")
	}
	return core.Update[Item](c, "portfolio_items", x.ID, x.Version, core.Set{"published": *in.Show})
}

// Profile is what a professional chose to show.
type Profile struct {
	AccountID    ids.ID    `json:"account_id"`
	Name         string    `json:"name"`
	Experience   []Shown   `json:"experience"`
	Certificates []Diploma `json:"certificates"`
	Notice       string    `json:"notice"`
}

// Shown is one permitted assignment without client details.
type Shown struct {
	Service     string    `json:"service"`
	Role        string    `json:"role"`
	Region      string    `json:"region"`
	CompletedOn time.Time `json:"completed_on"`
	Title       string    `json:"title"`
	Summary     string    `json:"summary"`
}

// Diploma is one certificate the holder shows.
type Diploma struct {
	Title     string    `json:"title"`
	Kind      string    `json:"kind"`
	Provider  string    `json:"provider"`
	Code      string    `json:"code"`
	CreatedAt time.Time `json:"created_at"`
}

func profile(c *core.C) (Profile, error) {
	p := Profile{AccountID: c.ID("id"), Notice: notice}
	found, err := c.Scan([]any{&p.Name}, `SELECT display_name FROM domain_accounts a WHERE id=$1 AND status='ACTIVE' AND (EXISTS(SELECT 1 FROM portfolio_items WHERE account_id=a.id AND published) OR EXISTS(SELECT 1 FROM certificates WHERE account_id=a.id AND badge))`, p.AccountID)
	if err != nil || !found {
		return p, errors.Join(err, core.Missing("profile"))
	}
	if p.Experience, err = core.All[Shown](c, `portfolio_items WHERE account_id=$1 AND published ORDER BY completed_on DESC,id DESC LIMIT 100`, p.AccountID); err != nil {
		return p, err
	}
	p.Certificates, err = core.All[Diploma](c, `(SELECT k.title,k.kind,w.name AS provider,k.code,k.created_at FROM certificates k JOIN workspaces w ON w.id=k.workspace_id WHERE k.account_id=$1 AND k.badge ORDER BY k.id DESC LIMIT 100) q`, p.AccountID)
	return p, err
}

// Blockers names learners who still wait for a provider that closes.
func (m *Module) Blockers(c *core.C, spaces []ids.ID) ([]string, error) {
	busy, err := c.Exists(`courses WHERE workspace_id=ANY($1) AND state='PUBLISHED'`, spaces)
	if err != nil || !busy {
		return nil, err
	}
	return []string{"Close or cancel published courses."}, nil
}

// Routes declares the learning API.
func (m *Module) Routes() []core.Route {
	admin := core.From(platform.AdminService)
	state := core.Q("state", "Only this state.")
	kind, service, region := core.Q("kind", "COURSE, WORKSHOP or EVENT."), core.Q("service", "Only this service code."), core.Q("region", "Only this region.")
	return slices.Concat(core.Tagged("Training",
		core.Get("/directory/courses", "", "Open courses, workshops and events", catalogue, core.Anonymous(), kind, service, region, core.Paging()),
		core.Get("/directory/courses/{id}", "", "One published course", open, core.Anonymous()),
		core.Get("/directory/profiles/{id}", "", "Permitted experience and certificates a professional chose to show", profile, core.Anonymous()),
		core.Plain("POST", "/directory/certificates/verify", "", "Check a certificate by its code", verify, core.Anonymous()),
		core.Get("/courses", "learning.view", "Courses of this workspace", func(c *core.C) (core.Page[Course], error) {
			return core.List[Course](c, "courses", `workspace_id=$1 AND ($2='' OR state=$2)`, c.P.Workspace, c.Query("state"))
		}, state, core.Paging()),
		core.Get("/courses/{id}", "learning.view", "A course of this workspace", func(c *core.C) (CourseDetail, error) {
			x, err := core.Own[Course](c, "courses", "course", c.ID("id"))
			if err != nil {
				return CourseDetail{}, err
			}
			return detail(c, x)
		}),
		core.PostX("/courses", "learning.manage", "Draft a course", m.files, m.create, core.Status(201)),
		core.Command("PUT", "/courses/{id}", "learning.manage", "Change a draft course", m.files, m.change),
		core.Post("/courses/{id}/publish", "learning.manage", "Publish a course on fixed terms", m.publish, core.StepUp()),
		core.Post("/courses/{id}/end", "learning.manage", "Close a finished course or cancel it with refunds", m.end),
		core.Get("/courses/{id}/enrolments", "learning.view", "Learners of a course, for its trainer and managers", func(c *core.C) (core.Page[Enrolment], error) {
			x, err := core.Own[Course](c, "courses", "course", c.ID("id"))
			if err == nil && x.TrainerID != c.P.Account && !c.P.Can("learning.manage") {
				err = core.Missing("course")
			}
			if err != nil {
				return core.Page[Enrolment]{}, err
			}
			return core.List[Enrolment](c, "enrolments", `course_id=$1`, x.ID)
		}, core.Paging()),
		core.Post("/course-enrolments/{id}/records", "learning.view", "Record attendance or a score", m.record, core.Status(201)),
		core.Post("/course-enrolments/{id}/finish", "learning.view", "Give the result; a completion issues a signed certificate", m.finish, core.StepUp()),
		core.Post("/course-certificates/{id}/revoke", "learning.view", "Revoke a certificate", m.revoke, core.StepUp()),
		core.Post("/course-certificates/{id}/correct", "learning.view", "Replace a certificate with a corrected one", m.correct, core.StepUp()),
	), core.Tagged("My learning",
		core.Post("/directory/courses/{id}/enrol", "", "Take a place on the published terms, or wait for one", m.join, core.Status(201)),
		core.Get("/learning/enrolments", "", "My places", func(c *core.C) (core.Page[Enrolment], error) {
			return core.List[Enrolment](c, "enrolments", `account_id=$1 AND ($2='' OR state=$2)`, c.P.Account, c.Query("state"))
		}, state, core.Paging()),
		core.Get("/learning/enrolments/{id}", "", "My place, records and result", func(c *core.C) (EnrolmentDetail, error) {
			e, err := m.mine(c, false)
			if err != nil {
				return EnrolmentDetail{}, err
			}
			return m.view(c, e)
		}),
		core.Plain("POST", "/learning/enrolments/{id}/pay", "", "Pay for my place through Payment's checkout", m.pay, core.StepUp()),
		core.Plain("POST", "/learning/enrolments/{id}/settle", "", "Read from Payment whether my payment arrived", m.settle),
		core.Post("/learning/enrolments/{id}/cancel", "", "Give my place back", m.cancel),
		core.PostX("/learning/enrolments/{id}/evidence", "", "Hand in work", func(c *core.C, in Proof) (core.File, error) { return ownFile(c, in.MediaID) }, m.submit, core.Status(201)),
		core.Plain("POST", "/learning/enrolments/{id}/materials/{media_id}/download", "", "Open course material", func(c *core.C, _ core.None) (core.Link, error) {
			e, err := m.mine(c, false)
			if err != nil {
				return core.Link{}, err
			}
			ok, err := c.Exists(`courses WHERE id=$1 AND $2=ANY(materials)`, e.CourseID, c.ID("media_id"))
			if err != nil || !ok || !slices.Contains([]string{"ENROLLED", "COMPLETED", "NOT_COMPLETED"}, e.State) {
				return core.Link{}, errors.Join(err, core.Missing("material"))
			}
			return c.Download(c, c.ID("media_id"), "course material")
		}),
		core.Get("/learning/certificates", "", "My certificates", func(c *core.C) (core.Page[Certificate], error) {
			return core.List[Certificate](c, "certificates", `account_id=$1`, c.P.Account)
		}, core.Paging()),
		core.Post("/learning/certificates/{id}/badge", "", "Show or hide a certificate on my public profile", m.badge),
		core.Get("/learning/cpd-rules", "", "CPD rules that administrators recorded", func(c *core.C) (core.Page[Rule], error) {
			return core.List[Rule](c, "cpd_rules", `state='ACTIVE'`)
		}, core.Paging()),
		core.Get("/learning/cpd", "", "My CPD periods and credit", ledger),
		core.Post("/learning/cpd/plans", "", "Follow a CPD rule for a period", plan, core.Status(201)),
		core.PostX("/learning/cpd/claims", "", "Claim training done elsewhere, with proof", func(c *core.C, in Claim) (core.File, error) { return ownFile(c, in.MediaID) }, claim, core.Status(201)),
	), core.Tagged("Mentorship and portfolio",
		core.Get("/learning/mentorships", "", "My mentorships", func(c *core.C) (core.Page[Mentorship], error) {
			return core.List[Mentorship](c, "mentorships", `$1 IN (mentor_id,learner_id)`, c.P.Account)
		}, core.Paging()),
		core.Get("/learning/mentorships/{id}", "", "A mentorship with its notes", func(c *core.C) (MentorshipDetail, error) {
			x, err := pair(c, "")
			if err != nil {
				return MentorshipDetail{}, err
			}
			n, err := core.All[Meeting](c, `mentorship_notes WHERE mentorship_id=$1 ORDER BY id DESC LIMIT 200`, x.ID)
			return MentorshipDetail{x, n}, err
		}),
		core.Post("/learning/mentorships", "", "Ask a qualified professional to be a mentor", seekMentor, core.Status(202)),
		core.Post("/learning/mentorships/{id}/state", "", "Accept, decline or end a mentorship", turn),
		core.Post("/learning/mentorships/{id}/notes", "", "Note a meeting", meet, core.Status(201)),
		core.Get("/learning/portfolio", "", "My portfolio", func(c *core.C) (core.Page[Item], error) {
			return core.List[Item](c, "portfolio_items", `account_id=$1`, c.P.Account)
		}, core.Paging()),
		core.Post("/learning/portfolio", "", "Ask a client to permit a finished assignment in my portfolio", showcase, core.Status(201)),
		core.Post("/learning/portfolio/{id}/publish", "", "Show, hide or withdraw a permitted item", publishItem),
	), core.Tagged("Clients of professionals", slices.Concat(
		engagements.Reads("/portfolio-requests/{id}", "The exact text a professional wants to show", func(c *core.C, p engagements.Party) (Item, error) {
			return clientItem(c, p, c.ID("id"))
		}),
		engagements.Both("/portfolio-requests/{id}/answer", "Permit or refuse it, or take the permission back", permit),
	)...), core.Tagged("Administration",
		core.Post("/professionals/learning/cpd-rules", "", "Record a documented CPD rule or its next revision", putRule, admin, core.Status(201)),
		core.Get("/professionals/learning/cpd-claims", "", "Claims to decide", func(c *core.C) (core.Page[Entry], error) {
			return core.List[Entry](c, "cpd_entries", `certificate_id IS NULL AND ($1='' OR state=$1)`, c.Query("state"))
		}, admin, state, core.Paging()),
		core.Post("/professionals/learning/cpd-claims/{id}/decide", "", "Decide a claim on its proof", rule, admin),
		core.Get("/professionals/learning/courses", "", "Courses that claim CPD credit", func(c *core.C) (core.Page[Course], error) {
			return core.List[Course](c, "courses", `accreditation<>'NONE' AND state<>'DRAFT' AND ($1='' OR accreditation=$1)`, c.Query("state"))
		}, admin, state, core.Paging()),
		core.Post("/professionals/learning/courses/{id}/accreditation", "", "Decide whether a course may give CPD credit", accredit, admin),
	))
}
