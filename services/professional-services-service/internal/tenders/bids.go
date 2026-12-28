package tenders

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/engagements"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// Bid is a practice's own answer. Nobody else reads it before the opening.
type Bid struct {
	core.Base
	TenderID       ids.ID          `json:"tender_id"`
	LeadID         ids.ID          `json:"lead_id"`
	Service        string          `json:"service"`
	Arrangement    string          `json:"arrangement"`
	TenderRevision int             `json:"tender_revision"`
	Revision       int             `json:"revision"`
	Proposal       json.RawMessage `json:"proposal"`
	AmountMinor    int64           `json:"amount_minor"`
	ExpenseMinor   int64           `json:"expense_minor"`
	Interests      json.RawMessage `json:"interests"`
	Digest         string          `json:"digest"`
	SubmittedAt    *time.Time      `json:"submitted_at"`
	SubmittedBy    *ids.ID         `json:"submitted_by"`
	Note           string          `json:"note"`
}

// Proposal is the technical envelope.
type Proposal struct {
	Approach     string     `json:"approach" schema:"required,min=20,max=10000"`
	Experience   string     `json:"experience" schema:"max=5000"`
	ProgramDays  int        `json:"program_days" schema:"required,min=1,max=5000"`
	Assumptions  string     `json:"assumptions" schema:"max=3000"`
	Deliverables []string   `json:"deliverables" schema:"max=300,items=50"`
	Documents    []Document `json:"documents" schema:"items=30"`
}

// BidInput is the whole bid.
type BidInput struct {
	Version      int64                  `json:"version" schema:"required,min=1"`
	LeadID       ids.ID                 `json:"lead_id" schema:"required"`
	Service      string                 `json:"service" schema:"required,format=code"`
	Arrangement  string                 `json:"arrangement" schema:"required,enum=JOINT|SUBCONTRACT"`
	Proposal     Proposal               `json:"proposal" schema:"required"`
	AmountMinor  int64                  `json:"amount_minor" schema:"required,min=1,max=4000000000000000"`
	ExpenseMinor int64                  `json:"expense_minor" schema:"min=0,max=4000000000000000"`
	Interests    []engagements.Interest `json:"interests" schema:"items=20"`
}

// Partner is another practice in a bid.
type Partner struct {
	core.Base
	BidID          ids.ID          `json:"bid_id"`
	AccountID      *ids.ID         `json:"account_id"`
	Service        string          `json:"service"`
	Responsibility string          `json:"responsibility"`
	ShareMinor     int64           `json:"share_minor"`
	Interests      json.RawMessage `json:"interests"`
	AnsweredAt     *time.Time      `json:"answered_at"`
}

// PartnerInput invites a practice into the bid.
type PartnerInput struct {
	WorkspaceID    ids.ID `json:"workspace_id" schema:"required"`
	Service        string `json:"service" schema:"required,format=code"`
	Responsibility string `json:"responsibility" schema:"required,min=10,max=3000"`
	ShareMinor     int64  `json:"share_minor" schema:"required,min=1,max=4000000000000000"`
}

// PartnerAnswer consents to one exact part.
type PartnerAnswer struct {
	Version   int64                  `json:"version" schema:"required,min=1"`
	Approve   *bool                  `json:"approve" schema:"required"`
	Interests []engagements.Interest `json:"interests" schema:"items=20"`
}

// Notice is a tender as professionals see it before they register.
type Notice struct {
	ID              ids.ID      `json:"id"`
	State           string      `json:"state"`
	Revision        int         `json:"revision"`
	IssuerName      string      `json:"issuer_name"`
	Title           string      `json:"title"`
	Services        []string    `json:"services"`
	Jurisdiction    string      `json:"jurisdiction"`
	Scope           string      `json:"scope"`
	Deliverables    []string    `json:"deliverables"`
	Requirements    string      `json:"requirements"`
	Confidentiality string      `json:"confidentiality"`
	ConflictPolicy  string      `json:"conflict_policy"`
	Visibility      string      `json:"visibility"`
	Currency        string      `json:"currency"`
	BudgetMinor     *int64      `json:"budget_minor"`
	TwoEnvelope     bool        `json:"two_envelope"`
	MinimumScore    int         `json:"minimum_score"`
	Subcontracting  bool        `json:"subcontracting"`
	Criteria        []Criterion `json:"criteria"`
	Documents       []Document  `json:"documents"` // named only for registered bidders
	PropertyLabel   string      `json:"property_label"`
	ClosesAt        time.Time   `json:"closes_at"`
	Bid             *Bid        `json:"bid"`
	Partners        []Partner   `json:"partners"`
}

