// Package quality keeps reviews, complaints and protected reports. This
// platform's decisions are not decisions of a regulator, and an allegation
// is shown as an allegation until somebody independent decided it.
package quality

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/engagements"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/evidence"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

func init() {
	core.Machine("reviews", "PUBLISHED>HIDDEN,HIDDEN>PUBLISHED,PUBLISHED>WITHDRAWN,WITHDRAWN>PUBLISHED")
	core.Machine("complaints", "OPEN>ANSWERED,OPEN>WITHDRAWN,OPEN>ESCALATED,ANSWERED>RESOLVED,ANSWERED>WITHDRAWN,ANSWERED>ESCALATED,ESCALATED>UPHELD,ESCALATED>DISMISSED,UPHELD>DISMISSED,DISMISSED>UPHELD")
	core.Machine("challenges", "OPEN>UPHELD,OPEN>REJECTED")
	core.Machine("protected_reports", "RECEIVED>UNDER_REVIEW,RECEIVED>CLOSED,UNDER_REVIEW>CLOSED")
}

var (
	// ComplaintChanged tells the client's service where a complaint stands.
	ComplaintChanged = core.Event("professional.complaint.changed.v1", "complaint", map[string]any{"complaint_id": core.UUID, "mandate_id": core.UUID, "workspace_id": core.UUID, "party_domain": core.Str, "party_id": core.NUUID, "party_org": core.NUUID, "state": core.Str})
	// ReputationChanged announces the public figures of a practice.
	ReputationChanged = core.Event("professional.reputation.changed.v1", "workspace", map[string]any{"workspace_id": core.UUID, "completed": core.Int, "rating_count": core.Int, "rating_sum": core.Int, "upheld_complaints": core.Int})
)

// Module runs quality. Limit bounds anonymous reports.
type Module struct {
	Evidence *evidence.Module
	Limit    func(*core.C, string) error
}

// who is the client side of a record.
type who struct {
	PartyDomain string  `json:"party_domain"`
	PartyID     *ids.ID `json:"party_id"`
	PartyOrg    *ids.ID `json:"party_org"`
	ClientID    ids.ID  `json:"client_id"`
}

func client(v engagements.Mandate) who {
	return who{v.PartyDomain, v.PartyID, v.PartyOrg, v.ClientID}
}

// Scores rate five aspects from 1 to 5.
type Scores struct {
	Communication   int `json:"communication" schema:"required,min=1,max=5"`
	Timeliness      int `json:"timeliness" schema:"required,min=1,max=5"`
	Clarity         int `json:"clarity" schema:"required,min=1,max=5"`
	Professionalism int `json:"professionalism" schema:"required,min=1,max=5"`
	Quality         int `json:"quality" schema:"required,min=1,max=5"`
}

// Review is a client's opinion of finished work.
type Review struct {
	core.Base
	who
	Scores
	MandateID   ids.ID     `json:"mandate_id"`
	Service     string     `json:"service"`
	Revision    int        `json:"revision"`
	Comment     string     `json:"comment"`
	ShowComment bool       `json:"show_comment"`
	Reply       string     `json:"reply"`
	RepliedBy   *ids.ID    `json:"replied_by"`
	RepliedAt   *time.Time `json:"replied_at"`
}

// ReviewInput writes or rewrites a review.
type ReviewInput struct {
	Scores
	Comment     string `json:"comment" schema:"max=2000"`
	ShowComment bool   `json:"show_comment"`
}

func ended(v engagements.Mandate) bool {
	return v.ProviderAcceptedAt != nil && slices.Contains([]string{"COMPLETED", "TERMINATED", "EXPIRED", "CLOSED"}, v.State)
}

