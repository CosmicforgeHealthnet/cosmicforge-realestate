package engagements

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/credentials"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/directory"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/workspaces"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

// Request is work a client asks a workspace for.
type Request struct {
	core.Base
	ClientID           ids.ID     `json:"client_id"`
	OfferingID         *ids.ID    `json:"offering_id"`
	Service            string     `json:"service"`
	Jurisdiction       string     `json:"jurisdiction"`
	AssigneeID         *ids.ID    `json:"assignee_id"`
	PartyDomain        string     `json:"party_domain"`
	PartyID            *ids.ID    `json:"party_id"`
	PartyOrg           *ids.ID    `json:"party_org"`
	PartyRole          string     `json:"party_role"`
	AuthorityReference string     `json:"authority_reference"`
	OriginType         string     `json:"origin_type"`
	OriginID           ids.ID     `json:"origin_id"`
	PropertyRef        *ids.ID    `json:"property_ref"`
	PropertyLabel      string     `json:"property_label"`
	ProjectRef         *ids.ID    `json:"project_ref"`
	SaleRef            *ids.ID    `json:"sale_ref"`
	Purpose            string     `json:"purpose"`
	Scope              string     `json:"scope"`
	Deliverables       []string   `json:"deliverables"`
	Deadline           *time.Time `json:"deadline"`
	Currency           string     `json:"currency"`
	Confidential       bool       `json:"confidential"`
	JointGroup         *ids.ID    `json:"joint_group"`
	JointLead          bool       `json:"joint_lead"`
	AgreedMinor        *int64     `json:"agreed_minor"` // fixed by an award
	AgreedExpenseMinor *int64     `json:"agreed_expense_minor"`
	AnswerReason       string     `json:"answer_reason"`
	ExpiresAt          time.Time  `json:"expires_at"`
}

// Work describes what is wanted; both sides use it.
type Work struct {
	Service            string    `json:"service" schema:"required,format=code"`
	Jurisdiction       string    `json:"jurisdiction" schema:"required,format=region"`
	PropertyRef        *ids.ID   `json:"property_ref"`
	PropertyLabel      string    `json:"property_label" schema:"max=200"`
	ProjectRef         *ids.ID   `json:"project_ref"`
	SaleRef            *ids.ID   `json:"sale_ref"`
	Purpose            string    `json:"purpose" schema:"required,min=5,max=300"`
	Scope              string    `json:"scope" schema:"required,min=10,max=5000"`
	Deliverables       []string  `json:"deliverables" schema:"max=200,items=30"`
	Deadline           core.Date `json:"deadline" schema:"format=date"`
	Currency           string    `json:"currency" schema:"required,format=currency"`
	Confidential       bool      `json:"confidential"`
	PartyRole          string    `json:"party_role" schema:"required,enum=BUYER|SELLER|OWNER|TENANT|LANDLORD|DEVELOPER|LENDER|INSURER|MANAGER|CONTRACTOR|OTHER"`
	AuthorityReference string    `json:"authority_reference" schema:"max=200"`
	JointGroup         *ids.ID   `json:"joint_group"`
	JointLead          bool      `json:"joint_lead"`
}

// Invitation is a request from a user of another service.
type Invitation struct {
	Work
	OfferingID    ids.ID `json:"offering_id" schema:"required"`
	RequesterName string `json:"requester_name" schema:"required,min=2,max=150"`
	OriginType    string `json:"origin_type" schema:"required,format=code"`
	OriginID      ids.ID `json:"origin_id" schema:"required"`
}

// DirectRequest records an off-platform client's instruction.
type DirectRequest struct {
	Work
	ClientID ids.ID  `json:"client_id" schema:"required"`
	LeadID   *ids.ID `json:"lead_id"`
}

func (w Work) request(b core.Base) Request {
	r := Request{Base: b, Service: w.Service, Jurisdiction: w.Jurisdiction, PropertyRef: w.PropertyRef, PropertyLabel: w.PropertyLabel, ProjectRef: w.ProjectRef, SaleRef: w.SaleRef, Purpose: w.Purpose, Scope: w.Scope, Deliverables: w.Deliverables, Currency: w.Currency, Confidential: w.Confidential,
		PartyRole: w.PartyRole, AuthorityReference: w.AuthorityReference, JointGroup: w.JointGroup, JointLead: w.JointLead, ExpiresAt: time.Now().AddDate(0, 0, 30)}
	if w.Deadline != "" {
		t, _ := time.Parse(time.DateOnly, w.Deadline)
		r.Deadline = &t
	}
	return r
}