func (t Tender) notice() Notice {
	n := Notice{ID: t.ID, State: t.State, Revision: t.Revision, IssuerName: t.IssuerName, Title: t.Title, Services: t.Services, Jurisdiction: t.Jurisdiction, Scope: t.Scope, Deliverables: t.Deliverables, Requirements: t.Requirements, Confidentiality: t.Confidentiality, ConflictPolicy: t.ConflictPolicy, Visibility: t.Visibility, Currency: t.Currency,
		TwoEnvelope: t.TwoEnvelope, MinimumScore: t.MinimumScore, Subcontracting: t.Subcontracting, Criteria: t.Criteria, Documents: []Document{}, ClosesAt: t.ClosesAt, Partners: []Partner{}}
	if t.ShowBudget {
		n.BudgetMinor = t.BudgetMinor
	}
	return n
}

// visible limits a provider to public, invited, own and partnered tenders.
const visible = `state<>'DRAFT' AND workspace_id IS DISTINCT FROM $1 AND (visibility='PUBLIC' AND state='OPEN' OR EXISTS(SELECT 1 FROM tender_invitations i WHERE i.tender_id=tenders.id AND i.workspace_id=$1) OR EXISTS(SELECT 1 FROM bids b WHERE b.tender_id=tenders.id AND (b.workspace_id=$1 OR EXISTS(SELECT 1 FROM bid_partners q WHERE q.bid_id=b.id AND q.workspace_id=$1 AND q.state IN ('INVITED','ACCEPTED')))))`

func partners(c *core.C, bid ids.ID) ([]Partner, error) {
	l, err := core.All[Partner](c, `bid_partners WHERE bid_id=$1 AND state<>'REMOVED' ORDER BY id`, bid)
	if l == nil {
		l = []Partner{}
	}
	return l, err
}

func seen(c *core.C, id ids.ID) (Tender, error) {
	return core.One[Tender](c, "tender", `tenders WHERE `+visible+` AND id=$2`, c.P.Workspace, id)
}

func (m *Module) read(c *core.C) (Notice, error) {
	t, err := seen(c, c.ID("id"))
	if err != nil {
		return Notice{}, err
	}
	n := t.notice()
	b, err := core.One[Bid](c, "bid", `bids WHERE tender_id=$1 AND workspace_id=$2`, t.ID, c.P.Workspace)
	if core.Code(err) == "BID_NOT_FOUND" {
		return n, nil
	}
	if err != nil {
		return n, err
	}
	n.Bid, n.Documents, n.PropertyLabel = &b, t.Documents, t.PropertyLabel
	n.Partners, err = partners(c, b.ID)
	return n, err
}

// Register accepts the confidentiality terms.
type Register struct {
	Service string `json:"service" schema:"required,format=code"`
	Agree   bool   `json:"accept_confidentiality"`
}

func (m *Module) register(c *core.C, in Register) (Bid, error) {
	t, err := seen(c, c.ID("id"))
	if err != nil {
		return Bid{}, err
	}
	if t.State != "OPEN" || !t.ClosesAt.After(c.Now()) {
		return Bid{}, core.Refuse("TENDER_CLOSED", "This tender takes no more bids.")
	}
	if !in.Agree {
		return Bid{}, core.Bad("CONFIDENTIALITY_REQUIRED", "Accept the confidentiality terms to see the documents.")
	}
	if !slices.Contains(t.Services, in.Service) {
		return Bid{}, core.Bad("SERVICE_MISMATCH", "The tender does not ask for this service.")
	}
	if err = current(c); err != nil {
		return Bid{}, err
	}
	b, err := core.Insert(c, "bids", Bid{Base: c.New("DRAFT"), TenderID: t.ID, LeadID: c.P.Account, Service: in.Service, Arrangement: "JOINT", TenderRevision: t.Revision, Proposal: json.RawMessage(`{}`), Interests: json.RawMessage(`[]`)})
	if err == nil {
		c.Audit("bid.registered", "tender", t.ID, map[string]any{"bid_id": b.ID})
	}
	return b, err
}

