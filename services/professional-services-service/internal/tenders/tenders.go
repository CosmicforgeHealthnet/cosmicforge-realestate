// Package tenders runs professional competitions: publication, questions,
// sealed bids, consortiums, evaluation and one award. An award opens an
// ordinary request; it accepts no contract, approves no spending and pays
// nothing. Private contractor invitations of a property source stay apart.
package tenders

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/credentials"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/engagements"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/workspaces"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

func init() {
	core.Machine("tenders", "DRAFT>OPEN,DRAFT>CANCELLED,OPEN>EVALUATION,OPEN>PRICED,OPEN>CANCELLED,EVALUATION>PRICED,EVALUATION>CANCELLED,PRICED>AWARDED,PRICED>CANCELLED")
	core.Machine("bids", "DRAFT>SUBMITTED,DRAFT>WITHDRAWN,SUBMITTED>DRAFT,SUBMITTED>WITHDRAWN,WITHDRAWN>DRAFT,SUBMITTED>INADMISSIBLE,SUBMITTED>REJECTED,SUBMITTED>AWARDED")
	core.Machine("bid_partners", "INVITED>ACCEPTED,INVITED>DECLINED,INVITED>REMOVED,ACCEPTED>REMOVED,ACCEPTED>DECLINED")
}

// Changed announces a tender's state without any bid content.
var Changed = core.Event("professional.tender.changed.v1", "tender", map[string]any{"tender_id": core.UUID, "party_domain": core.Str, "party_id": core.UUID, "party_org": core.NUUID, "state": core.Str, "revision": core.Int, "awarded_bid": core.NUUID})

// Module runs tenders.
type Module struct{ Engagements *engagements.Module }

// Criterion is one weighted measure. Exactly one criterion is the price.
type Criterion struct {
	Code      string `json:"code" schema:"required,format=code"`
	Label     string `json:"label" schema:"required,min=2,max=200"`
	WeightBPS int64  `json:"weight_bps" schema:"required,min=1,max=10000"`
	Price     bool   `json:"price"`
}

// Document is a file for registered bidders only.
type Document struct {
	MediaID ids.ID `json:"media_id" schema:"required"`
	Label   string `json:"label" schema:"required,min=2,max=200"`
	SHA256  string `json:"sha256"`
}

// Terms are what a bidder answers.
type Terms struct {
	Title              string      `json:"title" schema:"required,min=5,max=200"`
	Services           []string    `json:"services" schema:"required,items=10,format=code"`
	Jurisdiction       string      `json:"jurisdiction" schema:"required,format=region"`
	Scope              string      `json:"scope" schema:"required,min=20,max=10000"`
	Deliverables       []string    `json:"deliverables" schema:"required,max=300,items=50"`
	Requirements       string      `json:"requirements" schema:"max=5000"`
	Confidentiality    string      `json:"confidentiality" schema:"required,min=10,max=3000"`
	ConflictPolicy     string      `json:"conflict_policy" schema:"max=2000"`
	Visibility         string      `json:"visibility" schema:"required,enum=PUBLIC|INVITED"`
	PartyRole          string      `json:"party_role" schema:"required,enum=BUYER|SELLER|OWNER|TENANT|LANDLORD|DEVELOPER|LENDER|INSURER|MANAGER|CONTRACTOR|OTHER"`
	AuthorityReference string      `json:"authority_reference" schema:"required,min=3,max=200"`
	Currency           string      `json:"currency" schema:"required,format=currency"`
	BudgetMinor        *int64      `json:"budget_minor" schema:"min=1"`
	ShowBudget         bool        `json:"show_budget"`
	TwoEnvelope        bool        `json:"two_envelope"`
	MinimumScore       int         `json:"minimum_score" schema:"min=0,max=100"`
	Subcontracting     bool        `json:"subcontracting"`
	Criteria           []Criterion `json:"criteria" schema:"required,items=20"`
	Documents          []Document  `json:"documents" schema:"items=50"`
	PropertyRef        *ids.ID     `json:"property_ref"`
	PropertyLabel      string      `json:"property_label" schema:"max=200"`
	ProjectRef         *ids.ID     `json:"project_ref"`
	ClosesAt           time.Time   `json:"closes_at" schema:"required"`
}

// Tender is a competition as its issuer sees it.
type Tender struct {
	core.Base `schema:"null=workspace_id"` // the workspace is known after the award
	Terms
	PartyDomain string     `json:"party_domain"`
	PartyID     ids.ID     `json:"party_id"`
	PartyOrg    *ids.ID    `json:"party_org"`
	IssuerName  string     `json:"issuer_name"`
	PreviousID  *ids.ID    `json:"previous_id"`
	Revision    int        `json:"revision"`
	PublishedAt *time.Time `json:"published_at"`
	OpenedAt    *time.Time `json:"opened_at"`
	PricedAt    *time.Time `json:"priced_at"`
	AwardedBid  *ids.ID    `json:"awarded_bid"`
	AwardedBy   string     `json:"awarded_by"`
	EndReason   string     `json:"end_reason"`
}

