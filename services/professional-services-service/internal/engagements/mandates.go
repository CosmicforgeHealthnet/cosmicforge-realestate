package engagements

import (
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/credentials"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/workspaces"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// Mandate is an agreed engagement. It authorises work and access within its
// terms; it never authorises a payment, a certificate or a transfer of title.
type Mandate struct {
	core.Base
	RequestID                 *ids.ID        `json:"request_id"`
	QuoteID                   *ids.ID        `json:"quote_id"`
	ClientID                  ids.ID         `json:"client_id"`
	Service                   string         `json:"service"`
	Jurisdiction              string         `json:"jurisdiction"`
	Independent               bool           `json:"independent"`
	LeadID                    ids.ID         `json:"lead_id"`
	PartyDomain               string         `json:"party_domain"`
	PartyID                   *ids.ID        `json:"party_id"`
	PartyOrg                  *ids.ID        `json:"party_org"`
	OriginType                string         `json:"origin_type"`
	OriginID                  ids.ID         `json:"origin_id"`
	SourceFee                 bool           `json:"source_fee"`
	PropertyRef               *ids.ID        `json:"property_ref"`
	PropertyLabel             string         `json:"property_label"`
	ProjectRef                *ids.ID        `json:"project_ref"`
	SaleRef                   *ids.ID        `json:"sale_ref"`
	Title                     string         `json:"title"`
	Terms                     map[string]any `json:"terms"`
	TermsDigest               string         `json:"terms_digest"`
	Currency                  string         `json:"currency"`
	FeeMinor                  int64          `json:"fee_minor"`
	ExpenseCapMinor           int64          `json:"expense_cap_minor"`
	ClientAcceptedBy          string         `json:"client_accepted_by"`
	ClientAcceptedAt          *time.Time     `json:"client_accepted_at"`
	ProviderAcceptedBy        *ids.ID        `json:"provider_accepted_by"`
	ProviderAcceptedAt        *time.Time     `json:"provider_accepted_at"`
	ProviderCredentialID      *ids.ID        `json:"provider_credential_id"`
	ProviderCredentialVersion *int64         `json:"provider_credential_version"`
	StartsOn                  *time.Time     `json:"starts_on"`
	EndsOn                    *time.Time     `json:"ends_on"`
	JointGroup                *ids.ID        `json:"joint_group"`
	EndReason                 string         `json:"end_reason"`
	EndedBy                   string         `json:"ended_by"`
	CompletedAt               *time.Time     `json:"completed_at"`
}

// Member is a professional on a mandate, limited to a discipline.
type Member struct {
	MandateID  ids.ID     `json:"mandate_id"`
	AccountID  ids.ID     `json:"account_id"`
	Role       string     `json:"role"`
	Discipline string     `json:"discipline"`
	Active     bool       `json:"active"`
	AddedBy    ids.ID     `json:"added_by"`
	AddedAt    time.Time  `json:"added_at"`
	EndedAt    *time.Time `json:"ended_at"`
}

// Change varies an agreed mandate; it binds only when the client accepts it.
type Change struct {
	core.Base
	MandateID   ids.ID     `json:"mandate_id"`
	Kind        string     `json:"kind"`
	Description string     `json:"description"`
	AmountMinor int64      `json:"amount_minor"`
	EndsOn      *time.Time `json:"ends_on"`
	BookingID   *ids.ID    `json:"booking_id"`
	Digest      string     `json:"digest"`
	ProposedBy  string     `json:"proposed_by"`
	AnsweredBy  string     `json:"answered_by"`
	AnsweredAt  *time.Time `json:"answered_at"`
}

// MandateDetail is a mandate with its team and changes.
type MandateDetail struct {
	Mandate
	Members []Member `json:"members"`
	Changes []Change `json:"changes"`
}

// Accept is the client's agreement to one exact quote.
type Accept struct {
	Digest             string `json:"digest" schema:"required,min=64,max=64"`
	Name               string `json:"name" schema:"required,min=2,max=150"`
	Capacity           string `json:"capacity" schema:"required,min=2,max=150"`
	AuthorityReference string `json:"authority_reference" schema:"max=200"`
}

// partyQuote locks the request and the quote of a party, in that order.
func partyQuote(c *core.C, p Party, id ids.ID) (Request, Quote, error) {
	q, err := core.One[Quote](c, "quote", `quotes WHERE id=$1 AND state<>'DRAFT'`, id)
	if err != nil {
		return Request{}, q, err
	}
	r, err := partyRequest(c, p, q.RequestID, true)
	if err != nil {
		return r, Quote{}, core.Missing("quote")
	}
	q, err = core.One[Quote](c, "quote", `quotes WHERE id=$1 FOR UPDATE`, id)
	return r, q, err
}

func (m *Module) accept(c *core.C, p Party, id ids.ID, in Accept) (Mandate, error) {
	r, q, err := partyQuote(c, p, id)
	if err != nil {
		return Mandate{}, err
	}
	return m.acceptQuote(c, p, in, r, q, false)
}

func (m *Module) acceptQuote(c *core.C, p Party, in Accept, r Request, q Quote, managed bool) (Mandate, error) {
	var err error
	if q.State != "ISSUED" || !q.ValidUntil.After(c.Now()) {
		return Mandate{}, core.Refuse("QUOTE_NOT_OPEN", "This quote can no longer be accepted.")
	}
	if q.Digest != in.Digest || digest(q.terms(r)) != q.Digest {
		return Mandate{}, core.Refuse("QUOTE_CHANGED", "The terms are not the ones you saw. Read the current quote.")
	}
	if q, err = core.Transition[Quote](c, "quotes", q.Base, "ACCEPTED", nil); err != nil {
		return Mandate{}, err
	}
	if r, err = core.Transition[Request](c, "service_requests", r.Base, "ACCEPTED", nil); err != nil {
		return Mandate{}, err
	}
	strict, err := independent(c, r.Service)
	if err != nil {
		return Mandate{}, err
	}
	now := c.Now()
	terms := q.terms(r)
	terms["client_capacity"], terms["client_authority_reference"] = in.Capacity, in.AuthorityReference
	lead := *r.AssigneeID
	v := Mandate{Base: core.Base{ID: ids.New(), WorkspaceID: r.WorkspaceID, State: "PENDING"}, RequestID: &r.ID, QuoteID: &q.ID, ClientID: r.ClientID, Service: r.Service, Jurisdiction: r.Jurisdiction, Independent: strict, LeadID: lead, PartyDomain: r.PartyDomain, PartyID: r.PartyID, PartyOrg: r.PartyOrg, OriginType: r.OriginType, OriginID: r.OriginID,
		PropertyRef: r.PropertyRef, PropertyLabel: r.PropertyLabel, ProjectRef: r.ProjectRef, SaleRef: r.SaleRef, Title: r.Purpose, Terms: terms, TermsDigest: q.Digest, Currency: q.Currency, FeeMinor: q.AmountMinor, ExpenseCapMinor: q.ExpenseCapMinor, ClientAcceptedBy: p.Name() + " (" + in.Name + ")", ClientAcceptedAt: &now, StartsOn: q.StartsOn, EndsOn: &q.EndsOn, JointGroup: r.JointGroup}
	if managed {
		// The proposal's immutable terms retain the originating agency client.
		// Only the principal can authorise charges on the new mandate.
		v.ClientID, err = PlatformClient(c, r.WorkspaceID, p, in.Name)
		if err != nil {
			return Mandate{}, err
		}
		v.PartyID, v.PartyDomain, v.PartyOrg = &p.ID, string(p.Domain), nil
		if !p.Org.IsZero() {
			v.PartyOrg = &p.Org
		}
	}
	if v, err = core.Insert(c, "mandates", v); err != nil {
		return v, err
	}
	if _, err = c.Exec(`INSERT INTO mandate_members(mandate_id,account_id,role,discipline,added_by) VALUES($1,$2,'LEAD',$3,$2)`, v.ID, lead, v.Service); err != nil {
		return v, err
	}
	c.Audit("mandate.client_accepted", "mandate", v.ID, map[string]any{"terms_digest": v.TermsDigest, "by": v.ClientAcceptedBy})
	if err = m.tellProvider(c, v.WorkspaceID, &v.LeadID, "A client accepted your quote. Accept the mandate to begin", "mandate", v.ID, "mandate:"+v.ID.String()); err != nil {
		return v, err
	}
	return v, errors.Join(m.requestChanged(c, r), changed(c, v))
}

func (m *Module) decline(c *core.C, p Party, id ids.ID, in Reason) (Request, error) {
	r, q, err := partyQuote(c, p, id)
	if err != nil {
		return r, err
	}
	if q.State != "ISSUED" {
		return r, core.Refuse("QUOTE_NOT_OPEN", "This quote can no longer be answered.")
	}
	if err = m.tellProvider(c, r.WorkspaceID, r.AssigneeID, "A client declined your quote", "request", r.ID, "declined:"+q.ID.String()); err != nil {
		return r, err
	}
	return m.closeRequest(c, r, "DECLINED", in.Reason, "DECLINED")
}

func changed(c *core.C, v Mandate) error {
	return c.Emit(MandateChanged, "mandate", v.ID, map[string]any{"mandate_id": v.ID, "workspace_id": v.WorkspaceID, "request_id": v.RequestID, "service": v.Service, "state": v.State, "party_domain": v.PartyDomain, "party_id": v.PartyID, "party_org": v.PartyOrg, "origin_type": v.OriginType, "origin_id": v.OriginID, "property_ref": v.PropertyRef, "lead_id": v.LeadID, "terms_digest": v.TermsDigest})
}

// Reason explains a refusal or an end.
type Reason struct {
	Reason string `json:"reason" schema:"max=500"`
}

// Confirm names the version that somebody acted on.
type Confirm struct {
	Version int64 `json:"version" schema:"required,min=1"`
}

// Signature is the provider's agreement to the terms the client accepted.
type Signature struct {
	TermsDigest string `json:"terms_digest" schema:"required,min=64,max=64"`
}

// sign makes the mandate active. Everything that allows the work is checked
// again here, because time has passed since the quote.
func (m *Module) sign(c *core.C, in Signature) (Mandate, error) {
	v, err := core.Lock[Mandate](c, "mandates", "mandate", c.ID("id"))
	if err != nil {
		return v, err
	}
	if v.State != "PENDING" {
		return v, apperrors.InvalidStateTransition(v.State, "ACTIVE")
	}
	if in.TermsDigest != v.TermsDigest {
		return v, core.Refuse("TERMS_CHANGED", "These are not the terms the client accepted.")
	}
	if err = workspaces.Verified(c); err != nil {
		return v, err
	}
	e, err := credentials.Eligible(c, v.LeadID, v.Service, v.Jurisdiction, false)
	if err = errors.Join(err, e.Err()); err != nil {
		return v, err
	}
	r, err := core.One[Request](c, "request", `service_requests WHERE id=$1`, v.RequestID)
	if err != nil {
		return v, err
	}
	if err = m.clear(c, r, v.LeadID); err != nil {
		return v, err
	}
	set := core.Set{"provider_accepted_by": c.P.Account, "provider_accepted_at": c.Now(), "provider_credential_id": e.CredentialID, "provider_credential_version": e.CredentialVersion}
	if v, err = core.Transition[Mandate](c, "mandates", v.Base, "ACTIVE", set); err != nil {
		return v, err
	}
	if _, err = c.Exec(`UPDATE leads SET state='WON',version=version+1,updated_at=now() WHERE request_id=$1 AND state='PROPOSED'`, r.ID); err != nil {
		return v, err
	}
	c.Audit("mandate.signed", "mandate", v.ID, map[string]any{"terms_digest": v.TermsDigest, "credential_id": e.CredentialID, "credential_version": e.CredentialVersion})
	return v, errors.Join(changed(c, v), m.tellClient(c, v.ClientID, "Your professional accepted the mandate", "mandate", v.ID, "signed:"+v.ID.String()))
}

// Source binds an appointment that Property Operations already owns.
type Source struct {
	OriginType   string `json:"origin_type" schema:"required,enum=OWNER_ENGAGEMENT|BUSINESS_APPOINTMENT"`
	OriginID     ids.ID `json:"origin_id" schema:"required"`
	Service      string `json:"service" schema:"required,format=code"`
	Jurisdiction string `json:"jurisdiction" schema:"required,format=region"`
}

// bind gives an existing source appointment the workspace tools. The source
// keeps its fee, its acceptance and its gates, so no second fee arises.
func (m *Module) bind(c *core.C, in Source) (Mandate, error) {
	var party ids.ID
	var property, sale, org *ids.ID
	var purpose, scope, state string
	domain := platform.DomainIndividualOwner
	q := `SELECT owner_appointment_id,property_id,sale_id,NULL::uuid,purpose,scope,status FROM owner_engagements WHERE id=$1 AND professional_account_id=$2`
	if in.OriginType == "BUSINESS_APPOINTMENT" {
		domain = platform.DomainBusinessOperations
		q = `SELECT business_appointment_id,property_id,NULL::uuid,organisation_id,title,purpose,state FROM appointments WHERE id=$1 AND professional_account_id=$2`
	}
	found, err := c.Scan([]any{&party, &property, &sale, &org, &purpose, &scope, &state}, q, in.OriginID, c.P.Account)
	if err != nil {
		return Mandate{}, err
	}
	if !found {
		return Mandate{}, core.Missing("appointment")
	}
	if !slices.Contains([]string{"APPOINTED", "IN_PROGRESS", "ACCEPTED"}, state) || in.OriginType == "OWNER_ENGAGEMENT" && state == "ACCEPTED" {
		return Mandate{}, core.Refuse("APPOINTMENT_NOT_ACTIVE", "The source appointment is "+state+".")
	}
	e, err := credentials.Eligible(c, c.P.Account, in.Service, in.Jurisdiction, false)
	if err = errors.Join(err, e.Err()); err != nil {
		return Mandate{}, err
	}
	if err = workspaces.Verified(c); err != nil {
		return Mandate{}, err
	}
	p := Party{Domain: domain, ID: party}
	if org != nil {
		p.Org = *org
	}
	client, err := PlatformClient(c, c.P.Workspace, p, "Property Operations client")
	if err != nil {
		return Mandate{}, err
	}
	strict, err := independent(c, in.Service)
	if err != nil {
		return Mandate{}, err
	}
	now := c.Now()
	terms := map[string]any{"source": in.OriginType, "source_id": in.OriginID, "purpose": purpose, "scope": scope}
	v, err := core.Insert(c, "mandates", Mandate{Base: c.New("ACTIVE"), ClientID: client, Service: in.Service, Jurisdiction: in.Jurisdiction, Independent: strict, LeadID: c.P.Account, PartyDomain: string(domain), PartyID: &party, PartyOrg: org, OriginType: in.OriginType, OriginID: in.OriginID, SourceFee: true, PropertyRef: property, SaleRef: sale,
		Title: purpose, Terms: terms, TermsDigest: digest(terms), Currency: "NGN", ClientAcceptedBy: "source appointment", ClientAcceptedAt: &now, ProviderAcceptedBy: &c.P.Account, ProviderAcceptedAt: &now, ProviderCredentialID: e.CredentialID, ProviderCredentialVersion: &e.CredentialVersion})
	if err != nil {
		return v, err
	}
	_, err = c.Exec(`INSERT INTO mandate_members(mandate_id,account_id,role,discipline,added_by) VALUES($1,$2,'LEAD',$3,$2)`, v.ID, c.P.Account, v.Service)
	c.Audit("mandate.source_bound", "mandate", v.ID, map[string]any{"origin_type": v.OriginType, "origin_id": v.OriginID})
	return v, errors.Join(err, changed(c, v))
}

// Working loads a mandate the principal may work on: a member of the team,
// or a role that sees all work of the workspace.
func Working(c *core.C, id ids.ID, lock bool) (Mandate, error) {
	q := `mandates WHERE id=$1 AND workspace_id=$2 AND ($3 OR EXISTS(SELECT 1 FROM mandate_members k WHERE k.mandate_id=mandates.id AND k.account_id=$4 AND k.active))`
	if lock {
		q += " FOR UPDATE"
	}
	return core.One[Mandate](c, "mandate", q, id, c.P.Workspace, c.P.Can("engagement.view_all"), c.P.Account)
}

// Active is Working for new work, which needs an active mandate.
func Active(c *core.C, id ids.ID, lock bool) (Mandate, error) {
	v, err := Working(c, id, lock)
	if err == nil && (v.State != "ACTIVE" || v.EndsOn != nil && !v.EndsOn.AddDate(0, 0, 1).After(c.Now())) {
		err = core.Refuse("MANDATE_NOT_ACTIVE", "The mandate is not active, so no new work can start under it.")
	}
	return v, err
}

// ForParty loads a mandate of the client side.
func ForParty(c *core.C, p Party, id ids.ID, lock bool) (Mandate, error) {
	cond, args := p.MatchMandates(2)
	q := `mandates WHERE id=$1 AND ` + cond
	if lock {
		q += " FOR UPDATE"
	}
	return core.One[Mandate](c, "mandate", q, append([]any{id}, args...)...)
}

// MemberOf returns the principal's active place on a mandate.
func MemberOf(c *core.C, mandate, account ids.ID) (Member, error) {
	return core.One[Member](c, "team member", `mandate_members WHERE mandate_id=$1 AND account_id=$2 AND active`, mandate, account)
}

func (m *Module) view(c *core.C, v Mandate) (MandateDetail, error) {
	d := MandateDetail{Mandate: v}
	var err error
	if d.Members, err = core.All[Member](c, `mandate_members WHERE mandate_id=$1 ORDER BY added_at LIMIT 100`, v.ID); err != nil {
		return d, err
	}
	d.Changes, err = core.All[Change](c, `mandate_changes WHERE mandate_id=$1 ORDER BY id DESC LIMIT 100`, v.ID)
	return d, err
}

// MemberInput adds a professional or changes their part.
type MemberInput struct {
	AccountID  ids.ID `json:"account_id" schema:"required"`
	Role       string `json:"role" schema:"required,enum=LEAD|MEMBER|REVIEWER|OBSERVER"`
	Discipline string `json:"discipline" schema:"format=code"`
}

func (m *Module) addMember(c *core.C, in MemberInput) (MandateDetail, error) {
	v, err := Working(c, c.ID("id"), true)
	if err != nil {
		return MandateDetail{}, err
	}
	if v.State != "PENDING" && v.State != "ACTIVE" && v.State != "PAUSED" {
		return MandateDetail{}, core.Refuse("MANDATE_NOT_ACTIVE", "The mandate has ended.")
	}
	if ok, err := c.Exists(`workspace_memberships WHERE workspace_id=$1 AND account_id=$2 AND state='ACTIVE'`, v.WorkspaceID, in.AccountID); err != nil || !ok {
		return MandateDetail{}, errors.Join(err, core.Missing("member"))
	}
	discipline := in.Discipline
	if discipline == "" {
		discipline = v.Service
	}
	if in.Role == "LEAD" || in.Role == "MEMBER" {
		if in.Role == "LEAD" {
			discipline = v.Service
		}
		e, err := credentials.Eligible(c, in.AccountID, discipline, v.Jurisdiction, false)
		if err = errors.Join(err, e.Err()); err != nil {
			return MandateDetail{}, err
		}
		if v.RequestID != nil {
			r, err := core.One[Request](c, "request", `service_requests WHERE id=$1`, v.RequestID)
			if err = errors.Join(err, m.clear(c, r, in.AccountID)); err != nil {
				return MandateDetail{}, err
			}
		}
	}
	if in.Role == "LEAD" && in.AccountID != v.LeadID {
		if _, err = c.Exec(`UPDATE mandate_members SET role='MEMBER' WHERE mandate_id=$1 AND role='LEAD'`, v.ID); err != nil {
			return MandateDetail{}, err
		}
		if v, err = core.Update[Mandate](c, "mandates", v.ID, v.Version, core.Set{"lead_id": in.AccountID}); err != nil {
			return MandateDetail{}, err
		}
		if err = errors.Join(m.tellClient(c, v.ClientID, "A new professional leads your mandate", "mandate", v.ID, "lead:"+v.ID.String()+":"+in.AccountID.String()), changed(c, v)); err != nil {
			return MandateDetail{}, err
		}
	} else if in.AccountID == v.LeadID && in.Role != "LEAD" {
		return MandateDetail{}, core.Refuse("LEAD_REQUIRED", "Name another lead first.")
	}
	if _, err = c.Exec(`INSERT INTO mandate_members(mandate_id,account_id,role,discipline,added_by) VALUES($1,$2,$3,$4,$5) ON CONFLICT (mandate_id,account_id) DO UPDATE SET role=EXCLUDED.role,discipline=EXCLUDED.discipline,active=true,ended_at=NULL`, v.ID, in.AccountID, in.Role, discipline, c.P.Account); err != nil {
		return MandateDetail{}, err
	}
	c.Audit("mandate.member_set", "mandate", v.ID, map[string]any{"account_id": in.AccountID, "role": in.Role, "discipline": discipline})
	return m.view(c, v)
}

func (m *Module) removeMember(c *core.C) (MandateDetail, error) {
	v, err := Working(c, c.ID("id"), true)
	if err != nil {
		return MandateDetail{}, err
	}
	if v.LeadID == c.ID("account_id") {
		return MandateDetail{}, core.Refuse("LEAD_REQUIRED", "Name another lead first.")
	}
	n, err := c.Exec(`UPDATE mandate_members SET active=false,ended_at=now() WHERE mandate_id=$1 AND account_id=$2 AND active`, v.ID, c.ID("account_id"))
	if err == nil && n == 0 {
		err = core.Missing("team member")
	}
	if err != nil {
		return MandateDetail{}, err
	}
	c.Audit("mandate.member_removed", "mandate", v.ID, map[string]any{"account_id": c.ID("account_id")})
	for _, f := range m.Left {
		if err = f(c, v, c.ID("account_id")); err != nil {
			return MandateDetail{}, err
		}
	}
	return m.view(c, v)
}

// MemberRemoved ends the person's part in every mandate of the workspace. A
// mandate they led is paused until someone else can lead it.
func (m *Module) MemberRemoved(c *core.C, workspace, account ids.ID) error {
	list, err := core.All[Mandate](c, `mandates WHERE workspace_id=$1 AND state IN ('PENDING','ACTIVE','PAUSED') AND EXISTS(SELECT 1 FROM mandate_members k WHERE k.mandate_id=mandates.id AND k.account_id=$2 AND k.active) ORDER BY id FOR UPDATE`, workspace, account)
	if err != nil {
		return err
	}
	for _, v := range list {
		if v.LeadID == account && v.State == "ACTIVE" {
			if err = m.pause(c, v, "The lead professional left the firm."); err != nil {
				return err
			}
		}
		for _, f := range m.Left {
			if err = f(c, v, account); err != nil {
				return err
			}
		}
	}
	_, err = c.Exec(`UPDATE mandate_members SET active=false,ended_at=now() WHERE account_id=$1 AND active AND role<>'LEAD' AND mandate_id IN (SELECT id FROM mandates WHERE workspace_id=$2)`, account, workspace)
	return err
}

func (m *Module) pause(c *core.C, v Mandate, reason string) error {
	v, err := core.Transition[Mandate](c, "mandates", v.Base, "PAUSED", core.Set{"end_reason": reason})
	if err != nil {
		return err
	}
	c.Audit("mandate.paused", "mandate", v.ID, map[string]any{"reason": reason})
	return errors.Join(changed(c, v), m.tellClient(c, v.ClientID, "Your mandate is paused", "mandate", v.ID, "paused:"+v.ID.String()+":"+v.UpdatedAt.String()), m.tellProvider(c, v.WorkspaceID, &v.LeadID, "A mandate is paused", "mandate", v.ID, "paused:"+v.ID.String()+":"+v.UpdatedAt.String()))
}

// Restricted pauses work that a lapsed credential or a decision no longer
// allows. Signed reports and history are untouched.
func (m *Module) Restricted(c *core.C, r credentials.Restriction) error {
	if r.Effect == "UNLISTED" || r.State != "ACTIVE" {
		return nil
	}
	list, err := core.All[Mandate](c, `mandates WHERE state='ACTIVE' AND (lead_id=$1 OR lead_id IN (SELECT account_id FROM credentials WHERE id=$1) OR workspace_id IN (SELECT id FROM workspaces WHERE firm_id=$1)) ORDER BY id LIMIT 1000 FOR UPDATE`, r.TargetID)
	if err != nil {
		return err
	}
	for _, v := range list {
		if r.Scope != "FIRM" {
			e, err := credentials.Eligible(c, v.LeadID, v.Service, v.Jurisdiction, true)
			if err != nil {
				return err
			}
			if e.Eligible {
				continue
			}
		}
		if err = m.pause(c, v, "The professional's authority for this work is not current."); err != nil {
			return err
		}
	}
	return nil
}

func (m *Module) resume(c *core.C, _ core.None) (Mandate, error) {
	v, err := Working(c, c.ID("id"), true)
	if err != nil {
		return v, err
	}
	if err = workspaces.Verified(c); err != nil {
		return v, err
	}
	if ok, err := c.Exists(`workspace_memberships WHERE workspace_id=$1 AND account_id=$2 AND state='ACTIVE'`, v.WorkspaceID, v.LeadID); err != nil || !ok {
		return v, errors.Join(err, core.Refuse("LEAD_REQUIRED", "Name an active member as lead first."))
	}
	e, err := credentials.Eligible(c, v.LeadID, v.Service, v.Jurisdiction, false)
	if err = errors.Join(err, e.Err()); err != nil {
		return v, err
	}
	if v.State != "PAUSED" {
		return v, apperrors.InvalidStateTransition(v.State, "ACTIVE")
	}
	if v, err = core.Transition[Mandate](c, "mandates", v.Base, "ACTIVE", core.Set{"end_reason": ""}); err != nil {
		return v, err
	}
	c.Audit("mandate.resumed", "mandate", v.ID, nil)
	return v, changed(c, v)
}

// End finishes a mandate and withdraws the access it gave.
func (m *Module) End(c *core.C, v Mandate, to, reason, by string) (Mandate, error) {
	set := core.Set{"end_reason": reason, "ended_by": by}
	if to == "COMPLETED" {
		set["completed_at"] = c.Now()
	}
	v, err := core.Transition[Mandate](c, "mandates", v.Base, to, set)
	if err != nil {
		return v, err
	}
	if to == "COMPLETED" {
		if _, err = c.Exec(`INSERT INTO reputations(workspace_id,completed) VALUES($1,1) ON CONFLICT (workspace_id) DO UPDATE SET completed=reputations.completed+1`, v.WorkspaceID); err != nil {
			return v, err
		}
	}
	for _, f := range m.Ended {
		if err = f(c, v); err != nil {
			return v, err
		}
	}
	c.Audit("mandate."+strings.ToLower(to), "mandate", v.ID, map[string]any{"reason": reason, "by": by})
	return v, changed(c, v)
}

// EndInput finishes or terminates a mandate.
type EndInput struct {
	Outcome string `json:"outcome" schema:"required,enum=COMPLETED|TERMINATED"`
	Reason  string `json:"reason" schema:"required,min=5,max=1000"`
}

func (m *Module) end(c *core.C, in EndInput) (Mandate, error) {
	v, err := Working(c, c.ID("id"), true)
	if err != nil {
		return v, err
	}
	if in.Outcome == "COMPLETED" {
		for _, f := range m.Completing {
			if err = f(c, v); err != nil {
				return v, err
			}
		}
	}
	if v, err = m.End(c, v, in.Outcome, in.Reason, "PROVIDER:"+c.P.Account.String()); err != nil {
		return v, err
	}
	return v, m.tellClient(c, v.ClientID, "Your mandate ended ("+strings.ToLower(in.Outcome)+")", "mandate", v.ID, "ended:"+v.ID.String())
}

func (m *Module) partyTerminate(c *core.C, p Party, in Reason) (Mandate, error) {
	v, err := ForParty(c, p, c.ID("id"), true)
	if err != nil {
		return v, err
	}
	if len(in.Reason) < 5 {
		return v, core.Bad("REASON_REQUIRED", "Say why you end the mandate.")
	}
	if v, err = m.End(c, v, "TERMINATED", in.Reason, p.Name()); err != nil {
		return v, err
	}
	return v, m.tellProvider(c, v.WorkspaceID, &v.LeadID, "A client ended a mandate", "mandate", v.ID, "ended:"+v.ID.String())
}

// ChangeInput proposes a variation.
type ChangeInput struct {
	Kind        string    `json:"kind" schema:"required,enum=SCOPE|FEE|EXPENSE_CAP|EXTENSION"`
	Description string    `json:"description" schema:"required,min=10,max=3000"`
	AmountMinor int64     `json:"amount_minor" schema:"min=0"`
	EndsOn      core.Date `json:"ends_on" schema:"format=date"`
}

func (m *Module) propose(c *core.C, in ChangeInput) (Change, error) {
	v, err := Working(c, c.ID("id"), true)
	if err != nil {
		return Change{}, err
	}
	x := Change{Kind: in.Kind, Description: in.Description, AmountMinor: in.AmountMinor}
	if in.EndsOn != "" {
		t, _ := time.Parse(time.DateOnly, in.EndsOn)
		x.EndsOn = &t
	}
	if (in.Kind == "FEE" || in.Kind == "EXPENSE_CAP") != (in.AmountMinor > 0) && in.Kind != "SCOPE" || (in.Kind == "EXTENSION") != (x.EndsOn != nil) || x.EndsOn != nil && !x.EndsOn.After(c.Now()) {
		return x, core.Bad("INVALID_CHANGE", "A fee or cap change needs an amount, and only an extension takes a new, future end date.")
	}
	return m.Propose(c, v, x)
}

// Propose records a change for the client to answer.
func (m *Module) Propose(c *core.C, v Mandate, x Change) (Change, error) {
	if v.State != "ACTIVE" && v.State != "PAUSED" && (v.State != "EXPIRED" || x.Kind != "EXTENSION") {
		return x, core.Refuse("MANDATE_NOT_ACTIVE", "The mandate cannot be changed while it is "+v.State+".")
	}
	if v.SourceFee && x.AmountMinor > 0 {
		return x, core.Refuse("SOURCE_OWNS_FEE", "The fee of this appointment is agreed in Property Operations.")
	}
	x.Base, x.MandateID, x.ProposedBy = core.Base{ID: ids.New(), WorkspaceID: v.WorkspaceID, State: "PROPOSED"}, v.ID, "PROVIDER:"+c.P.Account.String()
	x.Digest = digest(map[string]any{"mandate": v.ID, "id": x.ID, "kind": x.Kind, "description": x.Description, "amount_minor": x.AmountMinor, "currency": v.Currency, "ends_on": x.EndsOn, "booking_id": x.BookingID})
	x, err := core.Insert(c, "mandate_changes", x)
	if err != nil {
		return x, err
	}
	c.Audit("mandate.change_proposed", "mandate", v.ID, map[string]any{"change_id": x.ID, "kind": x.Kind, "digest": x.Digest})
	return x, m.tellClient(c, v.ClientID, "A change to your mandate needs your answer", "mandate", v.ID, "change:"+x.ID.String())
}

// ChangeAnswer answers one exact proposal.
type ChangeAnswer struct {
	Accept *bool  `json:"accept" schema:"required"`
	Digest string `json:"digest" schema:"required,min=64,max=64"`
}

func (m *Module) answerChange(c *core.C, p Party, in ChangeAnswer) (Change, error) {
	x, err := core.One[Change](c, "change", `mandate_changes WHERE id=$1`, c.ID("change_id"))
	if err != nil {
		return x, err
	}
	v, err := ForParty(c, p, x.MandateID, true)
	if err != nil {
		return Change{}, core.Missing("change")
	}
	if x, err = core.One[Change](c, "change", `mandate_changes WHERE id=$1 FOR UPDATE`, x.ID); err != nil {
		return x, err
	}
	if x.Digest != in.Digest {
		return x, core.Refuse("TERMS_CHANGED", "This is not the change you saw.")
	}
	to := "DECLINED"
	if *in.Accept {
		to = "ACCEPTED"
	}
	if x, err = core.Transition[Change](c, "mandate_changes", x.Base, to, core.Set{"answered_by": p.Name(), "answered_at": c.Now()}); err != nil {
		return x, err
	}
	if to == "ACCEPTED" {
		set := core.Set{}
		switch x.Kind {
		case "EXPENSE_CAP":
			set["expense_cap_minor"] = v.ExpenseCapMinor + x.AmountMinor
		case "EXTENSION":
			set["ends_on"] = x.EndsOn
			if v.State == "EXPIRED" {
				set["state"] = "ACTIVE"
			}
		default:
			set["fee_minor"] = v.FeeMinor + x.AmountMinor
		}
		if v, err = core.Update[Mandate](c, "mandates", v.ID, v.Version, set); err != nil {
			return x, err
		}
		if err = changed(c, v); err != nil {
			return x, err
		}
	}
	c.Audit("mandate.change_"+strings.ToLower(to), "mandate", v.ID, map[string]any{"change_id": x.ID, "by": p.Name()})
	return x, m.tellProvider(c, v.WorkspaceID, &v.LeadID, "A client answered your proposed change", "mandate", v.ID, "answered:"+x.ID.String())
}

func (m *Module) withdrawChange(c *core.C, _ core.None) (Change, error) {
	x, err := core.Lock[Change](c, "mandate_changes", "change", c.ID("change_id"))
	if err != nil {
		return x, err
	}
	return core.Transition[Change](c, "mandate_changes", x.Base, "WITHDRAWN", nil)
}

// Sweep expires requests, quotes and mandates.
func (m *Module) Sweep(c *core.C) error {
	return c.InTx(func() error {
		if _, err := c.Exec(`UPDATE quotes SET state='EXPIRED',version=version+1,updated_at=now() WHERE id IN (SELECT id FROM quotes WHERE state='ISSUED' AND valid_until<=$1 LIMIT 200 FOR UPDATE SKIP LOCKED)`, c.Now()); err != nil {
			return err
		}
		requests, err := core.All[Request](c, `service_requests WHERE state IN ('OPEN','QUOTED') AND expires_at<=$1 LIMIT 100 FOR UPDATE SKIP LOCKED`, c.Now())
		if err != nil {
			return err
		}
		for _, r := range requests {
			if _, err = m.closeRequest(c, r, "EXPIRED", "No answer in time", "EXPIRED"); err != nil {
				return err
			}
		}
		list, err := core.All[Mandate](c, `mandates WHERE state IN ('ACTIVE','PAUSED') AND ends_on<($1::timestamptz)::date OR state='PENDING' AND client_accepted_at<$1::timestamptz-interval '14 days' ORDER BY id LIMIT 100 FOR UPDATE SKIP LOCKED`, c.Now())
		if err != nil {
			return err
		}
		for _, v := range list {
			if v, err = m.End(c, v, "EXPIRED", "The agreed period ended.", "SYSTEM"); err != nil {
				return err
			}
			if err = errors.Join(m.tellClient(c, v.ClientID, "Your mandate reached its end date", "mandate", v.ID, "expired:"+v.ID.String()+":"+v.UpdatedAt.String()), m.tellProvider(c, v.WorkspaceID, &v.LeadID, "A mandate reached its end date", "mandate", v.ID, "expired:"+v.ID.String()+":"+v.UpdatedAt.String())); err != nil {
				return err
			}
		}
		return nil
	})
}

// Blockers lists what stops an account or firm from closing.
func (m *Module) Blockers(c *core.C, spaces []ids.ID) ([]string, error) {
	open, err := c.Exists(`mandates WHERE workspace_id=ANY($1) AND state IN ('PENDING','ACTIVE','PAUSED')`, spaces)
	if err != nil || !open {
		return nil, err
	}
	return []string{"Finish, transfer or terminate open mandates first."}, nil
}