// mine locks the tender, then the bid, so that a deadline and an amendment
// cannot pass between the check and the write.
func mine(c *core.C, writable bool) (Bid, Tender, error) {
	b, err := core.Own[Bid](c, "bids", "bid", c.ID("id"))
	if err != nil {
		return b, Tender{}, err
	}
	t, err := core.One[Tender](c, "tender", `tenders WHERE id=$1 FOR SHARE`, b.TenderID)
	if err != nil {
		return b, t, err
	}
	if b, err = core.Lock[Bid](c, "bids", "bid", b.ID); err != nil {
		return b, t, err
	}
	if writable && (t.State != "OPEN" || !t.ClosesAt.After(c.Now())) {
		return b, t, core.Refuse("TENDER_CLOSED", "The deadline has passed. Bids can no longer change.")
	}
	return b, t, nil
}

func (m *Module) bidFiles(c *core.C, in BidInput) ([]Document, error) {
	out := []Document{}
	for _, d := range in.Proposal.Documents {
		f, err := c.File(d.MediaID, platform.DomainProfessionalServices, c.P.Account)
		if err != nil {
			return nil, err
		}
		out = append(out, Document{d.MediaID, d.Label, f.SHA256})
	}
	return out, nil
}

func (m *Module) edit(c *core.C, in BidInput, docs []Document) (Bid, error) {
	b, t, err := mine(c, true)
	if err != nil {
		return b, err
	}
	if b.State != "DRAFT" {
		return b, core.Refuse("BID_SUBMITTED", "Take the bid back before you change it.")
	}
	if !slices.Contains(t.Services, in.Service) {
		return b, core.Bad("SERVICE_MISMATCH", "The tender does not ask for this service.")
	}
	if in.Arrangement == "SUBCONTRACT" {
		if !t.Subcontracting {
			return b, core.Refuse("SUBCONTRACTING_NOT_ALLOWED", "The issuer wants to contract every member directly.")
		}
		if c.P.Kind != "FIRM" {
			return b, core.Refuse("FIRM_REQUIRED", "Only a firm can subcontract.")
		}
	}
	if ok, err := c.Exists(`workspace_memberships WHERE workspace_id=$1 AND account_id=$2 AND state='ACTIVE'`, c.P.Workspace, in.LeadID); err != nil || !ok {
		return b, errors.Join(err, core.Missing("member"))
	}
	in.Proposal.Documents = docs
	return core.Update[Bid](c, "bids", b.ID, in.Version, core.Set{"lead_id": in.LeadID, "service": in.Service, "arrangement": in.Arrangement, "proposal": raw(in.Proposal), "amount_minor": in.AmountMinor, "expense_minor": in.ExpenseMinor, "interests": raw(list(in.Interests))})
}