// Input drafts or changes a tender.
type Input struct {
	Terms
	IssuerName string   `json:"issuer_name" schema:"required,min=2,max=150"`
	Invite     []ids.ID `json:"invite" schema:"items=100"` // workspaces
	Note       string   `json:"note" schema:"max=2000"`    // why an open tender changes
	Version    int64    `json:"version" schema:"min=0"`
}

func digest(v any) string {
	b, _ := json.Marshal(v)
	return security.SHA256Hex(b)
}

func (m *Module) check(c *core.C, p engagements.Party, in *Input) error {
	if in.ClosesAt.Before(c.Now().Add(time.Hour)) || in.ClosesAt.After(c.Now().AddDate(1, 0, 0)) {
		return core.Bad("INVALID_DEADLINE", "Bids close between one hour and one year from now.")
	}
	in.ClosesAt = in.ClosesAt.UTC().Truncate(time.Second)
	total, prices := int64(0), 0
	seen := map[string]bool{}
	for _, k := range in.Criteria {
		if seen[k.Code] {
			return core.Bad("DUPLICATE_CRITERION", "A criterion code appears twice.")
		}
		seen[k.Code] = true
		total += k.WeightBPS
		if k.Price {
			prices++
		}
	}
	if total != 10000 || prices != 1 || len(in.Criteria) < 2 {
		return core.Bad("INVALID_CRITERIA", "The weights add up to 10000, with one price criterion and at least one other.")
	}
	slices.Sort(in.Services)
	in.Services = slices.Compact(in.Services)
	for _, s := range in.Services {
		if ok, err := c.Exists(`current_services WHERE code=$1 AND active`, s); err != nil || !ok {
			return errors.Join(err, core.Missing("service"))
		}
	}
	for _, w := range in.Invite {
		if w == p.Org {
			return core.Refuse("SELF_DEALING", "The issuer cannot bid.")
		}
		if ok, err := c.Exists(`workspaces WHERE id=$1 AND state='ACTIVE'`, w); err != nil || !ok {
			return errors.Join(err, core.Missing("workspace"))
		}
	}
	if in.Visibility == "INVITED" && len(in.Invite) == 0 && c.ID("id").IsZero() {
		return core.Bad("INVITATIONS_REQUIRED", "Invite at least one professional.")
	}
	return nil
}

// files reads the documents that the issuer uploaded.
func (m *Module) files(c *core.C, p engagements.Party, in Input) ([]Document, error) {
	out := []Document{}
	for _, d := range in.Documents {
		f, err := p.File(c, d.MediaID)
		if err != nil {
			return nil, err
		}
		out = append(out, Document{d.MediaID, d.Label, f.SHA256})
	}
	return out, nil
}

func (m *Module) create(c *core.C, p engagements.Party, in Input, docs []Document) (Tender, error) {
	if err := m.check(c, p, &in); err != nil {
		return Tender{}, err
	}
	in.Documents = docs
	t := Tender{Base: core.Base{ID: ids.New(), State: "DRAFT"}, Terms: in.Terms, PartyDomain: string(p.Domain), PartyID: p.ID, IssuerName: in.IssuerName, Revision: 1}
	if !p.Org.IsZero() {
		t.PartyOrg = &p.Org
	}
	if p.Domain == platform.DomainProfessionalServices {
		t.WorkspaceID = p.Org
	}
	t, err := core.Insert(c, "tenders", t)
	if err != nil {
		return t, err
	}
	c.Audit("tender.drafted", "tender", t.ID, map[string]any{"by": p.Name()})
	return t, invite(c, t, in.Invite)
}