// review stores the one review of a mandate. A second one is a new version.
func (m *Module) review(c *core.C, p engagements.Party, in ReviewInput) (Review, error) {
	v, err := engagements.ForParty(c, p, c.ID("id"), true)
	if err != nil {
		return Review{}, err
	}
	if !ended(v) {
		return Review{}, core.Refuse("NOT_ELIGIBLE_TO_REVIEW", "You can review work after the mandate has ended.")
	}
	if p.Domain == platform.DomainProfessionalServices {
		if own, err := c.Exists(`workspace_memberships WHERE workspace_id=$1 AND account_id=$2`, v.WorkspaceID, p.ID); err != nil || own {
			return Review{}, errors.Join(err, core.Denied("SELF_REVIEW", "You cannot review a practice you belong to."))
		}
	}
	if private, err := c.Exists(`service_requests WHERE id=$1 AND confidential`, v.RequestID); err != nil {
		return Review{}, err
	} else if private {
		in.ShowComment = false // confidential work is never described in public
	}
	r, err := core.One[Review](c, "review", `reviews WHERE mandate_id=$1 FOR UPDATE`, v.ID)
	set := core.Set{"communication": in.Communication, "timeliness": in.Timeliness, "clarity": in.Clarity, "professionalism": in.Professionalism, "quality": in.Quality, "comment": in.Comment, "show_comment": in.ShowComment}
	switch {
	case core.Code(err) == "REVIEW_NOT_FOUND":
		r, err = core.Insert(c, "reviews", Review{Base: core.Base{ID: ids.New(), WorkspaceID: v.WorkspaceID, State: "PUBLISHED"}, who: client(v), Scores: in.Scores, MandateID: v.ID, Service: v.Service, Revision: 1, Comment: in.Comment, ShowComment: in.ShowComment})
	case err != nil:
		return r, err
	case r.State == "HIDDEN":
		return r, core.Refuse("REVIEW_HIDDEN", "This review was hidden by a decision. You can object to it.")
	default:
		if open, err := c.Exists(`challenges WHERE subject_id=$1 AND state='OPEN'`, r.ID); err != nil || open {
			return r, errors.Join(err, core.Refuse("REVIEW_CHALLENGED", "This review is being checked and cannot change now."))
		}
		set["revision"] = r.Revision + 1
		if r.State == "WITHDRAWN" {
			r, err = core.Transition[Review](c, "reviews", r.Base, "PUBLISHED", set)
		} else {
			r, err = core.Update[Review](c, "reviews", r.ID, r.Version, set)
		}
	}
	if err != nil {
		return r, err
	}
	body, _ := json.Marshal(in)
	if _, err = c.Exec(`INSERT INTO review_versions(review_id,revision,content,author) VALUES($1,$2,$3,$4)`, r.ID, r.Revision, body, p.Name()); err != nil {
		return r, err
	}
	c.Audit("review.written", "review", r.ID, map[string]any{"revision": r.Revision, "by": p.Name()})
	return r, errors.Join(count(c, r.WorkspaceID), tell(c, v, "A client reviewed your work", "review", r.ID, "review:"+r.ID.String()+":"+itoa(r.Revision)))
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

func tell(c *core.C, v engagements.Mandate, title, kind string, id ids.ID, key string) error {
	return c.Notify(core.Notice{Kind: "QUALITY", Account: v.LeadID, Workspace: v.WorkspaceID, Title: title, Message: "Open the app to see it.", LinkType: kind, Link: id, Dedupe: key})
}

// count rebuilds the public figures from the records themselves, so they
// cannot drift and nobody can set them.
func count(c *core.C, workspace ids.ID) error {
	var done, n, upheld int
	var sum int64
	if _, err := c.Scan([]any{&done, &sum, &n, &upheld}, `INSERT INTO reputations(workspace_id,rating_sum,rating_count,upheld_complaints)
 SELECT $1,coalesce(sum(communication+timeliness+clarity+professionalism+quality),0),count(*),(SELECT count(*) FROM complaints WHERE workspace_id=$1 AND state='UPHELD') FROM reviews WHERE workspace_id=$1 AND state='PUBLISHED'
 ON CONFLICT (workspace_id) DO UPDATE SET rating_sum=excluded.rating_sum,rating_count=excluded.rating_count,upheld_complaints=excluded.upheld_complaints RETURNING completed,rating_sum,rating_count,upheld_complaints`, workspace); err != nil {
		return err
	}
	return c.Emit(ReputationChanged, "workspace", workspace, map[string]any{"workspace_id": workspace, "completed": done, "rating_count": n, "rating_sum": sum, "upheld_complaints": upheld})
}

func (m *Module) withdrawReview(c *core.C, p engagements.Party, _ core.None) (Review, error) {
	v, err := engagements.ForParty(c, p, c.ID("id"), true)
	if err != nil {
		return Review{}, err
	}
	r, err := core.One[Review](c, "review", `reviews WHERE mandate_id=$1 FOR UPDATE`, v.ID)
	if err != nil {
		return r, err
	}
	if r, err = core.Transition[Review](c, "reviews", r.Base, "WITHDRAWN", nil); err != nil {
		return r, err
	}
	return r, count(c, r.WorkspaceID)
}

// Public is a review as anybody may see it: no client, mandate or property.
type Public struct {
	Scores
	Service   string    `json:"service"`
	Comment   string    `json:"comment"`
	Reply     string    `json:"reply"`
	Month     string    `json:"month"`
	CreatedAt time.Time `json:"-"`
	ID        ids.ID    `json:"id"`
}

func (m *Module) public(c *core.C) (core.Page[Public], error) {
	page, err := core.List[Review](c, "reviews", `workspace_id=$1 AND state='PUBLISHED'`, c.ID("id"))
	out := core.Page[Public]{Items: []Public{}, NextCursor: page.NextCursor}
	for _, r := range page.Items {
		v := Public{ID: r.ID, Scores: r.Scores, Service: r.Service, Month: r.CreatedAt.Format("2006-01")}
		if r.ShowComment {
			v.Comment, v.Reply = r.Comment, r.Reply
		}
		out.Items = append(out.Items, v)
	}
	return out, err
}

// Text is a short answer.
type Text struct {
	Text string `json:"text" schema:"required,min=5,max=2000"`
}

func (m *Module) reply(c *core.C, in Text) (Review, error) {
	r, err := core.Lock[Review](c, "reviews", "review", c.ID("id"))
	if err != nil {
		return r, err
	}
	if r.State != "PUBLISHED" || r.Reply != "" {
		return r, core.Refuse("ALREADY_ANSWERED", "A published review gets one reply.")
	}
	c.Audit("review.answered", "review", r.ID, nil)
	return core.Update[Review](c, "reviews", r.ID, r.Version, core.Set{"reply": in.Text, "replied_by": c.P.Account, "replied_at": c.Now()})
}

// Challenge asks an independent person to look at a review or a decision.
type Challenge struct {
	core.Base
	SubjectType    string `json:"subject_type"`
	SubjectID      ids.ID `json:"subject_id"`
	SubjectVersion int64  `json:"subject_version"`
	Side           string `json:"side"`
	Reason         string `json:"reason"`
	Statement      string `json:"statement"`
	RaisedBy       string `json:"raised_by"`
}

// Objection is the text of a challenge.
type Objection struct {
	Reason    string `json:"reason" schema:"required,enum=FACTUALLY_WRONG|CONFIDENTIAL|ABUSIVE|NOT_A_CLIENT|WRONG_DECISION|NEW_EVIDENCE"`
	Statement string `json:"statement" schema:"required,min=20,max=3000"`
}

func challenge(c *core.C, kind string, b core.Base, side, by string, in Objection) (Challenge, error) {
	v, err := core.Insert(c, "challenges", Challenge{Base: core.Base{ID: ids.New(), WorkspaceID: b.WorkspaceID, State: "OPEN"}, SubjectType: kind, SubjectID: b.ID, SubjectVersion: b.Version, Side: side, Reason: in.Reason, Statement: in.Statement, RaisedBy: by})
	c.Audit("quality.challenged", strings.ToLower(kind), b.ID, map[string]any{"challenge_id": v.ID, "side": side, "reason": in.Reason})
	return v, err
}

// objectReview is the practice's challenge. The review stays visible until
// somebody independent decides.
func (m *Module) objectReview(c *core.C, in Objection) (Challenge, error) {
	r, err := core.Lock[Review](c, "reviews", "review", c.ID("id"))
	if err != nil {
		return Challenge{}, err
	}
	if r.State != "PUBLISHED" {
		return Challenge{}, core.Refuse("REVIEW_NOT_PUBLISHED", "Only a published review can be challenged.")
	}
	return challenge(c, "REVIEW", r.Base, "PROVIDER", c.P.Account.String(), in)
}

func (m *Module) partyObjectReview(c *core.C, p engagements.Party, in Objection) (Challenge, error) {
	v, err := engagements.ForParty(c, p, c.ID("id"), false)
	if err != nil {
		return Challenge{}, err
	}
	r, err := core.One[Review](c, "review", `reviews WHERE mandate_id=$1 FOR UPDATE`, v.ID)
	if err != nil {
		return Challenge{}, err
	}
	if r.State != "HIDDEN" {
		return Challenge{}, core.Refuse("REVIEW_NOT_HIDDEN", "Your review was not hidden.")
	}
	return challenge(c, "REVIEW", r.Base, "CLIENT", p.Name(), in)
}

// Complaint is a client's grievance about a mandate.
type Complaint struct {
	core.Base
	who
	MandateID   ids.ID     `json:"mandate_id"`
	Kind        string     `json:"kind"`
	Statement   string     `json:"statement"`
	Wanted      string     `json:"wanted"`
	EvidenceIDs []ids.ID   `json:"evidence_ids"`
	RespondBy   time.Time  `json:"respond_by"`
	Response    string     `json:"response"`
	Proposal    string     `json:"proposal"`
	RespondedBy *ids.ID    `json:"responded_by"`
	RespondedAt *time.Time `json:"responded_at"`
	Resolution  string     `json:"resolution"`
	ClosedAt    *time.Time `json:"closed_at"`
}

// ClientComplaint includes the client side's own appeal status. A
// dismissal can only be challenged once, including across devices.
type ClientComplaint struct {
	Complaint
	AppealState *string `json:"appeal_state"`
}

// ComplaintInput opens a complaint.
type ComplaintInput struct {
	Kind        string   `json:"kind" schema:"required,enum=SERVICE|DELAY|BILLING|CONDUCT|CONFLICT_OF_INTEREST|CONFIDENTIALITY|REPORT_QUALITY|OTHER"`
	Statement   string   `json:"statement" schema:"required,min=20,max=5000"`
	Wanted      string   `json:"wanted" schema:"required,min=5,max=1000"`
	EvidenceIDs []ids.ID `json:"evidence_ids" schema:"items=30"`
}

const answerDays = 7

func (m *Module) complain(c *core.C, p engagements.Party, in ComplaintInput) (Complaint, error) {
	v, err := engagements.ForParty(c, p, c.ID("id"), true)
	if err != nil {
		return Complaint{}, err
	}
	if v.ProviderAcceptedAt == nil {
		return Complaint{}, core.Refuse("NO_ENGAGEMENT", "There was no engagement to complain about.")
	}
	for _, id := range in.EvidenceIDs {
		if ok, err := c.Exists(`evidence_items WHERE id=$1 AND mandate_id=$2 AND client_visible`, id, v.ID); err != nil || !ok {
			return Complaint{}, errors.Join(err, core.Missing("document"))
		}
	}
	if in.EvidenceIDs == nil {
		in.EvidenceIDs = []ids.ID{}
	}
	complainant := client(v)
	// A manager may only settle or appeal a complaint made for its
	// mandate, never the independent principal's own complaint.
	if p.Domain == platform.DomainPropertyManager && !p.Org.IsZero() {
		complainant.PartyDomain, complainant.PartyID, complainant.PartyOrg = string(p.Domain), &p.ID, &p.Org
		if v.PartyDomain != string(p.Domain) {
			found, err := c.Scan([]any{&complainant.ClientID}, `SELECT client_id FROM service_requests WHERE id=$1 AND party_domain=$2 AND party_org=$3 AND workspace_id=$4`, v.RequestID, p.Domain, p.Org, v.WorkspaceID)
			if err != nil {
				return Complaint{}, err
			}
			if !found {
				return Complaint{}, core.Missing("request")
			}
		}
	}
	x, err := core.Insert(c, "complaints", Complaint{Base: core.Base{ID: ids.New(), WorkspaceID: v.WorkspaceID, State: "OPEN"}, who: complainant, MandateID: v.ID, Kind: in.Kind, Statement: in.Statement, Wanted: in.Wanted, EvidenceIDs: in.EvidenceIDs, RespondBy: c.Now().AddDate(0, 0, answerDays)})
	if err != nil {
		return x, err
	}
	c.Audit("complaint.opened", "complaint", x.ID, map[string]any{"kind": x.Kind, "by": p.Name()})
	return x, errors.Join(m.Evidence.Keep(c, v, "A complaint is open.", "complaint:"+x.ID.String(), p.Name()), tell(c, v, "A client complained; please answer within a week", "complaint", x.ID, "complaint:"+x.ID.String()), m.changed(c, x))
}

func (m *Module) changed(c *core.C, x Complaint) error {
	return c.Emit(ComplaintChanged, "complaint", x.ID, map[string]any{"complaint_id": x.ID, "mandate_id": x.MandateID, "workspace_id": x.WorkspaceID, "party_domain": x.PartyDomain, "party_id": x.PartyID, "party_org": x.PartyOrg, "state": x.State})
}

func ofParty(c *core.C, p engagements.Party, id ids.ID, lock bool) (Complaint, error) {
	cond, args := p.Match(2)
	q := `complaints WHERE id=$1 AND ` + cond
	if lock {
		q += " FOR UPDATE"
	}
	return core.One[Complaint](c, "complaint", q, append([]any{id}, args...)...)
}

// Response answers a complaint with a proposal.
type Response struct {
	Version  int64  `json:"version" schema:"required,min=1"`
	Response string `json:"response" schema:"required,min=20,max=5000"`
	Proposal string `json:"proposal" schema:"required,min=5,max=2000"`
}

func (m *Module) respond(c *core.C, in Response) (Complaint, error) {
	x, err := core.Lock[Complaint](c, "complaints", "complaint", c.ID("id"))
	if err != nil {
		return x, err
	}
	if err = core.Expect(x.Version, in.Version); err != nil {
		return x, err
	}
	if c.P.Kind == "FIRM" {
		// A colleague answers for the person the complaint is about.
		about, err := c.Exists(`mandate_members WHERE mandate_id=$1 AND account_id=$2 AND role='LEAD'`, x.MandateID, c.P.Account)
		if err != nil {
			return x, err
		}
		others, err := c.Exists(`workspace_memberships WHERE workspace_id=$1 AND account_id<>$2 AND state='ACTIVE' AND roles && $3`, x.WorkspaceID, c.P.Account, []string{core.RoleProprietor, core.RoleLead})
		if err != nil {
			return x, err
		}
		if about && others {
			return x, core.Denied("SECOND_PERSON_REQUIRED", "Someone other than the lead of the mandate must answer.")
		}
	}
	if x, err = core.Transition[Complaint](c, "complaints", x.Base, "ANSWERED", core.Set{"response": in.Response, "proposal": in.Proposal, "responded_by": c.P.Account, "responded_at": c.Now()}); err != nil {
		return x, err
	}
	c.Audit("complaint.answered", "complaint", x.ID, nil)
	return x, errors.Join(engagements.TellClient(c, x.ClientID, "Your complaint was answered", "complaint", x.ID, "complaint-answer:"+x.ID.String()), m.changed(c, x))
}

// Settle is the client's reaction.
type Settle struct {
	Version int64  `json:"version" schema:"required,min=1"`
	Action  string `json:"action" schema:"required,enum=ACCEPT|WITHDRAW|ESCALATE"`
	Note    string `json:"note" schema:"max=2000"`
}

func (m *Module) settle(c *core.C, p engagements.Party, in Settle) (Complaint, error) {
	x, err := ofParty(c, p, c.ID("id"), true)
	if err != nil {
		return x, err
	}
	if err = core.Expect(x.Version, in.Version); err != nil {
		return x, err
	}
	to := map[string]string{"ACCEPT": "RESOLVED", "WITHDRAW": "WITHDRAWN", "ESCALATE": "ESCALATED"}[in.Action]
	if to == "ESCALATED" && x.State == "OPEN" && x.RespondBy.After(c.Now()) {
		return x, core.Refuse("ANSWER_PENDING", "The professional still has time to answer.")
	}
	set := core.Set{"resolution": in.Note}
	if to != "ESCALATED" {
		set["closed_at"] = c.Now()
	}
	if to == "RESOLVED" {
		set["resolution"] = "Accepted: " + x.Proposal
	}
	if x, err = core.Transition[Complaint](c, "complaints", x.Base, to, set); err != nil {
		return x, err
	}
	c.Audit("complaint."+strings.ToLower(to), "complaint", x.ID, map[string]any{"by": p.Name()})
	if to != "ESCALATED" { // settled between the parties; nothing is left to decide
		if err = m.Evidence.LetGo(c, x.MandateID, "complaint:"+x.ID.String(), p.Name()); err != nil {
			return x, err
		}
	}
	v, err := core.One[engagements.Mandate](c, "mandate", `mandates WHERE id=$1`, x.MandateID)
	if err != nil {
		return x, err
	}
	return x, errors.Join(tell(c, v, "A complaint moved on ("+strings.ToLower(to)+")", "complaint", x.ID, "complaint:"+x.ID.String()+":"+to), m.changed(c, x))
}

func (m *Module) appeal(c *core.C, x Complaint, side, by string, in Objection) (Challenge, error) {
	if x.State != map[string]string{"PROVIDER": "UPHELD", "CLIENT": "DISMISSED"}[side] {
		return Challenge{}, core.Refuse("NOTHING_TO_APPEAL", "Only a decision against you can be appealed.")
	}
	return challenge(c, "COMPLAINT", x.Base, side, by, in)
}

// Handover moves a client's own documents and delivered reports to the
// professional who takes over.
type Handover struct {
	ID          ids.ID    `json:"id"`
	FromMandate ids.ID    `json:"from_mandate"`
	ToMandate   ids.ID    `json:"to_mandate"`
	Reason      string    `json:"reason"`
	OrderedBy   string    `json:"ordered_by"`
	EvidenceIDs []ids.ID  `json:"evidence_ids"`
	ReportIDs   []ids.ID  `json:"report_ids"`
	CreatedAt   time.Time `json:"created_at"`
}

// HandoverInput names exactly what the successor receives.
type HandoverInput struct {
	ToMandate   ids.ID   `json:"to_mandate" schema:"required"`
	Reason      string   `json:"reason" schema:"required,min=5,max=1000"`
	EvidenceIDs []ids.ID `json:"evidence_ids" schema:"items=200"`
	ReportIDs   []ids.ID `json:"report_ids" schema:"items=100"`
}

func (m *Module) handOver(c *core.C, p engagements.Party, in HandoverInput) (Handover, error) {
	from, err := engagements.ForParty(c, p, c.ID("id"), true)
	if err != nil {
		return Handover{}, err
	}
	to, err := engagements.ForParty(c, p, in.ToMandate, true)
	if err != nil {
		return Handover{}, err
	}
	if from.ID == to.ID || !ended(from) || to.State != "ACTIVE" {
		return Handover{}, core.Refuse("NOT_READY_FOR_HANDOVER", "End the old mandate and agree the new one first.")
	}
	for _, id := range in.ReportIDs {
		if ok, err := c.Exists(`reports WHERE id=$1 AND mandate_id=$2 AND delivered_at IS NOT NULL`, id, from.ID); err != nil || !ok {
			return Handover{}, errors.Join(err, core.Missing("report"))
		}
	}
	if in.EvidenceIDs == nil {
		in.EvidenceIDs = []ids.ID{}
	}
	if in.ReportIDs == nil {
		in.ReportIDs = []ids.ID{}
	}
	if err = m.Evidence.HandOver(c, from, to, in.EvidenceIDs, p.Name()); err != nil {
		return Handover{}, err
	}
	h, err := core.Insert(c, "handovers", Handover{ID: ids.New(), FromMandate: from.ID, ToMandate: to.ID, Reason: in.Reason, OrderedBy: p.Name(), EvidenceIDs: in.EvidenceIDs, ReportIDs: in.ReportIDs})
	if err != nil {
		return h, err
	}
	c.Audit("mandate.handed_over", "mandate", from.ID, map[string]any{"to_mandate": to.ID, "evidence": len(in.EvidenceIDs), "reports": len(in.ReportIDs), "by": p.Name()})
	return h, errors.Join(tell(c, to, "A client gave you the file of a previous professional", "mandate", to.ID, "handover:"+h.ID.String()), tell(c, from, "Your client gave a copy of the file to a successor", "mandate", from.ID, "handover-from:"+h.ID.String()))
}

// Report is a protected report. Nobody it is about ever learns of it here.
type Report struct {
	core.Base
	Kind        string  `json:"kind"`
	Subject     string  `json:"subject"`
	ReportID    *ids.ID `json:"report_id"`
	Statement   string  `json:"statement"`
	Contact     string  `json:"contact"`
	ReceiptHash string  `json:"receipt_hash,omitempty"`
	Outcome     string  `json:"outcome"`
}

// ReportInput needs no name, account or proof.
type ReportInput struct {
	Kind        string  `json:"kind" schema:"required,enum=FORGED_DOCUMENT|IMPERSONATION|BRIBERY|UNSAFE_PROPERTY|CONFLICT_OF_INTEREST|MONEY_LAUNDERING|HARASSMENT|OTHER"`
	Subject     string  `json:"subject" schema:"required,min=3,max=300"`
	WorkspaceID *ids.ID `json:"workspace_id"`
	ReportID    *ids.ID `json:"report_id"`
	Statement   string  `json:"statement" schema:"required,min=20,max=5000"`
	Contact     string  `json:"contact" schema:"max=200"`
}

// Receipt is the only way back to a protected report.
type Receipt struct {
	Receipt string `json:"receipt" schema:"required,min=40,max=80"`
	Notice  string `json:"notice,omitempty"`
}

func (m *Module) file(c *core.C, in ReportInput) (Receipt, error) {
	if m.Limit != nil {
		if err := m.Limit(c, "protected-report"); err != nil {
			return Receipt{}, err
		}
	}
	token := security.RandomToken(32)
	err := c.InTx(func() error {
		r := Report{Base: core.Base{ID: ids.New(), State: "RECEIVED"}, Kind: in.Kind, Subject: in.Subject, ReportID: in.ReportID, Statement: in.Statement, Contact: in.Contact, ReceiptHash: security.SHA256Hex([]byte(token))}
		if in.WorkspaceID != nil {
			r.WorkspaceID = *in.WorkspaceID
		}
		_, err := core.Insert(c, "protected_reports", r)
		return err
	})
	return Receipt{Receipt: token, Notice: "Keep this receipt. It is the only way to follow this report, and we cannot recover it. If someone is in danger, call the emergency services."}, err
}

// Followed is what a reporter sees.
type Followed struct {
	State    string    `json:"state"`
	Outcome  string    `json:"outcome"`
	Messages []Message `json:"messages"`
}

// Message belongs to a protected report.
type Message struct {
	ID        ids.ID    `json:"id"`
	ReportID  ids.ID    `json:"report_id"`
	Side      string    `json:"side"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
}

// Follow reads a report by its receipt and may add to it.
type Follow struct {
	Receipt string `json:"receipt" schema:"required,min=40,max=80"`
	Message string `json:"message" schema:"max=3000"`
}

func talk(c *core.C, id ids.ID) ([]Message, error) {
	l, err := core.All[Message](c, `protected_messages WHERE report_id=$1 ORDER BY id LIMIT 500`, id)
	if l == nil {
		l = []Message{}
	}
	return l, err
}

func (m *Module) follow(c *core.C, in Follow) (Followed, error) {
	r, err := core.One[Report](c, "report", `protected_reports WHERE receipt_hash=$1`, security.SHA256Hex([]byte(in.Receipt)))
	if err != nil {
		return Followed{}, err
	}
	if in.Message != "" {
		if m.Limit != nil {
			if err = m.Limit(c, "protected-report"); err != nil {
				return Followed{}, err
			}
		}
		if err = c.InTx(func() error {
			_, err := core.Insert(c, "protected_messages", Message{ID: ids.New(), ReportID: r.ID, Side: "REPORTER", Body: in.Message})
			return err
		}); err != nil {
			return Followed{}, err
		}
	}
	l, err := talk(c, r.ID)
	return Followed{r.State, r.Outcome, l}, err
}

// Decision is an administrator's exact, attributable decision.
type Decision struct {
	ID                 ids.ID    `json:"id"`
	SubjectType        string    `json:"subject_type"`
	SubjectID          ids.ID    `json:"subject_id"`
	SubjectVersion     int64     `json:"subject_version"`
	Outcome            string    `json:"outcome"`
	Reason             string    `json:"reason"`
	DecidedBy          ids.ID    `json:"decided_by"`
	DecisionReference  string    `json:"decision_reference"`
	Regulator          string    `json:"regulator"`
	RegulatorReference string    `json:"regulator_reference"`
	CreatedAt          time.Time `json:"created_at"`
}

// DecisionInput decides one version of a subject.
type DecisionInput struct {
	SubjectType        string `json:"subject_type" schema:"required,enum=CHALLENGE|COMPLAINT|PROTECTED_REPORT"`
	SubjectID          ids.ID `json:"subject_id" schema:"required"`
	SubjectVersion     int64  `json:"subject_version" schema:"required,min=1"`
	Outcome            string `json:"outcome" schema:"required,enum=UPHELD|REJECTED|DISMISSED|UNDER_REVIEW|CLOSED|REFERRED"`
	Reason             string `json:"reason" schema:"required,min=20,max=3000"`
	DecisionReference  string `json:"decision_reference" schema:"required,min=3,max=100"`
	Regulator          string `json:"regulator" schema:"max=200"`
	RegulatorReference string `json:"regulator_reference" schema:"max=200"`
	Message            string `json:"message" schema:"max=3000"` // to the reporter
}

func (m *Module) decide(c *core.C, in DecisionInput) (Decision, error) {
	d := Decision{ID: ids.New(), SubjectType: in.SubjectType, SubjectID: in.SubjectID, SubjectVersion: in.SubjectVersion, Outcome: in.Outcome, Reason: in.Reason, DecidedBy: c.P.Delegated.ActorID, DecisionReference: in.DecisionReference, Regulator: in.Regulator, RegulatorReference: in.RegulatorReference}
	if d.DecidedBy.IsZero() || c.P.Delegated.ActorDomain != platform.DomainAdmin {
		return d, core.Denied("ADMINISTRATOR_REQUIRED", "A decision names the administrator who made it.")
	}
	if in.Outcome == "REFERRED" && in.Regulator == "" {
		return d, core.Bad("REGULATOR_REQUIRED", "Name the regulator.")
	}
	d, err := core.Insert(c, "quality_decisions", d)
	if err != nil {
		return d, err
	}
	switch in.SubjectType {
	case "CHALLENGE":
		err = m.decideChallenge(c, in)
	case "COMPLAINT":
		x, e := core.One[Complaint](c, "complaint", `complaints WHERE id=$1 FOR UPDATE`, in.SubjectID)
		if err = errors.Join(e, core.Expect(x.Version, in.SubjectVersion)); err != nil {
			return d, err
		}
		if in.Outcome == "REFERRED" {
			break // the regulator decides about the profession; the complaint stays open here
		}
		if in.Outcome != "UPHELD" && in.Outcome != "DISMISSED" || x.State != "ESCALATED" {
			return d, core.Bad("INVALID_OUTCOME", "An escalated complaint is upheld or dismissed.")
		}
		err = m.close(c, x, in.Outcome, in.Reason)
	case "PROTECTED_REPORT":
		err = m.decideReport(c, in)
	}
	c.Audit("quality.decided", strings.ToLower(in.SubjectType), in.SubjectID, map[string]any{"outcome": in.Outcome, "decision_reference": in.DecisionReference, "decided_by": d.DecidedBy})
	return d, err
}

func (m *Module) close(c *core.C, x Complaint, to, reason string) error {
	x, err := core.Transition[Complaint](c, "complaints", x.Base, to, core.Set{"resolution": reason, "closed_at": c.Now()})
	if err != nil {
		return err
	}
	v, err := core.One[engagements.Mandate](c, "mandate", `mandates WHERE id=$1`, x.MandateID)
	if err != nil {
		return err
	}
	key := "complaint-decided:" + x.ID.String() + ":" + itoa(int(x.Version))
	return errors.Join(count(c, x.WorkspaceID), tell(c, v, "A complaint was decided", "complaint", x.ID, key), engagements.TellClient(c, x.ClientID, "Your complaint was decided", "complaint", x.ID, key+":c"), m.changed(c, x))
}

func (m *Module) decideChallenge(c *core.C, in DecisionInput) error {
	q, err := core.One[Challenge](c, "challenge", `challenges WHERE id=$1 FOR UPDATE`, in.SubjectID)
	if err = errors.Join(err, core.Expect(q.Version, in.SubjectVersion)); err != nil {
		return err
	}
	if in.Outcome != "UPHELD" && in.Outcome != "REJECTED" {
		return core.Bad("INVALID_OUTCOME", "A challenge is upheld or rejected.")
	}
	if q, err = core.Transition[Challenge](c, "challenges", q.Base, in.Outcome, nil); err != nil || in.Outcome == "REJECTED" {
		return err
	}
	if q.SubjectType == "COMPLAINT" {
		x, err := core.One[Complaint](c, "complaint", `complaints WHERE id=$1 FOR UPDATE`, q.SubjectID)
		if err != nil {
			return err
		}
		return m.close(c, x, map[string]string{"PROVIDER": "DISMISSED", "CLIENT": "UPHELD"}[q.Side], in.Reason)
	}
	r, err := core.One[Review](c, "review", `reviews WHERE id=$1 FOR UPDATE`, q.SubjectID)
	if err != nil {
		return err
	}
	if r, err = core.Transition[Review](c, "reviews", r.Base, map[string]string{"PROVIDER": "HIDDEN", "CLIENT": "PUBLISHED"}[q.Side], nil); err != nil {
		return err
	}
	return errors.Join(count(c, r.WorkspaceID), engagements.TellClient(c, r.ClientID, "A decision was made about your review", "review", r.ID, "review-decided:"+q.ID.String()))
}

func (m *Module) decideReport(c *core.C, in DecisionInput) error {
	r, err := core.One[Report](c, "report", `protected_reports WHERE id=$1 FOR UPDATE`, in.SubjectID)
	if err = errors.Join(err, core.Expect(r.Version, in.SubjectVersion)); err != nil {
		return err
	}
	to := map[string]string{"UNDER_REVIEW": "UNDER_REVIEW", "CLOSED": "CLOSED", "REFERRED": "CLOSED"}[in.Outcome]
	if to == "" {
		return core.Bad("INVALID_OUTCOME", "A protected report is reviewed, closed or referred.")
	}
	if _, err = core.Transition[Report](c, "protected_reports", r.Base, to, core.Set{"outcome": in.Outcome}); err != nil || in.Message == "" {
		return err
	}
	_, err = core.Insert(c, "protected_messages", Message{ID: ids.New(), ReportID: r.ID, Side: "ADMIN", Body: in.Message})
	return err
}

// ReportDetail is a protected report for the administrator.
type ReportDetail struct {
	Report
	Messages []Message `json:"messages"`
}

// Performance is measured from records of this service, not from opinions.
type Performance struct {
	From              string    `json:"from"`
	To                string    `json:"to"`
	Source            string    `json:"source"`
	ActiveMandates    int       `json:"active_mandates"`
	Completed         int       `json:"completed"`
	CompletedLate     int       `json:"completed_late"`
	OverdueNow        int       `json:"overdue_now"`
	ReportsSigned     int       `json:"reports_signed"`
	ReportsCorrected  int       `json:"reports_corrected"`
	ReportsWithdrawn  int       `json:"reports_withdrawn"`
	MedianQuoteHours  *float64  `json:"median_quote_hours"`
	Complaints        int       `json:"complaints"`
	ComplaintsUpheld  int       `json:"complaints_upheld"`
	ComplaintsLate    int       `json:"complaints_answered_late"`
	ReviewCount       int       `json:"review_count"`
	AverageRating     *float64  `json:"average_rating"`
	ActiveRestriction bool      `json:"active_restriction"`
	MeasuredAt        time.Time `json:"measured_at"`
}

func (m *Module) performance(c *core.C) (Performance, error) {
	to := c.Now()
	from := to.AddDate(-1, 0, 0)
	for q, t := range map[string]*time.Time{"from": &from, "to": &to} {
		if s := c.Query(q); s != "" {
			d := core.Day(s)
			if d == nil {
				return Performance{}, core.Bad("INVALID_DATES", "Give dates as YYYY-MM-DD.")
			}
			*t = *d
		}
	}
	p := Performance{From: from.Format(time.DateOnly), To: to.Format(time.DateOnly), Source: "Mandates, quotes, reports, reviews and complaints recorded in this workspace", MeasuredAt: c.Now()}
	_, err := c.Scan([]any{&p.ActiveMandates, &p.Completed, &p.CompletedLate, &p.OverdueNow, &p.ReportsSigned, &p.ReportsCorrected, &p.ReportsWithdrawn, &p.MedianQuoteHours, &p.Complaints, &p.ComplaintsUpheld, &p.ComplaintsLate, &p.ReviewCount, &p.AverageRating, &p.ActiveRestriction}, `SELECT
 (SELECT count(*) FROM mandates WHERE workspace_id=$1 AND state='ACTIVE'),
 (SELECT count(*) FROM mandates WHERE workspace_id=$1 AND completed_at>=$2 AND completed_at<$3),
 (SELECT count(*) FROM mandates WHERE workspace_id=$1 AND completed_at>=$2 AND completed_at<$3 AND completed_at::date>ends_on),
 (SELECT count(*) FROM mandates WHERE workspace_id=$1 AND state='ACTIVE' AND ends_on<($4::timestamptz)::date),
 (SELECT count(*) FROM reports WHERE workspace_id=$1 AND signed_at>=$2 AND signed_at<$3),
 (SELECT count(*) FROM reports WHERE workspace_id=$1 AND signed_at>=$2 AND signed_at<$3 AND revision>1),
 (SELECT count(*) FROM reports WHERE workspace_id=$1 AND signed_at>=$2 AND signed_at<$3 AND state='WITHDRAWN'),
 (SELECT (percentile_cont(0.5) WITHIN GROUP (ORDER BY extract(epoch FROM first-asked))/3600)::float8 FROM (SELECT r.created_at asked,min(q.issued_at) first FROM service_requests r JOIN quotes q ON q.request_id=r.id AND q.issued_at IS NOT NULL WHERE r.workspace_id=$1 AND r.created_at>=$2 AND r.created_at<$3 GROUP BY r.id) x),
 (SELECT count(*) FROM complaints WHERE workspace_id=$1 AND created_at>=$2 AND created_at<$3),
 (SELECT count(*) FROM complaints WHERE workspace_id=$1 AND created_at>=$2 AND created_at<$3 AND state='UPHELD'),
 (SELECT count(*) FROM complaints WHERE workspace_id=$1 AND created_at>=$2 AND created_at<$3 AND coalesce(responded_at,$4)>respond_by),
 (SELECT count(*) FROM reviews WHERE workspace_id=$1 AND state='PUBLISHED' AND created_at>=$2 AND created_at<$3),
 (SELECT avg((communication+timeliness+clarity+professionalism+quality)/5.0)::float8 FROM reviews WHERE workspace_id=$1 AND state='PUBLISHED' AND created_at>=$2 AND created_at<$3),
 EXISTS(SELECT 1 FROM restrictions r WHERE r.state='ACTIVE' AND (r.expires_at IS NULL OR r.expires_at>$4) AND (r.target_id=(SELECT firm_id FROM workspaces WHERE id=$1) OR r.target_id IN (SELECT account_id FROM workspace_memberships WHERE workspace_id=$1 AND state='ACTIVE')))`,
		c.P.Workspace, from, to, c.Now())
	return p, err
}

// Blockers keeps a practice open while it owes an answer.
func (m *Module) Blockers(c *core.C, spaces []ids.ID) ([]string, error) {
	open, err := c.Exists(`complaints WHERE workspace_id=ANY($1) AND state IN ('OPEN','ANSWERED','ESCALATED')`, spaces)
	if err != nil || !open {
		return nil, err
	}
	return []string{"Settle open complaints first."}, nil
}

// appealDays is how long a decided complaint keeps its records on hold.
const appealDays = 30

// Sweep tells clients that they may escalate an unanswered complaint, and
// ends the hold of a complaint that was decided and not appealed.
func (m *Module) Sweep(c *core.C) error {
	return c.InTx(func() error {
		done, err := core.All[Complaint](c, `complaints WHERE state IN ('UPHELD','DISMISSED') AND closed_at<=$1 AND EXISTS(SELECT 1 FROM legal_holds h WHERE h.mandate_id=complaints.mandate_id AND h.reference='complaint:'||complaints.id AND h.state='ACTIVE') AND NOT EXISTS(SELECT 1 FROM challenges q WHERE q.subject_id=complaints.id AND q.state='OPEN') ORDER BY closed_at LIMIT 200`, c.Now().AddDate(0, 0, -appealDays))
		if err != nil {
			return err
		}
		for _, x := range done {
			if err = m.Evidence.LetGo(c, x.MandateID, "complaint:"+x.ID.String(), "SERVICE:complaint-closed"); err != nil {
				return err
			}
		}
		l, err := core.All[Complaint](c, `complaints WHERE state='OPEN' AND respond_by<=$1 AND respond_by>$1::timestamptz-interval '3 days' LIMIT 200`, c.Now())
		for _, x := range l {
			if err = engagements.TellClient(c, x.ClientID, "Your complaint was not answered in time; you can escalate it", "complaint", x.ID, "complaint-late:"+x.ID.String()); err != nil {
				return err
			}
		}
		return err
	})
}

// Routes declares the quality API.
func (m *Module) Routes() []core.Route {
	state := core.Q("state", "Only this state.")
	admin := core.From(platform.AdminService)
	byState := func(c *core.C) string { return c.Query("state") }
	return slices.Concat(core.Tagged("Reputation and complaints",
		core.Get("/reviews", "engagement.view", "Reviews of this practice", func(c *core.C) (core.Page[Review], error) {
			return core.List[Review](c, "reviews", `workspace_id=$1`, c.P.Workspace)
		}, core.Paging()),
		core.Post("/reviews/{id}/reply", "review.respond", "Reply once to a review in public", m.reply),
		core.Post("/reviews/{id}/challenge", "review.respond", "Ask for an independent check; the review stays visible meanwhile", m.objectReview, core.Status(201)),
		core.Get("/complaints", "complaint.manage", "Complaints about this practice", func(c *core.C) (core.Page[Complaint], error) {
			return core.List[Complaint](c, "complaints", `workspace_id=$1 AND ($2='' OR state=$2)`, c.P.Workspace, byState(c))
		}, state, core.Paging()),
		core.Post("/complaints/{id}/respond", "complaint.manage", "Answer a complaint and propose a solution", m.respond),
		core.Post("/complaints/{id}/appeal", "complaint.manage", "Appeal an upheld complaint once", func(c *core.C, in Objection) (Challenge, error) {
			x, err := core.Lock[Complaint](c, "complaints", "complaint", c.ID("id"))
			if err != nil {
				return Challenge{}, err
			}
			return m.appeal(c, x, "PROVIDER", c.P.Account.String(), in)
		}, core.Status(201)),
		core.Get("/performance", "analytics.view", "Measured performance with its period and sources", m.performance, core.Q("from", "First day."), core.Q("to", "Last day.")),
		core.Get("/directory/practices/{id}/reviews", "", "Published reviews without client details", m.public, core.Anonymous(), core.Paging()),
		core.Get("/professionals/practices/{id}/reviews", "", "Signed read of published reviews", m.public, engagements.Sources, core.Paging()),
	), core.Tagged("Clients of professionals", slices.Concat(
		engagements.Both("/mandates/{id}/review", "Review finished work, or change the review", m.review),
		engagements.Both("/mandates/{id}/review/withdraw", "Withdraw my review", m.withdrawReview),
		engagements.Both("/mandates/{id}/review/object", "Object to the hiding of my review", m.partyObjectReview, core.Status(201)),
		engagements.Both("/mandates/{id}/complaints", "Complain about a mandate; its records are then kept", m.complain, core.Status(201)),
		engagements.Reads("/complaints", "My complaints", func(c *core.C, p engagements.Party) (core.Page[ClientComplaint], error) {
			cond, args := p.Match(1)
			return core.List[ClientComplaint](c, `(SELECT complaint.*, (SELECT state FROM challenges
			    WHERE subject_type='COMPLAINT' AND subject_id=complaint.id AND side='CLIENT') AS appeal_state
			    FROM complaints complaint) AS mine`, cond, args...)
		}, core.Paging()),
		engagements.Both("/complaints/{id}/settle", "Accept the proposal, withdraw or escalate", m.settle),
		engagements.Both("/complaints/{id}/appeal", "Appeal a dismissed complaint once", func(c *core.C, p engagements.Party, in Objection) (Challenge, error) {
			x, err := ofParty(c, p, c.ID("id"), true)
			if err != nil {
				return Challenge{}, err
			}
			return m.appeal(c, x, "CLIENT", p.Name(), in)
		}, core.Status(201)),
		engagements.Both("/mandates/{id}/handover", "Give my file to the professional who takes over", m.handOver, core.Status(201)),
	)...), core.Tagged("Protected reports",
		core.Plain("POST", "/protected-reports", "", "Report a serious concern without a name", m.file, core.Anonymous(), core.Status(201)),
		core.Plain("POST", "/protected-reports/follow", "", "Follow a report with its receipt", m.follow, core.Anonymous()),
	), core.Tagged("Administration",
		core.Get("/professionals/quality/challenges", "", "Challenges to decide", func(c *core.C) (core.Page[Challenge], error) {
			return core.List[Challenge](c, "challenges", `($1='' OR state=$1)`, byState(c))
		}, admin, state, core.Paging()),
		core.Get("/professionals/quality/complaints", "", "Escalated and decided complaints", func(c *core.C) (core.Page[Complaint], error) {
			return core.List[Complaint](c, "complaints", `state IN ('ESCALATED','UPHELD','DISMISSED') AND ($1='' OR state=$1)`, byState(c))
		}, admin, state, core.Paging()),
		core.Get("/professionals/quality/protected-reports", "", "Protected reports", func(c *core.C) (core.Page[Report], error) {
			p, err := core.List[Report](c, "protected_reports", `($1='' OR state=$1)`, byState(c))
			for i := range p.Items {
				p.Items[i].ReceiptHash = ""
			}
			return p, err
		}, admin, state, core.Paging()),
		core.Get("/professionals/quality/protected-reports/{id}", "", "One protected report with its messages", func(c *core.C) (ReportDetail, error) {
			r, err := core.One[Report](c, "report", `protected_reports WHERE id=$1`, c.ID("id"))
			if err != nil {
				return ReportDetail{}, err
			}
			r.ReceiptHash = ""
			l, err := talk(c, r.ID)
			return ReportDetail{r, l}, err
		}, admin),
		core.Post("/professionals/quality/decisions", "", "Decide one exact version of a challenge, complaint or protected report", m.decide, admin, core.Status(201)),
	))
}