func raw(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

func list[T any](v []T) []T {
	if v == nil {
		return []T{}
	}
	return v
}

// admissible refuses interests that no issuer should accept.
func admissible(in json.RawMessage) error {
	var l []engagements.Interest
	_ = json.Unmarshal(in, &l)
	for _, i := range l {
		if i.Code == "OWNS_PROPERTY" || i.Code == "OPPOSING_PARTY" {
			return core.Denied("CONFLICT_BLOCKED", "This interest rules out a bid.")
		}
	}
	return nil
}

func (m *Module) submit(c *core.C, in engagements.Confirm) (Bid, error) {
	b, t, err := mine(c, true)
	if err != nil {
		return b, err
	}
	if err = errors.Join(core.Expect(b.Version, in.Version), current(c)); err != nil {
		return b, err
	}
	if b.AmountMinor == 0 {
		return b, core.Refuse("BID_INCOMPLETE", "Complete the proposal and the price first.")
	}
	if err = m.standing(c, t, b); err != nil {
		return b, err
	}
	if err = admissible(b.Interests); err != nil {
		return b, err
	}
	// One practice speaks for itself or in one team, never both.
	twice, err := c.Exists(`bids o JOIN bid_partners q ON q.bid_id=o.id AND q.state='ACCEPTED' WHERE o.tender_id=$1 AND o.state='SUBMITTED' AND o.id<>$2 AND (q.workspace_id=$3 OR q.workspace_id IN (SELECT workspace_id FROM bid_partners WHERE bid_id=$2 AND state='ACCEPTED')) UNION SELECT 1 FROM bids o JOIN bid_partners q ON q.workspace_id=o.workspace_id AND q.bid_id=$2 AND q.state='ACCEPTED' WHERE o.tender_id=$1 AND o.state='SUBMITTED'`, t.ID, b.ID, b.WorkspaceID)
	if err != nil || twice {
		return b, errors.Join(err, core.Refuse("COMPETING_BID", "A practice in this bid also takes part in another one."))
	}
	team, err := partners(c, b.ID)
	if err != nil {
		return b, err
	}
	shares := int64(0)
	for _, x := range team {
		if x.State == "ACCEPTED" {
			shares += x.ShareMinor
		}
	}
	if shares >= b.AmountMinor {
		return b, core.Refuse("SHARES_TOO_LARGE", "The partners' shares leave nothing for the lead.")
	}
	content := raw(map[string]any{"tender_id": t.ID, "tender_revision": t.Revision, "workspace_id": b.WorkspaceID, "lead_id": b.LeadID, "service": b.Service, "arrangement": b.Arrangement, "proposal": b.Proposal, "amount_minor": b.AmountMinor, "expense_minor": b.ExpenseMinor, "currency": t.Currency, "interests": b.Interests, "partners": team})
	now, sum := c.Now(), digest(content)
	b, err = core.Transition[Bid](c, "bids", b.Base, "SUBMITTED", core.Set{"tender_revision": t.Revision, "revision": b.Revision + 1, "digest": sum, "submitted_at": now, "submitted_by": c.P.Account})
	if err != nil {
		return b, err
	}
	if _, err = c.Exec(`INSERT INTO bid_submissions(bid_id,revision,content,digest,submitted_by,submitted_at) VALUES($1,$2,$3,$4,$5,$6)`, b.ID, b.Revision, content, sum, c.P.Account, now); err != nil {
		return b, err
	}
	c.Audit("bid.submitted", "tender", t.ID, map[string]any{"bid_id": b.ID, "digest": sum, "revision": b.Revision})
	return b, nil
}

func (m *Module) moveBid(to string) func(*core.C, engagements.Confirm) (Bid, error) {
	return func(c *core.C, in engagements.Confirm) (Bid, error) {
		b, t, err := mine(c, true)
		if err != nil {
			return b, err
		}
		if err = core.Expect(b.Version, in.Version); err != nil {
			return b, err
		}
		c.Audit("bid."+strings.ToLower(to), "tender", t.ID, map[string]any{"bid_id": b.ID})
		return core.Transition[Bid](c, "bids", b.Base, to, core.Set{"digest": "", "submitted_at": nil, "submitted_by": nil})
	}
}

func (m *Module) addPartner(c *core.C, in PartnerInput) (Partner, error) {
	b, t, err := mine(c, true)
	if err != nil {
		return Partner{}, err
	}
	if b.State != "DRAFT" {
		return Partner{}, core.Refuse("BID_SUBMITTED", "Take the bid back before you change it.")
	}
	if in.WorkspaceID == b.WorkspaceID || in.WorkspaceID == t.WorkspaceID {
		return Partner{}, core.Refuse("SELF_DEALING", "Choose another practice as a partner.")
	}
	if ok, err := c.Exists(`workspaces WHERE id=$1 AND state='ACTIVE'`, in.WorkspaceID); err != nil || !ok {
		return Partner{}, errors.Join(err, core.Missing("workspace"))
	}
	if other, err := c.Exists(`bids WHERE tender_id=$1 AND workspace_id=$2 AND state='SUBMITTED'`, t.ID, in.WorkspaceID); err != nil || other {
		return Partner{}, errors.Join(err, core.Refuse("COMPETING_BID", "That practice has its own bid."))
	}
	x, err := core.Insert(c, "bid_partners", Partner{Base: core.Base{ID: ids.New(), WorkspaceID: in.WorkspaceID, State: "INVITED"}, BidID: b.ID, Service: in.Service, Responsibility: in.Responsibility, ShareMinor: in.ShareMinor, Interests: json.RawMessage(`[]`)})
	if err != nil {
		return x, err
	}
	return x, tell(c, x.WorkspaceID, "You are asked to join a bid", t.ID, "partner:"+x.ID.String())
}

func (m *Module) removePartner(c *core.C, _ core.None) (Partner, error) {
	b, _, err := mine(c, true)
	if err != nil {
		return Partner{}, err
	}
	if b.State != "DRAFT" {
		return Partner{}, core.Refuse("BID_SUBMITTED", "Take the bid back before you change it.")
	}
	x, err := core.One[Partner](c, "partner", `bid_partners WHERE id=$1 AND bid_id=$2 FOR UPDATE`, c.ID("partner_id"), b.ID)
	if err != nil {
		return x, err
	}
	return core.Transition[Partner](c, "bid_partners", x.Base, "REMOVED", nil)
}

// answerPartner is the partner's own consent. Leaving a submitted bid takes
// the bid back, because it no longer says what its members agreed to.
func (m *Module) answerPartner(c *core.C, in PartnerAnswer) (Partner, error) {
	x, err := core.Own[Partner](c, "bid_partners", "bid invitation", c.ID("id"))
	if err != nil {
		return x, err
	}
	b, err := core.One[Bid](c, "bid", `bids WHERE id=$1`, x.BidID)
	if err != nil {
		return x, err
	}
	t, err := core.One[Tender](c, "tender", `tenders WHERE id=$1 FOR SHARE`, b.TenderID)
	if err != nil {
		return x, err
	}
	if b, err = core.One[Bid](c, "bid", `bids WHERE id=$1 FOR UPDATE`, x.BidID); err != nil {
		return x, err
	}
	if t.State != "OPEN" || !t.ClosesAt.After(c.Now()) {
		return x, core.Refuse("TENDER_CLOSED", "The deadline has passed.")
	}
	if x, err = core.Lock[Partner](c, "bid_partners", "bid invitation", x.ID); err != nil {
		return x, err
	}
	if err = core.Expect(x.Version, in.Version); err != nil {
		return x, err
	}
	to := "DECLINED"
	set := core.Set{"account_id": c.P.Account, "answered_at": c.Now(), "interests": raw(list(in.Interests))}
	if *in.Approve {
		to = "ACCEPTED"
		if err = errors.Join(current(c), admissible(raw(in.Interests))); err != nil {
			return x, err
		}
		if err = m.standing(c, Tender{Terms: Terms{Jurisdiction: t.Jurisdiction}}, Bid{Base: core.Base{WorkspaceID: c.P.Workspace}, LeadID: c.P.Account, Service: x.Service}); err != nil {
			return x, err
		}
	}
	if x, err = core.Transition[Partner](c, "bid_partners", x.Base, to, set); err != nil {
		return x, err
	}
	c.Audit("bid.partner_"+strings.ToLower(to), "tender", t.ID, map[string]any{"bid_id": b.ID, "partner_id": x.ID})
	if to == "DECLINED" && b.State == "SUBMITTED" {
		if _, err = core.Transition[Bid](c, "bids", b.Base, "DRAFT", core.Set{"digest": "", "submitted_at": nil, "submitted_by": nil, "note": "A partner left the bid."}); err != nil {
			return x, err
		}
	}
	return x, tell(c, b.WorkspaceID, "A partner answered about a bid", t.ID, "partner-answer:"+x.ID.String()+":"+to)
}

func (m *Module) ask(kind string) func(*core.C, Say) (Message, error) {
	return func(c *core.C, in Say) (Message, error) {
		t, err := seen(c, c.ID("id"))
		if err != nil {
			return Message{}, err
		}
		b, err := core.One[Bid](c, "bid", `bids WHERE tender_id=$1 AND workspace_id=$2`, t.ID, c.P.Workspace)
		if err != nil {
			return Message{}, core.Refuse("NOT_REGISTERED", "Register for the tender first.")
		}
		if kind == "QUESTION" && (t.State != "OPEN" || !t.ClosesAt.After(c.Now())) {
			return Message{}, core.Refuse("TENDER_CLOSED", "Questions end at the deadline.")
		}
		if kind == "APPEAL" && b.State != "REJECTED" && b.State != "INADMISSIBLE" {
			return Message{}, core.Refuse("NOTHING_TO_APPEAL", "Only a bid that was not selected can appeal.")
		}
		v, err := core.Insert(c, "tender_messages", Message{ID: ids.New(), TenderID: t.ID, WorkspaceID: &c.P.Workspace, Kind: kind, Body: in.Body, Author: "BIDDER"})
		if err != nil {
			return v, err
		}
		return v, tellIssuer(c, t, map[string]string{"QUESTION": "A bidder has a question", "APPEAL": "A bidder appealed your decision"}[kind], "tender-message:"+v.ID.String())
	}
}

func (m *Module) messages(c *core.C) (core.Page[Message], error) {
	t, err := seen(c, c.ID("id"))
	if err != nil {
		return core.Page[Message]{}, err
	}
	return core.List[Message](c, "tender_messages", `tender_id=$1 AND (public OR workspace_id=$2)`, t.ID, c.P.Workspace)
}

// Fetch says why a file is opened.
type Fetch struct {
	Purpose string `json:"purpose" schema:"required,min=5,max=200"`
}

func (m *Module) document(c *core.C, in Fetch) (core.Link, error) {
	t, err := seen(c, c.ID("id"))
	if err != nil {
		return core.Link{}, err
	}
	ok, err := c.Exists(`bids WHERE tender_id=$1 AND workspace_id=$2 AND state<>'WITHDRAWN' UNION SELECT 1 FROM bids b JOIN bid_partners q ON q.bid_id=b.id WHERE b.tender_id=$1 AND q.workspace_id=$2 AND q.state='ACCEPTED'`, t.ID, c.P.Workspace)
	i := slices.IndexFunc(t.Documents, func(d Document) bool { return d.MediaID == c.ID("media_id") })
	if err != nil || !ok || i < 0 {
		return core.Link{}, errors.Join(err, core.Missing("document"))
	}
	if err = c.Unchanged(t.Documents[i].MediaID, t.Documents[i].SHA256); err != nil {
		return core.Link{}, err
	}
	c.Audit("tender.document_opened", "tender", t.ID, map[string]any{"media_id": t.Documents[i].MediaID, "purpose": in.Purpose})
	return c.Download(c, t.Documents[i].MediaID, in.Purpose)
}

// Detail is a tender with its conversation, for the issuer.
type Detail struct {
	Tender
	Messages []Message `json:"messages"`
	Invited  []ids.ID  `json:"invited"`
	Bids     int       `json:"registered_bids"`
}

// Routes declares the tender API.
func (m *Module) Routes() []core.Route {
	issuer := slices.Concat(
		engagements.Reads("/tenders", "My tenders", func(c *core.C, p engagements.Party) (core.Page[Tender], error) {
			cond, args := p.Match(1)
			return core.List[Tender](c, "tenders", cond, args...)
		}, core.Paging()),
		engagements.Reads("/tenders/{id}", "One of my tenders; bids stay sealed until the deadline", func(c *core.C, p engagements.Party) (Detail, error) {
			t, err := issued(c, p, c.ID("id"), false)
			if err != nil {
				return Detail{}, err
			}
			d := Detail{Tender: t, Messages: []Message{}, Invited: []ids.ID{}}
			l, err := core.All[Message](c, `tender_messages WHERE tender_id=$1 ORDER BY id LIMIT 1000`, t.ID)
			if err != nil {
				return d, err
			}
			for _, x := range l {
				if x.Kind == "QUESTION" {
					x.WorkspaceID = nil // questions are anonymous
				}
				d.Messages = append(d.Messages, x)
			}
			_, err = c.Scan([]any{&d.Invited, &d.Bids}, `SELECT coalesce((SELECT array_agg(workspace_id) FROM tender_invitations WHERE tender_id=$1),'{}'),(SELECT count(*) FROM bids WHERE tender_id=$1 AND state<>'WITHDRAWN')`, t.ID)
			return d, err
		}),
		engagements.BothX("/tenders", "Draft a tender", m.files, m.create, core.Status(201)),
		engagements.BothX("/tenders/{id}/terms", "Change a draft, or amend an open tender for all bidders", func(c *core.C, p engagements.Party, in Input) ([]Document, error) { return m.files(c, p, in) }, m.change),
		engagements.Both("/tenders/{id}/publish", "Open a tender for bids", m.publish),
		engagements.Both("/tenders/{id}/cancel", "Cancel a tender with a reason", m.cancel),
		engagements.Both("/tenders/{id}/repeat", "Draft the same tender again", m.again, core.Status(201)),
		engagements.Both("/tenders/{id}/reply", "Answer a question for all bidders, or an appeal for its author", m.reply, core.Status(201)),
		engagements.Both("/tenders/{id}/open", "Open the bids after the deadline", m.open),
		engagements.Both("/tenders/{id}/prices", "Open the price envelopes after every bid was scored", m.prices),
		engagements.Reads("/tenders/{id}/bids", "Opened bids in order of merit", func(c *core.C, p engagements.Party) (Comparison, error) {
			t, err := issued(c, p, c.ID("id"), false)
			if err != nil {
				return Comparison{}, err
			}
			if t.OpenedAt == nil {
				return Comparison{}, core.Refuse("BIDS_SEALED", "Bids stay sealed until they are opened after the deadline.")
			}
			return m.compare(c, t)
		}),
		engagements.Both("/bids/{id}/score", "Score one exact bid", m.score, core.Status(201)),
		engagements.Both("/tenders/{id}/award", "Award to one exact bid; the contract and any payment are decided separately", m.award),
	)
	issuer = slices.DeleteFunc(issuer, func(r core.Route) bool { return r.Audience == core.Public }) // tenders need an account
	for i := range issuer {
		if r := &issuer[i]; strings.HasPrefix(r.Path, "/commissions/") {
			switch {
			case strings.HasSuffix(r.Path, "/award"):
				r.Permission, r.StepUp = "tender.award", true
			case strings.HasSuffix(r.Path, "/score"), strings.HasSuffix(r.Path, "/bids"):
				r.Permission = "tender.evaluate"
			default:
				r.Permission = "tender.manage"
			}
		}
	}
	return slices.Concat(core.Tagged("Tenders",
		core.Get("/tenders", "tender.view", "Open, invited and own tenders", func(c *core.C) (core.Page[Notice], error) {
			page, err := core.List[Tender](c, "tenders", visible+` AND ($2='' OR $2=ANY(services)) AND ($3='' OR jurisdiction=$3 OR jurisdiction LIKE $3||'-%')`, c.P.Workspace, c.Query("service"), c.Query("jurisdiction"))
			out := core.Page[Notice]{Items: []Notice{}, NextCursor: page.NextCursor}
			for _, t := range page.Items {
				out.Items = append(out.Items, t.notice())
			}
			return out, err
		}, core.Q("service", "Only this service."), core.Q("jurisdiction", "Only this country or region."), core.Paging()),
		core.Get("/tenders/{id}", "tender.view", "One tender with my own bid", m.read),
		core.Get("/tenders/{id}/messages", "tender.view", "Answers, amendments and my own questions", m.messages, core.Paging()),
		core.Post("/tenders/{id}/register", "tender.bid", "Accept the confidentiality terms and start a bid", m.register, core.Status(201)),
		core.Post("/tenders/{id}/questions", "tender.bid", "Ask the issuer; the answer goes to every bidder", m.ask("QUESTION"), core.Status(201)),
		core.Post("/tenders/{id}/appeals", "tender.bid", "Appeal a decision about my bid", m.ask("APPEAL"), core.Status(201)),
		core.Plain("POST", "/tenders/{id}/documents/{media_id}/download", "tender.view", "Download a tender document as a registered bidder", m.document),
		core.PostX("/bids/{id}/content", "tender.bid", "Write my bid", m.bidFiles, m.edit),
		core.Post("/bids/{id}/submit", "tender.bid", "Seal and submit my bid", m.submit, core.StepUp()),
		core.Post("/bids/{id}/reopen", "tender.bid", "Take a submitted bid back before the deadline", m.moveBid("DRAFT")),
		core.Post("/bids/{id}/withdraw", "tender.bid", "Withdraw my bid", m.moveBid("WITHDRAWN")),
		core.Post("/bids/{id}/partners", "tender.bid", "Ask another practice to join my bid", m.addPartner, core.Status(201)),
		core.Post("/bids/{id}/partners/{partner_id}/remove", "tender.bid", "Remove a partner", m.removePartner),
		core.Get("/bid-invitations", "tender.view", "Bids I am asked to join", func(c *core.C) (core.Page[Partner], error) {
			return core.List[Partner](c, "bid_partners", `workspace_id=$1`, c.P.Workspace)
		}, core.Paging()),
		core.Post("/bid-invitations/{id}/answer", "tender.bid", "Join or leave a bid with my exact part", m.answerPartner),
	), core.Tagged("Tender issuers", issuer...))
}