func invite(c *core.C, t Tender, list []ids.ID) error {
	for _, w := range list {
		n, err := c.Exec(`INSERT INTO tender_invitations(tender_id,workspace_id) VALUES($1,$2) ON CONFLICT DO NOTHING`, t.ID, w)
		if err == nil && n == 1 && t.State == "OPEN" {
			err = tell(c, w, "You are invited to a tender", t.ID, "tender-invite:"+t.ID.String())
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func tell(c *core.C, workspace ids.ID, title string, tender ids.ID, dedupe string) error {
	var to []ids.ID
	if _, err := c.Scan([]any{&to}, `SELECT coalesce(array_agg(account_id),'{}') FROM (SELECT account_id FROM workspace_memberships WHERE workspace_id=$1 AND state='ACTIVE' AND roles && $2 ORDER BY created_at LIMIT 10) x`, workspace, []string{core.RoleProprietor, core.RoleLead}); err != nil {
		return err
	}
	for _, id := range to {
		if err := c.Notify(core.Notice{Kind: "TENDER", Account: id, Workspace: workspace, Title: title, Message: "Open the app to see it.", LinkType: "tender", Link: tender, Dedupe: dedupe + ":" + workspace.String() + ":" + id.String()}); err != nil {
			return err
		}
	}
	return nil
}

func tellIssuer(c *core.C, t Tender, title, dedupe string) error {
	return c.Notify(core.Notice{Kind: "TENDER", Domain: platform.Domain(t.PartyDomain), Recipient: t.PartyID, Title: title, Message: "Open the app to see it.", LinkType: "tender", Link: t.ID, Dedupe: dedupe})
}

func (m *Module) bidders(c *core.C, t Tender, states []string, title, dedupe string) error {
	list, err := core.All[Bid](c, `bids WHERE tender_id=$1 AND state=ANY($2)`, t.ID, states)
	if err != nil {
		return err
	}
	for _, b := range list {
		if err = tell(c, b.WorkspaceID, title, t.ID, dedupe); err != nil {
			return err
		}
	}
	return nil
}

// issued loads a tender of the party.
func issued(c *core.C, p engagements.Party, id ids.ID, lock bool) (Tender, error) {
	if p.Domain == "" {
		return Tender{}, core.Missing("tender")
	}
	cond, args := p.Match(2)
	q := `tenders WHERE id=$1 AND ` + cond
	if lock {
		q += " FOR UPDATE"
	}
	return core.One[Tender](c, "tender", q, append([]any{id}, args...)...)
}

func (m *Module) change(c *core.C, p engagements.Party, in Input, docs []Document) (Tender, error) {
	t, err := issued(c, p, c.ID("id"), true)
	if err != nil {
		return t, err
	}
	if t.State != "DRAFT" && (t.State != "OPEN" || !t.ClosesAt.After(c.Now())) {
		return t, core.Refuse("TENDER_CLOSED", "This tender can no longer change.")
	}
	if err = m.check(c, p, &in); err != nil {
		return t, err
	}
	in.Documents = docs
	if t.State == "OPEN" {
		if len(strings.TrimSpace(in.Note)) < 5 {
			return t, core.Bad("REASON_REQUIRED", "Tell the bidders what changed and why.")
		}
		if in.Visibility != t.Visibility || in.TwoEnvelope != t.TwoEnvelope || in.Currency != t.Currency || in.ClosesAt.Before(t.ClosesAt) {
			return t, core.Refuse("RULES_FIXED", "The rules of an open tender stay, and its deadline cannot move closer.")
		}
	}
	set := core.Set{}
	raw, _ := json.Marshal(in.Terms)
	_ = json.Unmarshal(raw, &set)
	set["criteria"], set["documents"], set["services"], set["deliverables"], set["closes_at"], set["budget_minor"], set["property_ref"], set["project_ref"], set["minimum_score"] = in.Criteria, in.Documents, in.Services, in.Deliverables, in.ClosesAt, in.BudgetMinor, in.PropertyRef, in.ProjectRef, in.MinimumScore
	set["issuer_name"] = in.IssuerName
	if t.State == "OPEN" {
		set["revision"] = t.Revision + 1
	}
	if t, err = core.Update[Tender](c, "tenders", t.ID, in.Version, set); err != nil {
		return t, err
	}
	if err = invite(c, t, in.Invite); err != nil || t.State == "DRAFT" {
		return t, err
	}
	c.Audit("tender.amended", "tender", t.ID, map[string]any{"revision": t.Revision, "by": p.Name()})
	if err = m.record(c, t, in.Note); err != nil {
		return t, err
	}
	if _, err = core.Insert(c, "tender_messages", Message{ID: ids.New(), TenderID: t.ID, Kind: "AMENDMENT", Body: in.Note, Author: "ISSUER", Public: true}); err != nil {
		return t, err
	}
	return t, m.bidders(c, t, []string{"DRAFT", "SUBMITTED"}, "A tender changed; confirm your bid again", fmt.Sprintf("tender-amend:%s:%d", t.ID, t.Revision))
}

func (m *Module) record(c *core.C, t Tender, note string) error {
	raw, _ := json.Marshal(t.Terms)
	_, err := c.Exec(`INSERT INTO tender_revisions(tender_id,revision,terms,digest,note) VALUES($1,$2,$3,$4,$5)`, t.ID, t.Revision, raw, digest(t.Terms), note)
	return errors.Join(err, m.changed(c, t))
}

func (m *Module) changed(c *core.C, t Tender) error {
	return c.Emit(Changed, "tender", t.ID, map[string]any{"tender_id": t.ID, "party_domain": t.PartyDomain, "party_id": t.PartyID, "party_org": t.PartyOrg, "state": t.State, "revision": t.Revision, "awarded_bid": t.AwardedBid})
}

func (m *Module) publish(c *core.C, p engagements.Party, _ core.None) (Tender, error) {
	t, err := issued(c, p, c.ID("id"), true)
	if err != nil {
		return t, err
	}
	if t.ClosesAt.Before(c.Now().Add(time.Hour)) {
		return t, core.Bad("INVALID_DEADLINE", "The deadline is too close. Change it first.")
	}
	if t, err = core.Transition[Tender](c, "tenders", t.Base, "OPEN", core.Set{"published_at": c.Now()}); err != nil {
		return t, err
	}
	c.Audit("tender.published", "tender", t.ID, map[string]any{"digest": digest(t.Terms), "by": p.Name()})
	if err = m.record(c, t, "Published"); err != nil {
		return t, err
	}
	var invited []ids.ID
	if _, err = c.Scan([]any{&invited}, `SELECT coalesce(array_agg(workspace_id),'{}') FROM tender_invitations WHERE tender_id=$1`, t.ID); err != nil {
		return t, err
	}
	for _, w := range invited {
		if err = tell(c, w, "You are invited to a tender", t.ID, "tender-invite:"+t.ID.String()); err != nil {
			return t, err
		}
	}
	return t, nil
}

func (m *Module) cancel(c *core.C, p engagements.Party, in engagements.Reason) (Tender, error) {
	t, err := issued(c, p, c.ID("id"), true)
	if err != nil {
		return t, err
	}
	if t, err = core.Transition[Tender](c, "tenders", t.Base, "CANCELLED", core.Set{"end_reason": in.Reason}); err != nil {
		return t, err
	}
	c.Audit("tender.cancelled", "tender", t.ID, map[string]any{"by": p.Name()})
	return t, errors.Join(m.bidders(c, t, []string{"DRAFT", "SUBMITTED"}, "A tender was cancelled", "tender-cancel:"+t.ID.String()), m.changed(c, t))
}

// again copies a tender that ended without a contract into a new draft.
func (m *Module) again(c *core.C, p engagements.Party, _ core.None) (Tender, error) {
	t, err := issued(c, p, c.ID("id"), true)
	if err != nil {
		return t, err
	}
	if t.State != "CANCELLED" {
		return t, core.Refuse("TENDER_NOT_ENDED", "Cancel the tender before you repeat it.")
	}
	n := Tender{Base: core.Base{ID: ids.New(), State: "DRAFT", WorkspaceID: t.WorkspaceID}, Terms: t.Terms, PartyDomain: t.PartyDomain, PartyID: p.ID, PartyOrg: t.PartyOrg, IssuerName: t.IssuerName, PreviousID: &t.ID, Revision: 1}
	if n, err = core.Insert(c, "tenders", n); err != nil {
		return n, err
	}
	_, err = c.Exec(`INSERT INTO tender_invitations(tender_id,workspace_id) SELECT $1,workspace_id FROM tender_invitations WHERE tender_id=$2`, n.ID, t.ID)
	return n, err
}

// Message is a question, an answer or an amendment.
type Message struct {
	ID          ids.ID    `json:"id"`
	TenderID    ids.ID    `json:"tender_id"`
	WorkspaceID *ids.ID   `json:"workspace_id"`
	Kind        string    `json:"kind"`
	ReplyTo     *ids.ID   `json:"reply_to"`
	Body        string    `json:"body"`
	Author      string    `json:"author"`
	Public      bool      `json:"public"`
	CreatedAt   time.Time `json:"created_at"`
}

// Say is the text of a message.
type Say struct {
	Body string `json:"body" schema:"required,min=5,max=3000"`
}

// Reply answers a question or an appeal.
type Reply struct {
	Say
	MessageID ids.ID `json:"message_id" schema:"required"`
}

// reply answers a question for every bidder at once, without naming who
// asked. The answer to an appeal goes only to the one who appealed.
func (m *Module) reply(c *core.C, p engagements.Party, in Reply) (Message, error) {
	t, err := issued(c, p, c.ID("id"), false)
	if err != nil {
		return Message{}, err
	}
	q, err := core.One[Message](c, "question", `tender_messages WHERE id=$1 AND tender_id=$2 AND kind IN ('QUESTION','APPEAL')`, in.MessageID, t.ID)
	if err != nil {
		return q, err
	}
	a := Message{ID: ids.New(), TenderID: t.ID, Kind: "ANSWER", ReplyTo: &q.ID, Body: in.Body, Author: "ISSUER", Public: true}
	if q.Kind == "APPEAL" {
		a.Kind, a.Public, a.WorkspaceID = "APPEAL_ANSWER", false, q.WorkspaceID
	}
	if a, err = core.Insert(c, "tender_messages", a); err != nil {
		return a, err
	}
	if q.Kind == "APPEAL" {
		return a, tell(c, *q.WorkspaceID, "Your appeal was answered", t.ID, "appeal:"+q.ID.String())
	}
	return a, m.bidders(c, t, []string{"DRAFT", "SUBMITTED"}, "A question about a tender was answered", "tender-answer:"+a.ID.String())
}

// Score is an evaluator's judgement of the criteria other than price.
type Score struct {
	Digest    string  `json:"digest" schema:"required,min=64,max=64"`
	Statement string  `json:"statement" schema:"required,min=20,max=2000"` // about conflicts of interest
	Conflict  bool    `json:"conflict_of_interest"`
	Scores    []Point `json:"scores" schema:"required,items=20"`
}

// Point is one score out of 100 with its reason.
type Point struct {
	Code      string `json:"code" schema:"required,format=code"`
	Points    int64  `json:"points" schema:"min=0,max=100"`
	Rationale string `json:"rationale" schema:"required,min=5,max=2000"`
}

// open closes the submission phase after the deadline. Bids that did not
// confirm the current terms, or whose authors lost their standing, are out.
func (m *Module) open(c *core.C, p engagements.Party, _ core.None) (Tender, error) {
	t, err := issued(c, p, c.ID("id"), true)
	if err != nil {
		return t, err
	}
	if t.State == "OPEN" && t.ClosesAt.After(c.Now()) {
		return t, core.Refuse("STILL_OPEN", "Bids stay sealed until the deadline.")
	}
	if t.State != "OPEN" {
		return t, core.Refuse("ALREADY_OPENED", "The bids were opened before.")
	}
	list, err := core.All[Bid](c, `bids WHERE tender_id=$1 AND state='SUBMITTED' ORDER BY id FOR UPDATE`, t.ID)
	if err != nil {
		return t, err
	}
	for _, b := range list {
		note := ""
		if b.TenderRevision != t.Revision {
			note = "The bid was not confirmed after the tender changed."
		} else if err = m.standing(c, t, b); err != nil {
			if core.Code(err) == "" {
				return t, err
			}
			note = "A bidder was not eligible at opening."
		}
		if note != "" {
			if _, err = core.Transition[Bid](c, "bids", b.Base, "INADMISSIBLE", core.Set{"note": note}); err != nil {
				return t, err
			}
			if err = tell(c, b.WorkspaceID, "Your bid was not admitted", t.ID, "bid-out:"+b.ID.String()); err != nil {
				return t, err
			}
		}
	}
	to, set := "PRICED", core.Set{"opened_at": c.Now(), "priced_at": c.Now()}
	if t.TwoEnvelope {
		to = "EVALUATION"
		delete(set, "priced_at")
	}
	if t, err = core.Transition[Tender](c, "tenders", t.Base, to, set); err != nil {
		return t, err
	}
	c.Audit("tender.opened", "tender", t.ID, map[string]any{"by": p.Name(), "bids": len(list)})
	return t, m.changed(c, t)
}

// prices opens the second envelope once every admitted bid has a score.
func (m *Module) prices(c *core.C, p engagements.Party, _ core.None) (Tender, error) {
	t, err := issued(c, p, c.ID("id"), true)
	if err != nil {
		return t, err
	}
	if missing, err := c.Exists(`bids b WHERE b.tender_id=$1 AND b.state='SUBMITTED' AND NOT EXISTS(SELECT 1 FROM bid_scores s WHERE s.bid_id=b.id)`, t.ID); err != nil || missing {
		return t, errors.Join(err, core.Refuse("SCORES_MISSING", "Score every admitted bid before the prices are opened."))
	}
	if t, err = core.Transition[Tender](c, "tenders", t.Base, "PRICED", core.Set{"priced_at": c.Now()}); err != nil {
		return t, err
	}
	c.Audit("tender.prices_opened", "tender", t.ID, map[string]any{"by": p.Name()})
	return t, m.changed(c, t)
}

// evaluator refuses someone who works for a bidder.
func evaluator(c *core.C, t Tender, p engagements.Party) error {
	if p.Domain != platform.DomainProfessionalServices {
		return nil
	}
	hit, err := c.Exists(`workspace_memberships w WHERE w.account_id=$2 AND w.state='ACTIVE' AND w.workspace_id IN (SELECT workspace_id FROM bids WHERE tender_id=$1 AND state IN ('SUBMITTED','AWARDED') UNION SELECT q.workspace_id FROM bid_partners q JOIN bids b ON b.id=q.bid_id WHERE b.tender_id=$1 AND q.state='ACCEPTED')`, t.ID, p.ID)
	if err == nil && hit {
		err = core.Denied("CONFLICT_BLOCKED", "You work for a bidder, so you cannot judge this tender.")
	}
	return err
}

func (m *Module) score(c *core.C, p engagements.Party, in Score) (Scored, error) {
	b, t, err := judged(c, p, c.ID("id"))
	if err != nil {
		return Scored{}, err
	}
	if t.State != "EVALUATION" && t.State != "PRICED" || t.TwoEnvelope && t.State != "EVALUATION" {
		return Scored{}, core.Refuse("NOT_IN_EVALUATION", "Bids are scored after opening and, with two envelopes, before the prices are known.")
	}
	if b.State != "SUBMITTED" || b.Digest != in.Digest {
		return Scored{}, core.Refuse("BID_CHANGED", "This is not the admitted bid you were shown.")
	}
	if in.Conflict {
		return Scored{}, core.Denied("CONFLICT_BLOCKED", "Somebody without a conflict of interest must judge this bid.")
	}
	if err = evaluator(c, t, p); err != nil {
		return Scored{}, err
	}
	want := map[string]bool{}
	for _, k := range t.Criteria {
		if !k.Price {
			want[k.Code] = true
		}
	}
	for _, s := range in.Scores {
		if !want[s.Code] {
			return Scored{}, core.Bad("UNKNOWN_CRITERION", "Score each published criterion once. The price is calculated.")
		}
		delete(want, s.Code)
	}
	if len(want) > 0 {
		return Scored{}, core.Bad("SCORES_MISSING", "Score every published criterion.")
	}
	s, err := core.Insert(c, "bid_scores", Scored{ID: ids.New(), BidID: b.ID, TenderID: t.ID, Evaluator: p.Name(), Statement: in.Statement, Scores: in.Scores, BidDigest: b.Digest})
	if err == nil {
		c.Audit("bid.scored", "tender", t.ID, map[string]any{"bid_id": b.ID, "by": p.Name()})
	}
	return s, err
}

// Scored is a recorded judgement; it is never edited.
type Scored struct {
	ID        ids.ID    `json:"id"`
	BidID     ids.ID    `json:"bid_id"`
	TenderID  ids.ID    `json:"tender_id"`
	Evaluator string    `json:"evaluator"`
	Statement string    `json:"statement"`
	Scores    []Point   `json:"scores"`
	BidDigest string    `json:"bid_digest"`
	CreatedAt time.Time `json:"created_at"`
}

func judged(c *core.C, p engagements.Party, id ids.ID) (Bid, Tender, error) {
	b, err := core.One[Bid](c, "bid", `bids WHERE id=$1 AND state IN ('SUBMITTED','INADMISSIBLE','REJECTED','AWARDED')`, id)
	if err != nil {
		return b, Tender{}, err
	}
	t, err := issued(c, p, b.TenderID, true)
	if err != nil || t.State == "DRAFT" || t.State == "OPEN" {
		return Bid{}, t, core.Missing("bid")
	}
	return b, t, nil
}

// Ranked is an opened bid. The price is absent while its envelope is closed.
type Ranked struct {
	ID             ids.ID          `json:"id"`
	WorkspaceID    ids.ID          `json:"workspace_id"`
	Bidder         string          `json:"bidder"`
	State          string          `json:"state"`
	Service        string          `json:"service"`
	Arrangement    string          `json:"arrangement"`
	Digest         string          `json:"digest"`
	SubmittedAt    *time.Time      `json:"submitted_at"`
	Proposal       json.RawMessage `json:"proposal"`
	Interests      json.RawMessage `json:"interests"`
	Partners       []Partner       `json:"partners"`
	AmountMinor    *int64          `json:"amount_minor"`
	ExpenseMinor   *int64          `json:"expense_minor"`
	TechnicalScore string          `json:"technical_score"` // out of 100, average of evaluators
	PriceScore     string          `json:"price_score"`
	TotalScore     string          `json:"total_score"`
	Rank           int             `json:"rank"`
	Note           string          `json:"note"`
	Scores         []Scored        `json:"scores"`
}

// Comparison lists the opened bids in order of merit.
type Comparison struct {
	Items  []Ranked `json:"items"`
	Method string   `json:"method"`
}

func (m *Module) compare(c *core.C, t Tender) (Comparison, error) {
	out := Comparison{Items: []Ranked{}, Method: "Technical points are the weighted average of all evaluators. The price scores 100 times the lowest admitted price divided by the bid's price. Bids below the minimum technical score are not ranked."}
	bids, err := core.All[Bid](c, `bids WHERE tender_id=$1 AND state IN ('SUBMITTED','INADMISSIBLE','REJECTED','AWARDED') ORDER BY id LIMIT 1000`, t.ID)
	if err != nil {
		return out, err
	}
	scores, err := core.All[Scored](c, `bid_scores WHERE tender_id=$1 ORDER BY id`, t.ID)
	if err != nil {
		return out, err
	}
	priced := t.State == "PRICED" || t.State == "AWARDED" || t.State == "CANCELLED" && t.PricedAt != nil
	weight, priceWeight, technical := map[string]int64{}, int64(0), int64(0)
	for _, k := range t.Criteria {
		if k.Price {
			priceWeight = k.WeightBPS
		} else {
			weight[k.Code] = k.WeightBPS
			technical += k.WeightBPS
		}
	}
	type sum struct{ total, tech *big.Rat }
	sums := map[ids.ID]sum{}
	low := int64(0)
	for _, b := range bids {
		x := Ranked{ID: b.ID, WorkspaceID: b.WorkspaceID, State: b.State, Service: b.Service, Arrangement: b.Arrangement, Digest: b.Digest, SubmittedAt: b.SubmittedAt, Proposal: b.Proposal, Interests: b.Interests, Note: b.Note, Scores: []Scored{}}
		if x.Partners, err = partners(c, b.ID); err != nil {
			return out, err
		}
		if !priced {
			for i := range x.Partners {
				x.Partners[i].ShareMinor = 0
			}
		} else {
			x.AmountMinor, x.ExpenseMinor = &b.AmountMinor, &b.ExpenseMinor
		}
		if _, err = c.Scan([]any{&x.Bidder}, `SELECT w.name FROM workspaces w WHERE w.id=$1`, b.WorkspaceID); err != nil {
			return out, err
		}
		tech := new(big.Rat)
		for _, s := range scores {
			if s.BidID != b.ID {
				continue
			}
			x.Scores = append(x.Scores, s)
			for _, q := range s.Scores {
				tech.Add(tech, big.NewRat(q.Points*weight[q.Code], technical))
			}
		}
		if n := len(x.Scores); n > 0 {
			tech.Quo(tech, core.Whole(int64(n)))
			x.TechnicalScore = tech.FloatString(2)
			if (b.State == "SUBMITTED" || b.State == "AWARDED" || b.State == "REJECTED") && tech.Cmp(core.Whole(int64(t.MinimumScore))) >= 0 {
				sums[b.ID] = sum{tech: tech}
				if low == 0 || b.AmountMinor < low {
					low = b.AmountMinor
				}
			}
		}
		out.Items = append(out.Items, x)
	}
	if priced {
		for i := range out.Items {
			x := &out.Items[i]
			s, ok := sums[x.ID]
			if !ok {
				continue
			}
			price := new(big.Rat).SetFrac(new(big.Int).Mul(big.NewInt(100), big.NewInt(low)), big.NewInt(*x.AmountMinor))
			s.total = new(big.Rat).Add(new(big.Rat).Mul(s.tech, big.NewRat(technical, 10000)), new(big.Rat).Mul(price, big.NewRat(priceWeight, 10000)))
			sums[x.ID] = s
			x.PriceScore, x.TotalScore = price.FloatString(2), s.total.FloatString(2)
		}
		sort.SliceStable(out.Items, func(i, j int) bool {
			a, b := sums[out.Items[i].ID].total, sums[out.Items[j].ID].total
			return a != nil && (b == nil || a.Cmp(b) > 0)
		})
		for i := range out.Items {
			switch s := sums[out.Items[i].ID].total; {
			case s == nil:
			case i > 0 && s.Cmp(sums[out.Items[i-1].ID].total) == 0:
				out.Items[i].Rank = out.Items[i-1].Rank
			default:
				out.Items[i].Rank = i + 1
			}
		}
	}
	return out, nil
}

// AwardInput chooses one exact bid.
type AwardInput struct {
	BidID  ids.ID `json:"bid_id" schema:"required"`
	Digest string `json:"digest" schema:"required,min=64,max=64"`
	Reason string `json:"reason" schema:"required,min=5,max=2000"`
}

func (m *Module) award(c *core.C, p engagements.Party, in AwardInput) (Tender, error) {
	t, err := issued(c, p, c.ID("id"), true)
	if err != nil {
		return t, err
	}
	if t.State == "AWARDED" && *t.AwardedBid == in.BidID {
		return t, nil // the same decision, sent again
	}
	if t.State != "PRICED" {
		return t, core.Refuse("NOT_READY_FOR_AWARD", "Open and score the bids first.")
	}
	b, err := core.One[Bid](c, "bid", `bids WHERE id=$1 AND tender_id=$2 FOR UPDATE`, in.BidID, t.ID)
	if err != nil {
		return t, err
	}
	if b.State != "SUBMITTED" || b.Digest != in.Digest {
		return t, core.Refuse("BID_CHANGED", "This is not the admitted bid you were shown.")
	}
	all, err := m.compare(c, t)
	if err != nil {
		return t, err
	}
	i := slices.IndexFunc(all.Items, func(x Ranked) bool { return x.ID == b.ID })
	won := all.Items[i]
	if won.Rank == 0 {
		return t, core.Refuse("BID_NOT_RANKED", "This bid has no score or is below the published minimum.")
	}
	if won.Rank != 1 && len(in.Reason) < 40 {
		return t, core.Bad("REASON_REQUIRED", "Explain in more detail why the first-ranked bid does not win.")
	}
	if err = evaluator(c, t, p); err != nil {
		return t, err
	}
	if !p.Org.IsZero() && !slices.ContainsFunc(won.Scores, func(s Scored) bool { return s.Evaluator != p.Name() }) {
		return t, core.Denied("SECOND_PERSON_REQUIRED", "Someone other than the evaluator must award.")
	}
	if err = m.standing(c, t, b); err != nil {
		return t, err
	}
	if b, err = core.Transition[Bid](c, "bids", b.Base, "AWARDED", core.Set{"note": in.Reason}); err != nil {
		return t, err
	}
	if t, err = core.Transition[Tender](c, "tenders", t.Base, "AWARDED", core.Set{"awarded_bid": b.ID, "awarded_by": p.Name(), "end_reason": in.Reason}); err != nil {
		return t, err
	}
	c.Audit("tender.awarded", "tender", t.ID, map[string]any{"bid_id": b.ID, "digest": b.Digest, "rank": won.Rank, "by": p.Name()})
	if _, err = c.Exec(`UPDATE bids SET state='REJECTED',version=version+1,updated_at=now(),note='Another bid was selected.' WHERE tender_id=$1 AND state='SUBMITTED'`, t.ID); err != nil {
		return t, err
	}
	if err = m.contract(c, p, t, b); err != nil {
		return t, err
	}
	return t, errors.Join(tell(c, b.WorkspaceID, "Your bid won", t.ID, "bid-won:"+b.ID.String()), m.bidders(c, t, []string{"REJECTED"}, "A tender was decided", "tender-decided:"+t.ID.String()), m.changed(c, t))
}

// contract opens one request for each member of the winning team. In a joint
// bid all contract with the issuer; otherwise partners work for the leader.
func (m *Module) contract(c *core.C, p engagements.Party, t Tender, b Bid) error {
	team, err := partners(c, b.ID)
	if err != nil {
		return err
	}
	group := ids.New()
	base := engagements.Work{Jurisdiction: t.Jurisdiction, PropertyRef: t.PropertyRef, PropertyLabel: t.PropertyLabel, ProjectRef: t.ProjectRef, Purpose: "Awarded tender: " + t.Title, Deliverables: t.Deliverables[:min(len(t.Deliverables), 30)], Currency: t.Currency, Confidential: true, PartyRole: t.PartyRole, AuthorityReference: t.AuthorityReference, JointGroup: &group}
	lead := base
	lead.Service, lead.Scope, lead.JointLead = b.Service, cut(t.Scope), true
	own := b.AmountMinor
	for _, x := range team {
		if x.State != "ACCEPTED" {
			continue
		}
		w := base
		w.Service, w.Scope = x.Service, cut(x.Responsibility)
		from, name := p, t.IssuerName
		if b.Arrangement == "SUBCONTRACT" {
			from = engagements.Party{Domain: platform.DomainProfessionalServices, ID: b.LeadID, Org: b.WorkspaceID}
			if _, err = c.Scan([]any{&name}, `SELECT name FROM workspaces WHERE id=$1`, b.WorkspaceID); err != nil {
				return err
			}
			w.PartyRole = "CONTRACTOR"
		} else {
			own -= x.ShareMinor
		}
		if _, err = m.Engagements.FromAward(c, engagements.Award{Work: w, Party: from, Name: name, Workspace: x.WorkspaceID, Lead: *x.AccountID, Origin: x.ID, Amount: x.ShareMinor}); err != nil {
			return err
		}
	}
	_, err = m.Engagements.FromAward(c, engagements.Award{Work: lead, Party: p, Name: t.IssuerName, Workspace: b.WorkspaceID, Lead: b.LeadID, Origin: b.ID, Amount: own, Expenses: b.ExpenseMinor})
	return err
}

func cut(s string) string {
	if r := []rune(s); len(r) > 5000 {
		return string(r[:4999]) + "…"
	}
	return s
}

// standing checks that everybody who bids may do the work now.
func (m *Module) standing(c *core.C, t Tender, b Bid) error {
	one := func(workspace, account ids.ID, service string) error {
		if ok, err := c.Exists(`workspaces w JOIN workspace_memberships k ON k.workspace_id=w.id AND k.account_id=$2 AND k.state='ACTIVE' LEFT JOIN firms f ON f.id=w.firm_id WHERE w.id=$1 AND w.state='ACTIVE' AND (w.firm_id IS NULL OR f.state='VERIFIED' AND (f.expires_at IS NULL OR f.expires_at>$3))`, workspace, account, c.Now()); err != nil || !ok {
			return errors.Join(err, core.Denied("BIDDER_NOT_ELIGIBLE", "A practice in the bid is not currently verified."))
		}
		e, err := credentials.Eligible(c, account, service, t.Jurisdiction, false)
		if err == nil && !e.Eligible {
			err = core.Denied("BIDDER_NOT_ELIGIBLE", "A professional in the bid is not eligible: "+e.Reason)
		}
		return err
	}
	if err := one(b.WorkspaceID, b.LeadID, b.Service); err != nil {
		return err
	}
	team, err := partners(c, b.ID)
	if err != nil {
		return err
	}
	covered := []string{b.Service}
	if ok, err := c.Exists(`workspace_memberships WHERE workspace_id=$1 AND account_id=$2 AND state='ACTIVE'`, t.WorkspaceID, b.LeadID); err != nil || ok {
		return errors.Join(err, core.Denied("CONFLICT_BLOCKED", "A member of the issuer cannot bid."))
	}
	for _, x := range team {
		switch x.State {
		case "INVITED":
			return core.Refuse("PARTNER_NOT_ACCEPTED", "A partner has not agreed to the bid yet.")
		case "ACCEPTED":
			covered = append(covered, x.Service)
			if err = one(x.WorkspaceID, *x.AccountID, x.Service); err != nil {
				return err
			}
		}
	}
	for _, s := range t.Services {
		if !slices.Contains(covered, s) {
			return core.Refuse("SERVICE_NOT_COVERED", "Nobody in the bid covers "+s+".")
		}
	}
	return nil
}

// Sweep reminds issuers whose bids can be opened.
func (m *Module) Sweep(c *core.C) error {
	return c.InTx(func() error {
		list, err := core.All[Tender](c, `tenders WHERE state='OPEN' AND closes_at<=$1 AND closes_at>$1::timestamptz-interval '2 days' LIMIT 200`, c.Now())
		if err != nil {
			return err
		}
		for _, t := range list {
			if err = tellIssuer(c, t, "The deadline of your tender has passed", "tender-due:"+t.ID.String()); err != nil {
				return err
			}
		}
		return nil
	})
}

// current refuses work for a practice that is not verified.
func current(c *core.C) error { return workspaces.Verified(c) }

// Blockers keeps a practice open while it runs a tender or has a bid in one.
func (m *Module) Blockers(c *core.C, spaces []ids.ID) ([]string, error) {
	open, err := c.Exists(`tenders WHERE workspace_id=ANY($1) AND state IN ('OPEN','EVALUATION','PRICED')`, spaces)
	if err != nil {
		return nil, err
	}
	bids, err := c.Exists(`bids WHERE workspace_id=ANY($1) AND state='SUBMITTED'`, spaces)
	if err != nil || !open && !bids {
		return nil, err
	}
	return []string{"Finish or cancel tenders and withdraw bids first."}, nil
}