// invite accepts a request from a source service for a listed offering.
func (m *Module) invite(c *core.C, p Party, in Invitation) (Request, error) {
	card, err := directory.Published(c, in.OfferingID, in.Jurisdiction)
	if err != nil {
		return Request{}, err
	}
	if card.Service != in.Service {
		return Request{}, core.Bad("SERVICE_MISMATCH", "The offering is for %s.", card.Service)
	}
	r := in.request(core.Base{ID: ids.New(), WorkspaceID: card.WorkspaceID, State: "OPEN"})
	if r.ClientID, err = PlatformClient(c, card.WorkspaceID, p, in.RequesterName); err != nil {
		return r, err
	}
	r.OfferingID, r.OriginType, r.OriginID, r.PartyDomain, r.PartyID = &in.OfferingID, in.OriginType, in.OriginID, string(p.Domain), &p.ID
	if !p.Org.IsZero() {
		r.PartyOrg = &p.Org
	}
	if n := len(card.Practitioners); n == 1 {
		r.AssigneeID = &card.Practitioners[0].AccountID
	}
	return m.open(c, r)
}

// Award opens the request that turns a won bid into a mandate. The quote must
// repeat the awarded price; conflict check and acceptance stay as usual.
type Award struct {
	Work
	Party     Party
	Name      string
	Workspace ids.ID
	Lead      ids.ID
	Origin    ids.ID
	Amount    int64
	Expenses  int64
}

// FromAward opens the request of an award.
func (m *Module) FromAward(c *core.C, a Award) (Request, error) {
	r := a.request(core.Base{ID: ids.New(), WorkspaceID: a.Workspace, State: "OPEN"})
	var err error
	if r.ClientID, err = PlatformClient(c, a.Workspace, a.Party, a.Name); err != nil {
		return r, err
	}
	r.OriginType, r.OriginID, r.AssigneeID, r.PartyDomain, r.PartyID, r.AgreedMinor, r.AgreedExpenseMinor = "TENDER_AWARD", a.Origin, &a.Lead, string(a.Party.Domain), &a.Party.ID, &a.Amount, &a.Expenses
	if !a.Party.Org.IsZero() {
		r.PartyOrg = &a.Party.Org
	}
	return m.open(c, r)
}

func (m *Module) direct(c *core.C, in DirectRequest) (Request, error) {
	if _, err := core.One[credentials.ServiceType](c, "service", `current_services WHERE code=$1 AND active`, in.Service); err != nil {
		return Request{}, err
	}
	k, err := core.Own[Client](c, "clients", "client", in.ClientID)
	if err != nil {
		return Request{}, err
	}
	if k.State != "ACTIVE" {
		return Request{}, core.Refuse("CLIENT_NOT_ACTIVE", "Reactivate the client first.")
	}
	r := in.request(c.New("OPEN"))
	r.ClientID, r.OriginType, r.OriginID, r.AssigneeID = k.ID, "DIRECT", r.ID, &c.P.Account
	if k.Kind == "PLATFORM" {
		r.PartyDomain, r.PartyID, r.PartyOrg = k.PartyDomain, k.PartyID, k.PartyOrg
	}
	if r, err = m.open(c, r); err != nil || in.LeadID == nil {
		return r, err
	}
	l, err := core.Lock[Lead](c, "leads", "lead", *in.LeadID)
	if err != nil {
		return r, err
	}
	_, err = core.Transition[Lead](c, "leads", l.Base, "PROPOSED", core.Set{"request_id": r.ID, "client_id": k.ID})
	return r, err
}

func (m *Module) open(c *core.C, r Request) (Request, error) {
	r.ExpiresAt = c.Now().AddDate(0, 0, 30)
	r, err := core.Insert(c, "service_requests", r)
	if err != nil {
		return r, err
	}
	c.Audit("request.opened", "request", r.ID, map[string]any{"service": r.Service, "origin_type": r.OriginType, "party_domain": r.PartyDomain})
	if r.PartyDomain != "" {
		if err = m.tellProvider(c, r.WorkspaceID, r.AssigneeID, "A new request for your services", "request", r.ID, "request:"+r.ID.String()); err != nil {
			return r, err
		}
	}
	return r, m.requestChanged(c, r)
}

func (m *Module) requestChanged(c *core.C, r Request) error {
	return c.Emit(RequestChanged, "request", r.ID, map[string]any{"request_id": r.ID, "workspace_id": r.WorkspaceID, "service": r.Service, "state": r.State, "party_domain": r.PartyDomain, "party_id": r.PartyID, "party_org": r.PartyOrg, "origin_type": r.OriginType, "origin_id": r.OriginID})
}

// RequestDetail is a request with everything both sides may see.
type RequestDetail struct {
	Request
	Quotes   []Quote   `json:"quotes"`
	Messages []Message `json:"messages"`
	Conflict *string   `json:"conflict"`
	Mandate  *ids.ID   `json:"mandate_id"`
}

