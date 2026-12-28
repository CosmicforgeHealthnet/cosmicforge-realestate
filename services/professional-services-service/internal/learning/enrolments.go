package learning

import (
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/engagements"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/finance"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/reports"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/professionalpay"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

// Enrolment is one learner's place. WorkspaceID is the provider's.
type Enrolment struct {
	core.Base
	CourseID    ids.ID     `json:"course_id"`
	AccountID   ids.ID     `json:"account_id"`
	LearnerName string     `json:"learner_name"`
	TermsDigest string     `json:"terms_digest"`
	Needs       string     `json:"needs"`
	MandateID   *ids.ID    `json:"mandate_id"`
	ChargeID    *ids.ID    `json:"charge_id"`
	HoldUntil   *time.Time `json:"hold_until"`
	Seated      bool       `json:"seated"`
	RefundDue   bool       `json:"refund_due"`
	EndedReason string     `json:"ended_reason"`
}

// Record is one immutable fact about a learner. A correction is a new record.
type Record struct {
	ID          ids.ID    `json:"id"`
	EnrolmentID ids.ID    `json:"enrolment_id"`
	SessionID   *ids.ID   `json:"session_id"`
	Kind        string    `json:"kind"`
	Present     *bool     `json:"present"`
	Score       *int      `json:"score"`
	MediaID     *ids.ID   `json:"media_id"`
	MediaSHA    string    `json:"media_sha256"`
	Note        string    `json:"note"`
	RecordedBy  ids.ID    `json:"recorded_by"`
	CreatedAt   time.Time `json:"created_at"`
}

// EnrolmentDetail is a place with its records and result so far.
type EnrolmentDetail struct {
	Enrolment
	Course      CourseDetail    `json:"course"`
	Records     []Record        `json:"records"`
	Attendance  int             `json:"attendance_percent"`
	Score       *int            `json:"score"`
	Certificate *Certificate    `json:"certificate"`
	Charge      *finance.Charge `json:"charge"`
}

// Join asks for a place on the exact published terms.
type Join struct {
	Digest string `json:"digest" schema:"required,min=64,max=64"`
	Name   string `json:"name" schema:"required,min=2,max=150"`
	Needs  string `json:"needs" schema:"max=1000"`
	Wait   bool   `json:"wait"`
}

func learner(c *core.C) engagements.Party {
	return engagements.Party{Domain: platform.DomainProfessionalServices, ID: c.P.Account}
}

func (m *Module) join(c *core.C, in Join) (EnrolmentDetail, error) {
	x, err := core.One[Course](c, "course", `courses WHERE id=$1 AND state='PUBLISHED' FOR UPDATE`, c.ID("id"))
	if err != nil {
		return EnrolmentDetail{}, err
	}
	switch {
	case !x.StartsAt.After(c.Now()):
		return EnrolmentDetail{}, core.Refuse("COURSE_STARTED", "This course already started.")
	case x.Digest != in.Digest:
		return EnrolmentDetail{}, core.Refuse("TERMS_CHANGED", "These are not the terms of this course.")
	case x.TrainerID == c.P.Account:
		return EnrolmentDetail{}, core.Refuse("SELF_DEALING", "A trainer cannot be a learner of their own course.")
	}
	e := Enrolment{Base: core.Base{ID: ids.New(), WorkspaceID: x.WorkspaceID, State: "WAITLISTED"}, CourseID: x.ID, AccountID: c.P.Account, LearnerName: in.Name, TermsDigest: x.Digest, Needs: in.Needs}
	if x.SeatsTaken >= x.Capacity {
		if !in.Wait {
			return EnrolmentDetail{}, core.Refuse("COURSE_FULL", "Every place is taken. You can ask for the waiting list.")
		}
		if e, err = core.Insert(c, "enrolments", e); err != nil {
			return EnrolmentDetail{}, err
		}
	} else if e, err = m.seat(c, x, e, true); err != nil {
		return EnrolmentDetail{}, err
	}
	c.Audit("enrolment.created", "enrolment", e.ID, map[string]any{"course_id": x.ID, "terms_digest": x.Digest, "state": e.State})
	return m.view(c, e)
}

// seat gives a place. A paid place is held for a day and needs one charge
// for the published price; collecting it is the learner's own next step.
func (m *Module) seat(c *core.C, x Course, e Enrolment, insert bool) (Enrolment, error) {
	to, set := "ENROLLED", core.Set{"seated": true}
	if x.PriceMinor > 0 {
		to = "PAYMENT_DUE"
		until := c.Now().Add(hold)
		if x.StartsAt.Before(until) {
			until = *x.StartsAt
		}
		v, charge, err := m.fee(c, x, e, until)
		if err != nil {
			return e, err
		}
		e.MandateID, e.ChargeID, e.HoldUntil = &v.ID, &charge.ID, &until
		set["mandate_id"], set["charge_id"], set["hold_until"] = v.ID, charge.ID, until
	}
	if insert {
		e.State, e.Seated = to, true
		return core.Insert(c, "enrolments", e)
	}
	return core.Transition[Enrolment](c, "enrolments", e.Base, to, set)
}

func (m *Module) fee(c *core.C, x Course, e Enrolment, due time.Time) (engagements.Mandate, finance.Charge, error) {
	p := engagements.Party{Domain: platform.DomainProfessionalServices, ID: e.AccountID}
	client, err := engagements.PlatformClient(c, x.WorkspaceID, p, e.LearnerName)
	if err != nil {
		return engagements.Mandate{}, finance.Charge{}, err
	}
	now, until := c.Now(), x.EndsAt.AddDate(0, 0, 90) // time to give the results
	terms := map[string]any{"course_id": x.ID, "course_digest": x.Digest, "price_minor": x.PriceMinor, "currency": x.Currency, "refund_days": x.RefundDays}
	v, err := core.Insert(c, "mandates", engagements.Mandate{Base: core.Base{ID: ids.New(), WorkspaceID: x.WorkspaceID, State: "ACTIVE"}, ClientID: client, Service: Service, Jurisdiction: x.Region, LeadID: x.TrainerID, PartyDomain: string(p.Domain), PartyID: &p.ID, OriginType: "COURSE_ENROLMENT", OriginID: e.ID,
		Title: x.Title, Terms: terms, TermsDigest: digest(terms), Currency: x.Currency, FeeMinor: x.PriceMinor, ClientAcceptedBy: p.Name(), ClientAcceptedAt: &now, ProviderAcceptedBy: x.PublishedBy, ProviderAcceptedAt: x.PublishedAt, StartsOn: x.StartsAt, EndsOn: &until})
	if err != nil {
		return v, finance.Charge{}, err
	}
	if _, err = c.Exec(`INSERT INTO mandate_members(mandate_id,account_id,role,discipline,added_by) VALUES($1,$2,'LEAD',$3,$2)`, v.ID, v.LeadID, Service); err != nil {
		return v, finance.Charge{}, err
	}
	charge, err := m.Finance.Bill(c, v, finance.Fee{Label: "Place on " + x.Title, Component: "APPOINTMENT", Due: due, IssuedBy: *x.PublishedBy, Approved: p.Name()})
	return v, charge, err
}

func (m *Module) mine(c *core.C, lock bool) (Enrolment, error) {
	q := `enrolments WHERE id=$1 AND account_id=$2`
	if lock {
		q += " FOR UPDATE"
	}
	return core.One[Enrolment](c, "enrolment", q, c.ID("id"), c.P.Account)
}

// taught loads a place for the provider: the trainer or a course manager.
func (m *Module) taught(c *core.C, id ids.ID) (Enrolment, Course, error) {
	e, err := core.Lock[Enrolment](c, "enrolments", "enrolment", id)
	if err != nil {
		return e, Course{}, err
	}
	x, err := core.One[Course](c, "course", `courses WHERE id=$1`, e.CourseID)
	if err == nil && x.TrainerID != c.P.Account && !c.P.Can("learning.manage") {
		err = core.Missing("enrolment")
	}
	return e, x, err
}

// result derives attendance and score; the newest record of a session wins.
func result(c *core.C, id, course ids.ID) (attendance int, score *int, err error) {
	_, err = c.Scan([]any{&attendance, &score}, `SELECT (SELECT coalesce(100*count(*) FILTER (WHERE r.present)/nullif(count(*),0),0)::int FROM course_sessions s LEFT JOIN LATERAL (SELECT present FROM learning_records WHERE enrolment_id=$1 AND session_id=s.id AND kind='ATTENDANCE' ORDER BY id DESC LIMIT 1) r ON true WHERE s.course_id=$2),
		(SELECT score FROM learning_records WHERE enrolment_id=$1 AND kind='ASSESSMENT' ORDER BY id DESC LIMIT 1)`, id, course)
	return attendance, score, err
}

func (m *Module) view(c *core.C, e Enrolment) (EnrolmentDetail, error) {
	d := EnrolmentDetail{Enrolment: e}
	x, err := core.One[Course](c, "course", `courses WHERE id=$1`, e.CourseID)
	if err != nil {
		return d, err
	}
	if d.Course, err = detail(c, x); err != nil {
		return d, err
	}
	d.Course = public(d.Course)
	if slices.Contains([]string{"ENROLLED", "COMPLETED", "NOT_COMPLETED"}, e.State) {
		d.Course.Materials = x.Materials
	}
	if d.Records, err = core.All[Record](c, `learning_records WHERE enrolment_id=$1 ORDER BY id LIMIT 500`, e.ID); err != nil {
		return d, err
	}
	if d.Attendance, d.Score, err = result(c, e.ID, e.CourseID); err != nil {
		return d, err
	}
	if e.ChargeID != nil {
		x, err := core.One[finance.Charge](c, "charge", `charges WHERE id=$1`, *e.ChargeID)
		if err != nil {
			return d, err
		}
		d.Charge = &x
	}
	list, err := core.All[Certificate](c, `certificates WHERE enrolment_id=$1 ORDER BY id DESC LIMIT 1`, e.ID)
	if len(list) > 0 {
		d.Certificate = &list[0]
	}
	return d, err
}

func (m *Module) pay(c *core.C, _ core.None) (professionalpay.Checkout, error) {
	e, err := m.mine(c, false)
	if err != nil {
		return professionalpay.Checkout{}, err
	}
	if e.State != "PAYMENT_DUE" {
		return professionalpay.Checkout{}, core.Refuse("NOTHING_TO_PAY", "This place needs no payment now.")
	}
	return m.Finance.Pay(c, learner(c), *e.ChargeID)
}

func (m *Module) settle(c *core.C, _ core.None) (EnrolmentDetail, error) {
	e, err := m.mine(c, false)
	if err != nil {
		return EnrolmentDetail{}, err
	}
	if e.State == "PAYMENT_DUE" {
		if _, err = m.Finance.Settle(c, learner(c), *e.ChargeID); err != nil {
			return EnrolmentDetail{}, err
		}
		if err = c.InTx(func() error {
			if e, err = m.mine(c, true); err == nil {
				e, err = m.follow(c, e)
			}
			return err
		}); err != nil {
			return EnrolmentDetail{}, err
		}
	}
	return m.view(c, e)
}

// follow moves a held place with its charge.
func (m *Module) follow(c *core.C, e Enrolment) (Enrolment, error) {
	if e.State != "PAYMENT_DUE" {
		return e, nil
	}
	x, err := core.One[finance.Charge](c, "charge", `charges WHERE id=$1`, *e.ChargeID)
	if err != nil {
		return e, err
	}
	switch x.State {
	case "PAID", "PAID_EXTERNAL":
		if e, err = core.Transition[Enrolment](c, "enrolments", e.Base, "ENROLLED", nil); err != nil {
			return e, err
		}
		c.Audit("enrolment.paid", "enrolment", e.ID, map[string]any{"charge_id": x.ID})
		return e, c.Notify(core.Notice{Kind: "LEARNING", Account: e.AccountID, Title: "Your place is confirmed", Message: "Open the app for the schedule and materials.", LinkType: "enrolment", Link: e.ID, Dedupe: "enrolled:" + e.ID.String()})
	case "COLLECTING", "UNKNOWN":
		return e, nil // Payment has not decided; the place stays held
	}
	if x.State != "CANCELLED" && x.State != "FAILED" && c.Now().Before(*e.HoldUntil) {
		return e, nil
	}
	return m.release(c, e, "EXPIRED", "The place was not paid in time.")
}

// release ends a place, its fee mandate and an unpaid charge.
func (m *Module) release(c *core.C, e Enrolment, to, reason string) (Enrolment, error) {
	seated, refund := e.Seated, false
	if e.ChargeID != nil {
		var err error
		if _, refund, err = m.Finance.Drop(c, *e.ChargeID, reason); err != nil {
			return e, err
		}
		v, err := core.One[engagements.Mandate](c, "mandate", `mandates WHERE id=$1 FOR UPDATE`, *e.MandateID)
		if err != nil {
			return e, err
		}
		if v.State == "ACTIVE" {
			if _, err = m.Engagements.End(c, v, "TERMINATED", reason, "LEARNING"); err != nil {
				return e, err
			}
		}
	}
	e, err := core.Transition[Enrolment](c, "enrolments", e.Base, to, core.Set{"seated": false, "refund_due": refund, "ended_reason": reason})
	if err != nil {
		return e, err
	}
	c.Audit("enrolment."+strings.ToLower(to), "enrolment", e.ID, map[string]any{"reason": reason, "refund_due": refund})
	if seated {
		err = m.advance(c, e.CourseID)
	}
	return e, err
}

// leave cancels a place. A refund is due before the refund limit, or always
// when the provider cancelled; Payment decides and pays it.
func (m *Module) leave(c *core.C, e Enrolment, reason string, provider bool) (Enrolment, error) {
	if e.State == "ENROLLED" && e.ChargeID != nil && !provider {
		late, err := c.Exists(`courses WHERE id=$1 AND starts_at-make_interval(days=>refund_days)<=$2`, e.CourseID, c.Now())
		if err != nil {
			return e, err
		}
		if late {
			return m.forfeit(c, e, reason)
		}
	}
	return m.release(c, e, "CANCELLED", reason)
}

// forfeit gives up a paid place after the refund limit. The fee stays earned.
func (m *Module) forfeit(c *core.C, e Enrolment, reason string) (Enrolment, error) {
	v, err := core.One[engagements.Mandate](c, "mandate", `mandates WHERE id=$1 FOR UPDATE`, *e.MandateID)
	if err != nil {
		return e, err
	}
	if _, err = m.Engagements.End(c, v, "TERMINATED", reason, "LEARNER"); err != nil {
		return e, err
	}
	if e, err = core.Transition[Enrolment](c, "enrolments", e.Base, "CANCELLED", core.Set{"seated": false, "ended_reason": reason}); err != nil {
		return e, err
	}
	c.Audit("enrolment.cancelled", "enrolment", e.ID, map[string]any{"reason": reason, "refund_due": false})
	return e, m.advance(c, e.CourseID)
}

func (m *Module) cancel(c *core.C, in engagements.Reason) (EnrolmentDetail, error) {
	e, err := m.mine(c, false)
	if err != nil {
		return EnrolmentDetail{}, err
	}
	x, err := core.One[Course](c, "course", `courses WHERE id=$1 FOR UPDATE`, e.CourseID) // courses before enrolments, always
	if err != nil {
		return EnrolmentDetail{}, err
	}
	if e, err = m.mine(c, true); err != nil {
		return EnrolmentDetail{}, err
	}
	if !x.StartsAt.After(c.Now()) && e.State != "WAITLISTED" {
		return EnrolmentDetail{}, core.Refuse("COURSE_STARTED", "The course has started. Talk to the provider.")
	}
	if strings.TrimSpace(in.Reason) == "" {
		in.Reason = "Cancelled by the learner."
	}
	if e, err = m.leave(c, e, in.Reason, false); err != nil {
		return EnrolmentDetail{}, err
	}
	return m.view(c, e)
}

// advance offers a free place to the next person on the waiting list.
func (m *Module) advance(c *core.C, course ids.ID) error {
	x, err := core.One[Course](c, "course", `courses WHERE id=$1 FOR UPDATE`, course)
	if err != nil || x.State != "PUBLISHED" || x.SeatsTaken >= x.Capacity || !x.StartsAt.After(c.Now()) {
		return err
	}
	list, err := core.All[Enrolment](c, `enrolments WHERE course_id=$1 AND state='WAITLISTED' ORDER BY id LIMIT 1 FOR UPDATE`, x.ID)
	if err != nil || len(list) == 0 {
		return err
	}
	e, err := m.seat(c, x, list[0], false)
	if err != nil {
		return err
	}
	return c.Notify(core.Notice{Kind: "LEARNING", Account: e.AccountID, Title: "A place opened for you", Message: "Open the app. A paid place is held for one day.", LinkType: "enrolment", Link: e.ID, Dedupe: "offered:" + e.ID.String(), Urgent: true})
}

// RecordInput is what a trainer saw.
type RecordInput struct {
	SessionID *ids.ID `json:"session_id"`
	Present   *bool   `json:"present"`
	Score     *int    `json:"score" schema:"min=0,max=100"`
	Note      string  `json:"note" schema:"max=1000"`
}

func (m *Module) record(c *core.C, in RecordInput) (EnrolmentDetail, error) {
	e, x, err := m.taught(c, c.ID("id"))
	if err != nil {
		return EnrolmentDetail{}, err
	}
	if e.State != "ENROLLED" && e.State != "NOT_COMPLETED" && e.State != "COMPLETED" {
		return EnrolmentDetail{}, core.Refuse("NOT_ENROLLED", "This person has no confirmed place.")
	}
	r := Record{ID: ids.New(), EnrolmentID: e.ID, SessionID: in.SessionID, Kind: "ASSESSMENT", Present: in.Present, Score: in.Score, Note: in.Note, RecordedBy: c.P.Account}
	if in.SessionID != nil && in.Present != nil && in.Score == nil {
		r.Kind = "ATTENDANCE"
		ok, err := c.Exists(`course_sessions WHERE id=$1 AND course_id=$2 AND starts_at<=$3`, *in.SessionID, x.ID, c.Now())
		if err != nil || !ok {
			return EnrolmentDetail{}, errors.Join(err, core.Refuse("SESSION_NOT_STARTED", "Attendance is recorded for a session of this course once it started."))
		}
	} else if in.Score == nil || in.SessionID != nil || in.Present != nil {
		return EnrolmentDetail{}, core.Bad("INVALID_RECORD", "Give a session with present, or a score.")
	}
	if r.Kind == "ASSESSMENT" && !x.StartsAt.Before(c.Now()) {
		return EnrolmentDetail{}, core.Refuse("COURSE_NOT_STARTED", "The course has not started.")
	}
	if e.State == "COMPLETED" {
		return EnrolmentDetail{}, core.Refuse("RESULT_FINAL", "A certificate was issued from these records. Revoke or correct it.")
	}
	if _, err = core.Insert(c, "learning_records", r); err != nil {
		return EnrolmentDetail{}, err
	}
	c.Audit("learning.recorded", "enrolment", e.ID, map[string]any{"kind": r.Kind, "session_id": r.SessionID})
	return m.view(c, e)
}

// Proof is a learner's own evidence, such as an exercise.
type Proof struct {
	MediaID ids.ID `json:"media_id" schema:"required"`
	Note    string `json:"note" schema:"max=1000"`
}

func ownFile(c *core.C, id ids.ID) (core.File, error) {
	return c.File(id, platform.DomainProfessionalServices, c.P.Account)
}

func (m *Module) submit(c *core.C, in Proof, f core.File) (EnrolmentDetail, error) {
	e, err := m.mine(c, true)
	if err != nil {
		return EnrolmentDetail{}, err
	}
	if e.State != "ENROLLED" {
		return EnrolmentDetail{}, core.Refuse("NOT_ENROLLED", "Only a learner with a confirmed place can hand in work.")
	}
	if _, err = core.Insert(c, "learning_records", Record{ID: ids.New(), EnrolmentID: e.ID, Kind: "EVIDENCE", MediaID: &f.ID, MediaSHA: f.SHA256, Note: in.Note, RecordedBy: c.P.Account}); err != nil {
		return EnrolmentDetail{}, err
	}
	return m.view(c, e)
}

// Certificate is a signed statement about training.
type Certificate struct {
	core.Base
	EnrolmentID  ids.ID  `json:"enrolment_id"`
	AccountID    ids.ID  `json:"account_id"`
	Code         string  `json:"code"`
	Kind         string  `json:"kind"`
	Title        string  `json:"title"`
	CreditTenths int     `json:"credit_tenths"`
	PreviousID   *ids.ID `json:"previous_id"`
	Statement    string  `json:"statement"`
	Algorithm    string  `json:"algorithm"`
	KeyID        string  `json:"key_id"`
	Signature    string  `json:"signature"`
	IssuedBy     ids.ID  `json:"issued_by"`
	Badge        bool    `json:"badge"`
	Reason       string  `json:"reason"`
}

func announce(c *core.C, k Certificate) error {
	return c.Emit(CertificateChanged, "certificate", k.ID, map[string]any{"certificate_id": k.ID, "account_id": k.AccountID, "workspace_id": k.WorkspaceID, "kind": k.Kind, "state": k.State, "badge": k.Badge})
}

func (m *Module) issue(c *core.C, e Enrolment, x Course, previous *Certificate) (Certificate, error) {
	at, score, err := result(c, e.ID, x.ID)
	if err != nil {
		return Certificate{}, err
	}
	kind := "COMPLETION"
	if x.PassScore == nil {
		kind = "ATTENDANCE"
	}
	k := Certificate{Base: core.Base{ID: ids.New(), WorkspaceID: x.WorkspaceID, State: "VALID"}, EnrolmentID: e.ID, AccountID: e.AccountID, Code: strings.ToUpper(security.RandomToken(16)), Kind: kind, Title: x.Title, IssuedBy: c.P.Account}
	statement := map[string]any{"format": "cosmicforge.learning-certificate/1", "certificate_id": k.ID, "code": k.Code, "kind": kind, "course_id": x.ID, "course_digest": x.Digest, "title": x.Title, "learner_id": e.AccountID, "learner_name": e.LearnerName, "attendance_percent": at, "score": score, "provider_id": x.WorkspaceID, "issued_by": c.P.Account, "issuer_name": c.P.Name, "issued_at": c.Now().UTC().Format(time.RFC3339), "key_id": "", "licence": false, "notice": notice}
	if m.Signer != nil {
		statement["key_id"] = m.Signer.ID
	}
	if previous != nil {
		k.PreviousID, statement["replaces"] = &previous.ID, previous.ID
	}
	var rule Rule
	if x.Accreditation == "APPROVED" {
		if rule, err = core.One[Rule](c, "CPD rule", `cpd_rules WHERE id=$1`, *x.CPDRuleID); err != nil {
			return k, err
		}
		k.CreditTenths = x.CreditTenths
		statement["cpd"] = map[string]any{"rule": rule.Code, "revision": rule.Revision, "body": rule.Body, "credit_tenths": x.CreditTenths}
	}
	s, err := m.Signer.Seal(c, statement)
	if err != nil {
		return k, err
	}
	k.Statement, k.Algorithm, k.KeyID, k.Signature = s.Statement, s.Algorithm, s.KeyID, s.Signature
	if k, err = core.Insert(c, "certificates", k); err != nil {
		return k, err
	}
	if k.CreditTenths > 0 {
		var provider string
		if _, err = c.Scan([]any{&provider}, `SELECT name FROM workspaces WHERE id=$1`, x.WorkspaceID); err != nil {
			return k, err
		}
		if _, err = core.Insert(c, "cpd_entries", Entry{Personal: fresh(c, "VERIFIED"), AccountID: e.AccountID, RuleID: rule.ID, CertificateID: &k.ID, Title: x.Title, Provider: provider, CreditTenths: k.CreditTenths, DoneOn: *x.EndsAt, DecidedBy: "certificate:" + k.Code}); err != nil {
			return k, err
		}
	}
	c.Audit("certificate.issued", "certificate", k.ID, map[string]any{"enrolment_id": e.ID, "kind": kind, "credit_tenths": k.CreditTenths})
	return k, errors.Join(announce(c, k), c.Notify(core.Notice{Kind: "LEARNING", Account: e.AccountID, Title: "Your certificate is ready", Message: "Open the app to see or share it.", LinkType: "certificate", Link: k.ID, Dedupe: "certificate:" + k.ID.String()}))
}

// Finish is the trainer's decision about one learner.
type Finish struct {
	Completed *bool  `json:"completed" schema:"required"`
	Note      string `json:"note" schema:"max=1000"`
}

// finish records the result. Completion follows from the records, not from
// the trainer's wish.
func (m *Module) finish(c *core.C, in Finish) (EnrolmentDetail, error) {
	e, x, err := m.taught(c, c.ID("id"))
	if err != nil {
		return EnrolmentDetail{}, err
	}
	if x.EndsAt.After(c.Now()) {
		return EnrolmentDetail{}, core.Refuse("COURSE_NOT_OVER", "Results are given after the last session.")
	}
	to := "NOT_COMPLETED"
	if *in.Completed {
		to = "COMPLETED"
		at, score, err := result(c, e.ID, x.ID)
		if err != nil {
			return EnrolmentDetail{}, err
		}
		if at < x.MinAttendance || x.PassScore != nil && (score == nil || *score < *x.PassScore) {
			return EnrolmentDetail{}, core.Refuse("REQUIREMENTS_NOT_MET", "The recorded attendance or score is below what the course requires.")
		}
	}
	if e, err = core.Transition[Enrolment](c, "enrolments", e.Base, to, core.Set{"ended_reason": in.Note}); err != nil {
		return EnrolmentDetail{}, err
	}
	if to == "COMPLETED" {
		if _, err = m.issue(c, e, x, nil); err != nil {
			return EnrolmentDetail{}, err
		}
	}
	if e.MandateID != nil {
		v, err := core.One[engagements.Mandate](c, "mandate", `mandates WHERE id=$1 FOR UPDATE`, *e.MandateID)
		if err != nil {
			return EnrolmentDetail{}, err
		}
		if v.State == "ACTIVE" { // the training was given, whatever the learner's result
			if _, err = m.Engagements.End(c, v, "COMPLETED", "The course ended.", "PROVIDER:"+c.P.Account.String()); err != nil {
				return EnrolmentDetail{}, err
			}
		}
	}
	return m.view(c, e)
}

// Amend revokes a certificate or replaces it with a corrected one.
type Amend struct {
	Name   string `json:"name" schema:"max=150"`
	Reason string `json:"reason" schema:"required,min=5,max=1000"`
}

func (m *Module) given(c *core.C) (Certificate, Enrolment, Course, error) {
	k, err := core.Lock[Certificate](c, "certificates", "certificate", c.ID("id"))
	if err != nil {
		return k, Enrolment{}, Course{}, err
	}
	e, x, err := m.taught(c, k.EnrolmentID)
	if err != nil {
		err = core.Missing("certificate")
	}
	return k, e, x, err
}

// withdraw ends a certificate, its badge and its CPD credit.
func (m *Module) withdraw(c *core.C, k Certificate, to, reason string) (Certificate, error) {
	k, err := core.Transition[Certificate](c, "certificates", k.Base, to, core.Set{"reason": reason, "badge": false})
	if err != nil {
		return k, err
	}
	if _, err = c.Exec(`UPDATE cpd_entries SET state='REVOKED',reason=$2,version=version+1,updated_at=now() WHERE certificate_id=$1 AND state='VERIFIED'`, k.ID, reason); err != nil {
		return k, err
	}
	c.Audit("certificate."+strings.ToLower(to), "certificate", k.ID, map[string]any{"reason": reason})
	return k, errors.Join(announce(c, k), c.Notify(core.Notice{Kind: "LEARNING", Account: k.AccountID, Title: "A certificate changed", Message: "Open the app for the reason.", LinkType: "certificate", Link: k.ID, Dedupe: "certificate-end:" + k.ID.String()}))
}

func (m *Module) revoke(c *core.C, in Amend) (Certificate, error) {
	k, _, _, err := m.given(c)
	if err != nil {
		return k, err
	}
	return m.withdraw(c, k, "REVOKED", in.Reason)
}

func (m *Module) correct(c *core.C, in Amend) (Certificate, error) {
	k, e, x, err := m.given(c)
	if err != nil {
		return k, err
	}
	if in.Name != "" {
		if e, err = core.Update[Enrolment](c, "enrolments", e.ID, e.Version, core.Set{"learner_name": in.Name}); err != nil {
			return k, err
		}
	}
	if k, err = m.withdraw(c, k, "SUPERSEDED", in.Reason); err != nil {
		return k, err
	}
	return m.issue(c, e, x, &k)
}

// Badge shows or hides a certificate on the learner's public profile.
type Badge struct {
	Show *bool `json:"show" schema:"required"`
}

func (m *Module) badge(c *core.C, in Badge) (Certificate, error) {
	k, err := core.One[Certificate](c, "certificate", `certificates WHERE id=$1 AND account_id=$2 FOR UPDATE`, c.ID("id"), c.P.Account)
	if err != nil {
		return k, err
	}
	if *in.Show && k.State != "VALID" {
		return k, core.Refuse("CERTIFICATE_NOT_VALID", "A withdrawn certificate cannot be shown.")
	}
	if k, err = core.Update[Certificate](c, "certificates", k.ID, k.Version, core.Set{"badge": *in.Show}); err != nil {
		return k, err
	}
	c.Audit("certificate.badge", "certificate", k.ID, map[string]any{"show": *in.Show})
	return k, announce(c, k)
}

// Verified answers whoever holds a certificate's code.
type Verified struct {
	State          string    `json:"state"`
	SignatureValid bool      `json:"signature_valid"`
	Kind           string    `json:"kind"`
	Title          string    `json:"title"`
	Provider       string    `json:"provider"`
	CreditTenths   int       `json:"credit_tenths"`
	IssuedAt       time.Time `json:"issued_at"`
	LearnerName    string    `json:"learner_name,omitempty"`
	Licence        bool      `json:"licence"`
	Notice         string    `json:"notice"`
}

// Code carries a certificate code; it stays out of addresses and logs.
type Code struct {
	Code string `json:"code" schema:"required,min=10,max=100"`
}

func verify(c *core.C, in Code) (Verified, error) {
	k, err := core.One[Certificate](c, "certificate", `certificates WHERE code=$1`, strings.ToUpper(strings.TrimSpace(in.Code)))
	if err != nil {
		return Verified{}, err
	}
	v := Verified{State: k.State, Kind: k.Kind, Title: k.Title, CreditTenths: k.CreditTenths, IssuedAt: k.CreatedAt, Notice: notice}
	if v.SignatureValid, err = (reports.Seal{Statement: k.Statement, Algorithm: k.Algorithm, KeyID: k.KeyID, Signature: k.Signature}).Valid(c); err != nil {
		return v, err
	}
	if k.State != "VALID" {
		v.CreditTenths = 0
	}
	_, err = c.Scan([]any{&v.Provider, &v.LearnerName}, `SELECT w.name,CASE WHEN $3 THEN e.learner_name ELSE '' END FROM workspaces w,enrolments e WHERE w.id=$1 AND e.id=$2`, k.WorkspaceID, k.EnrolmentID, k.Badge)
	return v, err
}

// Sweep releases unpaid places, confirms paid ones and reminds learners.
func (m *Module) Sweep(c *core.C) error {
	list, err := core.All[Enrolment](c, `enrolments e WHERE state='PAYMENT_DUE' AND (hold_until<$1 OR EXISTS(SELECT 1 FROM charges x WHERE x.id=e.charge_id AND x.state IN ('PAID','PAID_EXTERNAL','CANCELLED','FAILED'))) ORDER BY id LIMIT 200`, c.Now())
	if err != nil {
		return err
	}
	var failed []error
	for _, e := range list {
		failed = append(failed, c.InTx(func() error {
			if _, err := core.One[Course](c, "course", `courses WHERE id=$1 FOR UPDATE`, e.CourseID); err != nil {
				return err
			}
			e, err := core.One[Enrolment](c, "enrolment", `enrolments WHERE id=$1 FOR UPDATE`, e.ID)
			if err == nil {
				_, err = m.follow(c, e)
			}
			return err
		}))
	}
	failed = append(failed, c.InTx(func() error {
		type soon struct {
			ID      ids.ID `json:"id"`
			Account ids.ID `json:"account_id"`
		}
		list, err := core.All[soon](c, `(SELECT e.id,e.account_id FROM enrolments e JOIN courses x ON x.id=e.course_id WHERE e.state='ENROLLED' AND x.state='PUBLISHED' AND x.starts_at BETWEEN $1::timestamptz AND $1::timestamptz+interval '1 day' AND NOT EXISTS(SELECT 1 FROM notices n WHERE n.dedupe_key='course-soon:'||e.id) ORDER BY e.id LIMIT 200) q`, c.Now())
		if err != nil {
			return err
		}
		for _, x := range list {
			if err = c.Notify(core.Notice{Kind: "LEARNING", Account: x.Account, Title: "Your course starts within a day", Message: "Open the app for the schedule.", LinkType: "enrolment", Link: x.ID, Dedupe: "course-soon:" + x.ID.String()}); err != nil {
				return err
			}
		}
		return nil
	}), m.remind(c))
	return errors.Join(failed...)
}