// Message is one clarification.
type Message struct {
	ID        ids.ID    `json:"id"`
	RequestID ids.ID    `json:"request_id"`
	Side      string    `json:"side"`
	Author    string    `json:"author"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
}

func (m *Module) detail(c *core.C, r Request, client bool) (RequestDetail, error) {
	d := RequestDetail{Request: r}
	hidden := ""
	if client {
		hidden = ` AND state<>'DRAFT'`
	}
	var err error
	if d.Quotes, err = core.All[Quote](c, `quotes WHERE request_id=$1`+hidden+` ORDER BY revision DESC LIMIT 50`, r.ID); err != nil {
		return d, err
	}
	if d.Messages, err = core.All[Message](c, `request_messages WHERE request_id=$1 ORDER BY id LIMIT 200`, r.ID); err != nil {
		return d, err
	}
	if _, err = c.Scan([]any{&d.Conflict}, `SELECT outcome FROM conflict_checks WHERE request_id=$1 ORDER BY id DESC LIMIT 1`, r.ID); err != nil {
		return d, err
	}
	_, err = c.Scan([]any{&d.Mandate}, `SELECT id FROM mandates WHERE request_id=$1`, r.ID)
	return d, err
}

// partyRequest loads a request of the party.
func partyRequest(c *core.C, p Party, id ids.ID, lock bool) (Request, error) {
	cond, args := p.Match(2)
	q := `service_requests WHERE id=$1 AND ` + cond
	if lock {
		q += " FOR UPDATE"
	}
	return core.One[Request](c, "request", q, append([]any{id}, args...)...)
}

// MessageInput is a clarification.
type MessageInput struct {
	Body string `json:"body" schema:"required,min=2,max=3000"`
}

func (m *Module) message(c *core.C, r Request, side, author, body string) (Message, error) {
	if r.State != "OPEN" && r.State != "QUOTED" {
		return Message{}, core.Refuse("REQUEST_CLOSED", "This request is closed.")
	}
	v, err := core.Insert(c, "request_messages", Message{ID: ids.New(), RequestID: r.ID, Side: side, Author: author, Body: body})
	if err != nil {
		return v, err
	}
	if side == "CLIENT" {
		return v, m.tellProvider(c, r.WorkspaceID, r.AssigneeID, "A client answered or asked a question", "request", r.ID, "message:"+v.ID.String())
	}
	return v, m.tellClient(c, r.ClientID, "The professional answered or asked a question", "request", r.ID, "message:"+v.ID.String())
}

func (m *Module) providerMessage(c *core.C, in MessageInput) (Message, error) {
	r, err := core.Lock[Request](c, "service_requests", "request", c.ID("id"))
	if err != nil {
		return Message{}, err
	}
	return m.message(c, r, "PROVIDER", c.P.Name, in.Body)
}

// Answer declines or refers a request.
type Answer struct {
	Outcome string `json:"outcome" schema:"required,enum=DECLINED|REFERRED"`
	Reason  string `json:"reason" schema:"required,enum=OUTSIDE_COMPETENCE|CONFLICT|CAPACITY|TERMS|OUTSIDE_JURISDICTION|OTHER"`
	Note    string `json:"note" schema:"max=1000"`
}

func (m *Module) answer(c *core.C, in Answer) (Request, error) {
	r, err := core.Lock[Request](c, "service_requests", "request", c.ID("id"))
	if err != nil {
		return r, err
	}
	return m.closeRequest(c, r, in.Outcome, strings.TrimSpace(in.Reason+" "+in.Note), "WITHDRAWN")
}

// closeRequest ends a request and whatever quote is open on it.
func (m *Module) closeRequest(c *core.C, r Request, to, reason, quote string) (Request, error) {
	if _, err := c.Exec(`UPDATE quotes SET state=$2,version=version+1,updated_at=now() WHERE request_id=$1 AND state='ISSUED'`, r.ID, quote); err != nil {
		return r, err
	}
	r, err := core.Transition[Request](c, "service_requests", r.Base, to, core.Set{"answer_reason": reason})
	if err != nil {
		return r, err
	}
	if _, err = c.Exec(`UPDATE leads SET state='LOST',lost_reason=$2,version=version+1,updated_at=now() WHERE request_id=$1 AND state='PROPOSED'`, r.ID, to); err != nil {
		return r, err
	}
	c.Audit("request."+strings.ToLower(to), "request", r.ID, nil)
	return r, m.requestChanged(c, r)
}

// AssignInput names who handles a request.
type AssignInput struct {
	AccountID ids.ID `json:"account_id" schema:"required"`
}

func (m *Module) assign(c *core.C, in AssignInput) (Request, error) {
	r, err := core.Lock[Request](c, "service_requests", "request", c.ID("id"))
	if err != nil {
		return r, err
	}
	e, err := credentials.Eligible(c, in.AccountID, r.Service, r.Jurisdiction, false)
	if err = errors.Join(err, e.Err()); err != nil {
		return r, err
	}
	if ok, err := c.Exists(`workspace_memberships WHERE workspace_id=$1 AND account_id=$2 AND state='ACTIVE'`, c.P.Workspace, in.AccountID); err != nil || !ok {
		return r, errors.Join(err, core.Missing("member"))
	}
	return core.Update[Request](c, "service_requests", r.ID, r.Version, core.Set{"assignee_id": in.AccountID})
}

// Interest is a declared relationship to the matter.
type Interest struct {
	Code   string `json:"code" schema:"required,enum=FINANCIAL_INTEREST|OWNS_PROPERTY|RELATED_PARTY|PRIOR_WORK|OPPOSING_PARTY|CONTRACTOR_ON_PROJECT|DESIGNER_ON_PROJECT|EMPLOYMENT|OTHER"`
	Detail string `json:"detail" schema:"required,min=5,max=1000"`
}

// Finding is a conflict the service found by itself.
type Finding struct {
	Code     string `json:"code"`
	Detail   string `json:"detail"`
	Declared bool   `json:"declared"`
	Waivable bool   `json:"waivable"`
}

// Declaration is a conflict check of one professional.
type Declaration struct {
	Parties   []Relation `json:"parties" schema:"items=50"`
	Interests []Interest `json:"interests" schema:"items=20"`
	Statement string     `json:"statement" schema:"required,min=20,max=2000"`
}

// Conflict is a recorded check. Only its outcome is shared with the client,
// with the detail that a waiver needs.
type Conflict struct {
	ID          ids.ID     `json:"id"`
	WorkspaceID ids.ID     `json:"workspace_id"`
	RequestID   ids.ID     `json:"request_id"`
	AccountID   ids.ID     `json:"account_id"`
	Parties     []Relation `json:"parties"`
	Interests   []Interest `json:"interests"`
	Findings    []Finding  `json:"findings"`
	Statement   string     `json:"statement"`
	Outcome     string     `json:"outcome"`
	Digest      string     `json:"digest"`
	WaivedBy    string     `json:"waived_by"`
	WaivedAt    *time.Time `json:"waived_at"`
	CreatedAt   time.Time  `json:"created_at"`
}

// waivable is the policy for each kind of conflict. Independent work never
// admits an interest in the result; no client can waive that, because others
// rely on the independence too.
func waivable(code string, independent bool) bool {
	switch code {
	case "OPPOSING_PARTY", "OWNS_PROPERTY":
		return false
	case "FINANCIAL_INTEREST", "CONTRACTOR_ON_PROJECT", "DESIGNER_ON_PROJECT", "EMPLOYMENT", "RELATED_PARTY":
		return !independent
	}
	return true
}

var opposite = map[string]string{"BUYER": "SELLER", "SELLER": "BUYER", "LANDLORD": "TENANT", "TENANT": "LANDLORD"}

// search finds conflicts in records of the person and of the workspace. Work
// in another workspace is named only by its kind.
func search(c *core.C, r Request, account ids.ID, parties []Relation) ([]Finding, error) {
	var out []Finding
	add := func(code, detail, q string, args ...any) error {
		hit, err := c.Exists(q, args...)
		if err == nil && hit {
			out = append(out, Finding{Code: code, Detail: detail})
		}
		return err
	}
	if o := opposite[r.PartyRole]; o != "" && (r.PropertyRef != nil || r.SaleRef != nil) {
		if err := add("OPPOSING_PARTY", "The other side of this transaction is already represented.", `mandates m JOIN service_requests x ON x.id=m.request_id WHERE m.state IN ('PENDING','ACTIVE','PAUSED') AND x.party_role=$1 AND (x.property_ref=$2 OR x.sale_ref=$3) AND x.client_id<>$4 AND (m.workspace_id=$5 OR EXISTS(SELECT 1 FROM mandate_members k WHERE k.mandate_id=m.id AND k.account_id=$6 AND k.active))`,
			o, r.PropertyRef, r.SaleRef, r.ClientID, r.WorkspaceID, account); err != nil {
			return nil, err
		}
	}
	if r.PropertyRef != nil || r.ProjectRef != nil {
		mine := ` AND m.id IS DISTINCT FROM (SELECT id FROM mandates WHERE request_id=$5) AND (m.workspace_id=$3 OR EXISTS(SELECT 1 FROM mandate_members k WHERE k.mandate_id=m.id AND k.account_id=$4))`
		for _, x := range [][3]string{{"DESIGNER_ON_PROJECT", "You or your firm designed this property or project.", `('DESIGN','PLANNING','COST')`}, {"CONTRACTOR_ON_PROJECT", "You or your firm are contracted to build on this property or project.", ``}} {
			cond := `s.case_kind IN ` + x[2]
			if x[2] == "" {
				cond = `s.code='CONSTRUCTION_MANAGEMENT'`
			}
			if err := add(x[0], x[1], `mandates m JOIN current_services s ON s.code=m.service WHERE m.state<>'PENDING' AND m.provider_accepted_at IS NOT NULL AND `+cond+` AND (m.property_ref=$1 OR m.project_ref=$2)`+mine, r.PropertyRef, r.ProjectRef, r.WorkspaceID, account, r.ID); err != nil {
				return nil, err
			}
		}
		if err := add("CONTRACTOR_ON_PROJECT", "You are the contractor on this property.", `professional_supply_contracts WHERE contractor IN (SELECT account_id FROM workspace_memberships WHERE workspace_id=$3 AND state='ACTIVE' UNION SELECT $4::uuid) AND (property_id=$1 OR project_id=$2)`, r.PropertyRef, r.ProjectRef, r.WorkspaceID, account); err != nil {
			return nil, err
		}
	}
	names := []string{}
	for _, p := range parties {
		names = append(names, strings.ToLower(strings.TrimSpace(p.Name)))
	}
	if len(names) > 0 {
		if err := add("RELATED_PARTY", "A named party is a client of this workspace or related to one.", `clients k WHERE k.workspace_id=$1 AND k.id<>$2 AND k.state<>'ARCHIVED' AND (lower(k.name)=ANY($3) OR EXISTS(SELECT 1 FROM jsonb_array_elements(k.relationships) x WHERE lower(x->>'name')=ANY($3)))`, r.WorkspaceID, r.ClientID, names); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func digest(v any) string {
	b, _ := json.Marshal(v)
	return security.SHA256Hex(b)
}

func judge(findings []Finding, interests []Interest, independent bool) ([]Finding, string) {
	outcome := "CLEAR"
	block := func(code string) bool {
		if !waivable(code, independent) {
			outcome = "BLOCKED"
			return false
		}
		if outcome == "CLEAR" {
			outcome = "WAIVER_REQUIRED"
		}
		return true
	}
	for i := range findings {
		f := &findings[i]
		f.Declared = slices.ContainsFunc(interests, func(x Interest) bool { return x.Code == f.Code })
		f.Waivable = block(f.Code)
		if !f.Declared { // a conflict the professional did not disclose
			f.Waivable, outcome = false, "BLOCKED"
		}
	}
	for _, x := range interests {
		block(x.Code)
	}
	return findings, outcome
}

func independent(c *core.C, service string) (bool, error) {
	s, err := core.One[credentials.ServiceType](c, "service", `current_services WHERE code=$1`, service)
	return s.Independent, err
}

func (m *Module) declare(c *core.C, in Declaration) (Conflict, error) {
	r, err := core.Lock[Request](c, "service_requests", "request", c.ID("id"))
	if err != nil {
		return Conflict{}, err
	}
	strict, err := independent(c, r.Service)
	if err != nil {
		return Conflict{}, err
	}
	found, err := search(c, r, c.P.Account, in.Parties)
	if err != nil {
		return Conflict{}, err
	}
	v := Conflict{ID: ids.New(), WorkspaceID: r.WorkspaceID, RequestID: r.ID, AccountID: c.P.Account, Parties: in.Parties, Interests: in.Interests, Statement: in.Statement}
	v.Findings, v.Outcome = judge(found, in.Interests, strict)
	v.Digest = digest(map[string]any{"request": r.ID, "account": v.AccountID, "parties": v.Parties, "interests": v.Interests, "findings": v.Findings, "statement": v.Statement})
	v, err = core.Insert(c, "conflict_checks", v)
	c.Audit("conflict.declared", "request", r.ID, map[string]any{"outcome": v.Outcome, "digest": v.Digest})
	return v, err
}

// Waiver is a client's informed consent to one exact disclosure.
type Waiver struct {
	Digest string `json:"digest" schema:"required,min=64,max=64"`
	Name   string `json:"name" schema:"required,min=2,max=150"`
}

func (m *Module) waive(c *core.C, r Request, in Waiver, by string) (Conflict, error) {
	v, err := core.One[Conflict](c, "conflict disclosure", `conflict_checks WHERE request_id=$1 AND digest=$2 ORDER BY id DESC LIMIT 1 FOR UPDATE`, r.ID, in.Digest)
	if err != nil {
		return v, err
	}
	if v.Outcome != "WAIVER_REQUIRED" {
		return v, core.Refuse("NOT_WAIVABLE", "This disclosure cannot be waived ("+v.Outcome+").")
	}
	if _, err = c.Exec(`UPDATE conflict_checks SET outcome='WAIVED',waived_by=$2,waived_at=$3 WHERE id=$1`, v.ID, by+" ("+in.Name+")", c.Now()); err != nil {
		return v, err
	}
	c.Audit("conflict.waived", "request", r.ID, map[string]any{"digest": v.Digest, "by": by})
	return core.One[Conflict](c, "conflict disclosure", `conflict_checks WHERE id=$1`, v.ID)
}

// Clear requires a current check without open conflict for account, and
// searches again: work accepted since the declaration counts too.
func (m *Module) clear(c *core.C, r Request, account ids.ID) error {
	v, err := core.All[Conflict](c, `conflict_checks WHERE request_id=$1 AND account_id=$2 ORDER BY id DESC LIMIT 1`, r.ID, account)
	if err != nil {
		return err
	}
	if len(v) == 0 {
		return core.Denied("CONFLICT_CHECK_REQUIRED", "Declare conflicts of interest first.")
	}
	if v[0].Outcome == "BLOCKED" || v[0].Outcome == "WAIVER_REQUIRED" {
		return core.Denied("CONFLICT_"+v[0].Outcome, "A conflict of interest prevents this engagement ("+v[0].Outcome+").")
	}
	found, err := search(c, r, account, v[0].Parties)
	if err != nil {
		return err
	}
	for _, f := range found {
		if !slices.ContainsFunc(v[0].Findings, func(x Finding) bool { return x.Code == f.Code }) {
			return core.Denied("CONFLICT_CHECK_REQUIRED", "Circumstances changed since the conflict check. "+f.Detail)
		}
	}
	return nil
}

// Independence refuses a signature by someone with a known conflict on this
// mandate. A conflict that was disclosed and validly waived does not block.
func Independence(c *core.C, v Mandate, account ids.ID) error {
	if v.RequestID != nil {
		r, err := core.One[Request](c, "request", `service_requests WHERE id=$1`, v.RequestID)
		if err != nil {
			return err
		}
		return (&Module{}).clear(c, r, account)
	}
	found, err := search(c, Request{Base: core.Base{WorkspaceID: v.WorkspaceID}, ClientID: v.ClientID, PropertyRef: v.PropertyRef, ProjectRef: v.ProjectRef, SaleRef: v.SaleRef}, account, nil)
	if err != nil {
		return err
	}
	for _, f := range found {
		if !waivable(f.Code, v.Independent) {
			return core.Denied("CONFLICT_BLOCKED", "A conflict of interest prevents this signature. "+f.Detail)
		}
	}
	return nil
}

// Quote is an exact offer. After issue its terms never change.
type Quote struct {
	core.Base
	RequestID         ids.ID     `json:"request_id"`
	Revision          int        `json:"revision"`
	Basis             string     `json:"basis"`
	Currency          string     `json:"currency"`
	AmountMinor       int64      `json:"amount_minor"`
	Lines             []Line     `json:"lines"`
	Deliverables      []string   `json:"deliverables"`
	Assumptions       string     `json:"assumptions"`
	Reliance          string     `json:"reliance"`
	Exclusions        string     `json:"exclusions"`
	ExpensePolicy     string     `json:"expense_policy"`
	ExpenseCapMinor   int64      `json:"expense_cap_minor"`
	CancellationTerms string     `json:"cancellation_terms"`
	NoShowFeeMinor    int64      `json:"no_show_fee_minor"`
	StartsOn          *time.Time `json:"starts_on"`
	EndsOn            time.Time  `json:"ends_on"`
	ValidUntil        time.Time  `json:"valid_until"`
	Digest            string     `json:"digest"`
	IssuedBy          *ids.ID    `json:"issued_by"`
	IssuedAt          *time.Time `json:"issued_at"`
}

// Line is one priced part of a quote.
type Line struct {
	Code        string    `json:"code" schema:"required,format=code"`
	Description string    `json:"description" schema:"required,min=3,max=300"`
	Component   string    `json:"component" schema:"required,enum=RETAINER|APPOINTMENT|MILESTONE|REPORT|VISIT"`
	AmountMinor int64     `json:"amount_minor" schema:"required,min=1"`
	Hours       string    `json:"hours" schema:"format=decimal"`
	RateMinor   int64     `json:"rate_minor" schema:"min=0"`
	DueOn       core.Date `json:"due_on" schema:"format=date"`
}

// QuoteInput drafts a quote.
type QuoteInput struct {
	Basis             string    `json:"basis" schema:"required,enum=FIXED|HOURLY|MILESTONE"`
	Lines             []Line    `json:"lines" schema:"required,items=60"`
	Deliverables      []string  `json:"deliverables" schema:"required,max=200,items=30"`
	Assumptions       string    `json:"assumptions" schema:"max=3000"`
	Reliance          string    `json:"reliance" schema:"required,min=10,max=2000"`
	Exclusions        string    `json:"exclusions" schema:"max=3000"`
	ExpensePolicy     string    `json:"expense_policy" schema:"max=1000"`
	ExpenseCapMinor   int64     `json:"expense_cap_minor" schema:"min=0"`
	CancellationTerms string    `json:"cancellation_terms" schema:"max=2000"`
	NoShowFeeMinor    int64     `json:"no_show_fee_minor" schema:"min=0"`
	StartsOn          core.Date `json:"starts_on" schema:"format=date"`
	EndsOn            core.Date `json:"ends_on" schema:"required,format=date"`
	ValidDays         int       `json:"valid_days" schema:"required,min=1,max=90"`
}

func (q Quote) terms(r Request) map[string]any {
	return map[string]any{"request_id": r.ID, "client_id": r.ClientID, "service": r.Service, "jurisdiction": r.Jurisdiction, "purpose": r.Purpose, "scope": r.Scope, "property_ref": r.PropertyRef, "property_label": r.PropertyLabel, "revision": q.Revision, "basis": q.Basis, "currency": q.Currency, "amount_minor": q.AmountMinor, "lines": q.Lines,
		"deliverables": q.Deliverables, "assumptions": q.Assumptions, "reliance": q.Reliance, "exclusions": q.Exclusions, "expense_policy": q.ExpensePolicy, "expense_cap_minor": q.ExpenseCapMinor, "cancellation_terms": q.CancellationTerms, "no_show_fee_minor": q.NoShowFeeMinor, "starts_on": q.StartsOn, "ends_on": q.EndsOn.Format(time.DateOnly), "valid_until": q.ValidUntil.UTC().Format(time.RFC3339)}
}

func (m *Module) draftQuote(c *core.C, in QuoteInput) (Quote, error) {
	r, err := core.Lock[Request](c, "service_requests", "request", c.ID("id"))
	if err != nil {
		return Quote{}, err
	}
	if r.State != "OPEN" && r.State != "QUOTED" {
		return Quote{}, core.Refuse("REQUEST_CLOSED", "This request is closed.")
	}
	q := Quote{Base: c.New("DRAFT"), RequestID: r.ID, Basis: in.Basis, Currency: r.Currency, Lines: in.Lines, Deliverables: in.Deliverables, Assumptions: in.Assumptions, Reliance: in.Reliance, Exclusions: in.Exclusions, ExpensePolicy: in.ExpensePolicy, ExpenseCapMinor: in.ExpenseCapMinor,
		CancellationTerms: in.CancellationTerms, NoShowFeeMinor: in.NoShowFeeMinor, ValidUntil: c.Now().AddDate(0, 0, in.ValidDays).Truncate(time.Second)}
	seen := map[string]bool{}
	for _, l := range in.Lines {
		if seen[l.Code] {
			return q, core.Bad("DUPLICATE_LINE", "Line code %s appears twice.", l.Code)
		}
		seen[l.Code] = true
		if in.Basis == "HOURLY" {
			h, err := core.Rat(l.Hours)
			if err != nil || h.Sign() <= 0 || l.RateMinor < 1 {
				return q, core.Bad("HOURS_REQUIRED", "Hourly lines need estimated hours and a rate.")
			}
			want, err := core.Round(h.Mul(h, core.Whole(l.RateMinor)))
			if err != nil || want != l.AmountMinor {
				return q, core.Bad("AMOUNT_MISMATCH", "Line %s is not hours times rate.", l.Code)
			}
		}
		if q.AmountMinor += l.AmountMinor; q.AmountMinor > 1<<52 {
			return q, core.Bad("AMOUNT_TOO_LARGE", "The quote is too large.")
		}
	}
	if r.AgreedMinor != nil && (q.AmountMinor != *r.AgreedMinor || q.ExpenseCapMinor > *r.AgreedExpenseMinor) {
		return q, core.Refuse("AWARD_TERMS", "The quote must repeat the awarded price and expenses. Change them later with the client's agreement.")
	}
	if q.EndsOn, err = time.Parse(time.DateOnly, in.EndsOn); err != nil || q.EndsOn.Before(c.Now().Truncate(24*time.Hour)) {
		return q, core.Bad("INVALID_DATES", "The end date must be today or later.")
	}
	if in.StartsOn != "" {
		t, _ := time.Parse(time.DateOnly, in.StartsOn)
		if t.After(q.EndsOn) {
			return q, core.Bad("INVALID_DATES", "The start is after the end.")
		}
		q.StartsOn = &t
	}
	if _, err = c.Scan([]any{&q.Revision}, `SELECT coalesce(max(revision),0)+1 FROM quotes WHERE request_id=$1`, r.ID); err != nil {
		return q, err
	}
	q.Digest = digest(q.terms(r))
	return core.Insert(c, "quotes", q)
}

func (m *Module) issueQuote(c *core.C, _ core.None) (Quote, error) {
	q, err := core.Lock[Quote](c, "quotes", "quote", c.ID("id"))
	if err != nil {
		return q, err
	}
	r, err := core.Lock[Request](c, "service_requests", "request", q.RequestID)
	if err != nil {
		return q, err
	}
	if err = workspaces.Verified(c); err != nil {
		return q, err
	}
	if r.AssigneeID == nil {
		r.AssigneeID = &c.P.Account
	}
	e, err := credentials.Eligible(c, *r.AssigneeID, r.Service, r.Jurisdiction, false)
	if err = errors.Join(err, e.Err()); err != nil {
		return q, err
	}
	if !q.ValidUntil.After(c.Now()) {
		return q, core.Refuse("QUOTE_EXPIRED", "Draft a new revision; this one has run out.")
	}
	if _, err = c.Exec(`UPDATE quotes SET state='SUPERSEDED',version=version+1,updated_at=now() WHERE request_id=$1 AND state='ISSUED'`, r.ID); err != nil {
		return q, err
	}
	if q, err = core.Transition[Quote](c, "quotes", q.Base, "ISSUED", core.Set{"issued_by": c.P.Account, "issued_at": c.Now()}); err != nil {
		return q, err
	}
	set := core.Set{"assignee_id": *r.AssigneeID, "expires_at": q.ValidUntil}
	if r.State == "OPEN" {
		r, err = core.Transition[Request](c, "service_requests", r.Base, "QUOTED", set)
	} else {
		r, err = core.Update[Request](c, "service_requests", r.ID, r.Version, set)
	}
	if err != nil {
		return q, err
	}
	c.Audit("quote.issued", "quote", q.ID, map[string]any{"revision": q.Revision, "digest": q.Digest})
	if err = m.tellClient(c, r.ClientID, "A quote is ready for you", "request", r.ID, "quote:"+q.ID.String()); err != nil {
		return q, err
	}
	return q, m.requestChanged(c, r)
}

func (m *Module) withdrawQuote(c *core.C, _ core.None) (Quote, error) {
	q, err := core.Lock[Quote](c, "quotes", "quote", c.ID("id"))
	if err != nil {
		return q, err
	}
	was := q.State
	if q, err = core.Transition[Quote](c, "quotes", q.Base, "WITHDRAWN", nil); err != nil || was != "ISSUED" {
		return q, err
	}
	r, err := core.Lock[Request](c, "service_requests", "request", q.RequestID)
	if err != nil {
		return q, err
	}
	r, err = core.Transition[Request](c, "service_requests", r.Base, "OPEN", nil)
	return q, errors.Join(err, m.requestChanged(c, r))
}

// tellProvider notifies the assignee, or everyone who manages engagements.
func (m *Module) tellProvider(c *core.C, workspace ids.ID, assignee *ids.ID, title, linkType string, link ids.ID, dedupe string) error {
	var to []ids.ID
	if assignee != nil {
		to = []ids.ID{*assignee}
	} else if _, err := c.Scan([]any{&to}, `SELECT coalesce(array_agg(account_id),'{}') FROM (SELECT account_id FROM workspace_memberships WHERE workspace_id=$1 AND state='ACTIVE' AND roles && $2 ORDER BY created_at LIMIT 10) x`, workspace, []string{core.RoleProprietor, core.RoleLead}); err != nil {
		return err
	}
	for _, id := range to {
		if err := c.Notify(core.Notice{Kind: "ENGAGEMENT", Account: id, Workspace: workspace, Title: title, Message: "Open the app to see it.", LinkType: linkType, Link: link, Dedupe: dedupe + ":" + id.String()}); err != nil {
			return err
		}
	}
	return nil
}

// tellClient notifies the client in the domain where they have an account,
// or by email when they are off the platform.
func (m *Module) tellClient(c *core.C, client ids.ID, title, linkType string, link ids.ID, dedupe string) error {
	return TellClient(c, client, title, linkType, link, dedupe)
}

// TellClient is used by every module that has news for a client.
func TellClient(c *core.C, client ids.ID, title, linkType string, link ids.ID, dedupe string) error {
	k, err := core.One[Client](c, "client", `clients WHERE id=$1`, client)
	if err != nil {
		return err
	}
	n := core.Notice{Kind: "CLIENT", Title: title, Message: "Open the app or your private link to see it.", LinkType: linkType, Link: link, Dedupe: dedupe + ":client", Email: k.Email}
	if k.PartyID != nil {
		n.Domain, n.Recipient, n.Email = platform.Domain(k.PartyDomain), *k.PartyID, ""
	} else if k.Email == "" {
		return nil
	}
	return c.Notify(n)
}
