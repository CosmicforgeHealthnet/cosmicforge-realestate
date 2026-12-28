// Package engagements takes work from first contact to an agreed mandate:
// clients, leads, requests, quotes, conflict checks, mandates and changes.
//
// Two sides act here. The provider acts in a workspace. The client is either
// a user of another service, proven by that service's signed delegation, or
// an off-platform client holding a private access link.
package engagements

import (
	"errors"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/workspaces"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

// Party is the client side of an engagement.
type Party struct {
	Domain    platform.Domain
	ID, Org   ids.ID
	Client    ids.ID // set for a private access link
	Workspace ids.ID // the only workspace a private access link reaches
}

// Name identifies the party in histories without personal data.
func (p Party) Name() string {
	if p.Domain == "" {
		return "client:" + p.Client.String()
	}
	if !p.Org.IsZero() {
		return string(p.Domain) + ":" + p.Org.String() + ":" + p.ID.String()
	}
	return string(p.Domain) + ":" + p.ID.String()
}

// Match is the SQL condition and arguments that limit t to the party's rows,
// starting at argument n. An organisation's records belong to it, not to the
// employee who acted.
func (p Party) Match(n int) (string, []any) {
	a := func(i int) string { return "$" + string(rune('0'+n+i)) }
	if p.Domain == "" {
		return "client_id=" + a(0) + " AND workspace_id=" + a(1), []any{p.Client, p.Workspace}
	}
	if !p.Org.IsZero() {
		return "party_domain=" + a(0) + " AND party_org=" + a(1), []any{p.Domain, p.Org}
	}
	return "party_domain=" + a(0) + " AND party_id=" + a(1) + " AND party_org IS NULL", []any{p.Domain, p.ID}
}

var callerDomains = map[platform.Service][]platform.Domain{
	platform.MarketplaceService:        {platform.DomainMarketplace},
	platform.IndividualOwnerService:    {platform.DomainIndividualOwner},
	platform.BusinessOperationsService: {platform.DomainBusinessOperations},
	platform.PropertyOperationsService: {platform.DomainIndividualOwner, platform.DomainBusinessOperations},
	platform.PropertyManagerService:    {platform.DomainPropertyManager},
}

// Domains are the user domains a service speaks for.
func Domains(s platform.Service) []string {
	out := []string{}
	for _, d := range callerDomains[s] {
		out = append(out, string(d))
	}
	return out
}

// Sources are the services whose users can be clients.
var Sources = core.From(platform.MarketplaceService, platform.IndividualOwnerService, platform.BusinessOperationsService, platform.PropertyOperationsService, platform.PropertyManagerService)

// FromService derives the party from the signed delegation only.
func FromService(c *core.C) (Party, error) {
	d := c.P.Delegated
	for _, ok := range callerDomains[c.P.Service] {
		if d.ActorDomain == ok && !d.ActorID.IsZero() {
			// A manager has no authority of their own. The signed organisation is
			// the live management mandate, which also owns the records.
			if ok == platform.DomainPropertyManager && d.OrganizationID.IsZero() {
				return Party{}, core.Denied("MANAGEMENT_MANDATE_REQUIRED", "A manager acts under a current management mandate.")
			}
			return Party{Domain: d.ActorDomain, ID: d.ActorID, Org: d.OrganizationID}, nil
		}
	}
	return Party{}, apperrors.PermissionDenied("The calling service must delegate its own user.")
}

// CommissionPermission lets a firm act as the client of another practice.
const CommissionPermission = "institution.manage"

// FromFirm is a verified firm that commissions work from other practices.
// Its records belong to the firm, like those of any other organisation.
func FromFirm(c *core.C) (Party, error) {
	if c.P.Kind != "FIRM" {
		return Party{}, core.Denied("FIRM_REQUIRED", "Switch to the firm that commissions the work.")
	}
	return Party{Domain: platform.DomainProfessionalServices, ID: c.P.Account, Org: c.P.Workspace}, workspaces.Verified(c)
}

// Token is the private access link of an off-platform client. It travels in
// the body so that it never reaches a URL log.
type Token struct {
	AccessToken string `json:"access_token" schema:"required,min=40,max=80"`
}

// FromToken resolves a private access link.
func FromToken(c *core.C, t Token) (Party, error) {
	var p Party
	found, err := c.Scan([]any{&p.Client, &p.Workspace}, `UPDATE client_access a SET last_used_at=now() FROM clients k WHERE k.id=a.client_id AND a.token_hash=$1 AND a.revoked_at IS NULL AND a.expires_at>now() AND k.state='ACTIVE' RETURNING a.client_id,a.workspace_id`, security.SHA256Hex([]byte(t.AccessToken)))
	if err == nil && !found {
		err = apperrors.New(401, "ACCESS_LINK_INVALID", "This link has expired or was withdrawn. Ask the professional for a new one.")
	}
	return p, err
}

// Client is a person or company a workspace works for. The same person in
// two workspaces is two records that never learn about each other.
type Client struct {
	core.Base
	Kind          string     `json:"kind"`
	Name          string     `json:"name"`
	Email         string     `json:"email"`
	Phone         string     `json:"phone"`
	Country       string     `json:"country"`
	PartyDomain   string     `json:"party_domain"`
	PartyID       *ids.ID    `json:"party_id"`
	PartyOrg      *ids.ID    `json:"party_org"`
	ConsentBasis  string     `json:"consent_basis"`
	ConsentAt     time.Time  `json:"consent_at"`
	Relationships []Relation `json:"relationships"`
	Tags          []string   `json:"tags"`
	CreatedBy     *ids.ID    `json:"created_by"`
}

// Relation links a client to another party for conflict checks.
type Relation struct {
	Name         string `json:"name" schema:"required,min=2,max=150"`
	Relationship string `json:"relationship" schema:"required,format=code"`
}

// ClientInput records an off-platform client.
type ClientInput struct {
	Version       int64      `json:"version" schema:"min=0"`
	Kind          string     `json:"kind" schema:"required,enum=INDIVIDUAL|COMPANY"`
	Name          string     `json:"name" schema:"required,min=2,max=150"`
	Email         string     `json:"email" schema:"format=email"`
	Phone         string     `json:"phone" schema:"max=30"`
	Country       string     `json:"country" schema:"format=country"`
	ConsentBasis  string     `json:"consent_basis" schema:"required,enum=CLIENT_REQUEST|WRITTEN_CONSENT|CONTRACT|LEGAL_OBLIGATION"`
	ConsentAt     time.Time  `json:"consent_at" schema:"required"`
	Relationships []Relation `json:"relationships" schema:"items=50"`
	Tags          []string   `json:"tags" schema:"max=40,items=20"`
}

func (m *Module) createClient(c *core.C, in ClientInput) (Client, error) {
	if in.ConsentAt.After(c.Now().Add(time.Minute)) {
		return Client{}, core.Bad("INVALID_CONSENT", "Consent cannot be dated in the future.")
	}
	v, err := core.Insert(c, "clients", Client{Base: c.New("ACTIVE"), Kind: in.Kind, Name: in.Name, Email: strings.ToLower(in.Email), Phone: in.Phone, Country: in.Country, ConsentBasis: in.ConsentBasis, ConsentAt: in.ConsentAt, Relationships: in.Relationships, Tags: in.Tags, CreatedBy: &c.P.Account})
	c.Audit("client.created", "client", v.ID, map[string]any{"kind": v.Kind, "consent_basis": v.ConsentBasis})
	return v, err
}

func (m *Module) updateClient(c *core.C, in ClientInput) (Client, error) {
	v, err := core.Lock[Client](c, "clients", "client", c.ID("id"))
	if err != nil {
		return v, err
	}
	if v.Kind == "PLATFORM" {
		return v, core.Refuse("SOURCE_OWNED", "This client manages their details in their own account.")
	}
	return core.Update[Client](c, "clients", v.ID, in.Version, core.Set{"kind": in.Kind, "name": in.Name, "email": strings.ToLower(in.Email), "phone": in.Phone, "country": in.Country, "consent_basis": in.ConsentBasis, "consent_at": in.ConsentAt, "relationships": append([]Relation{}, in.Relationships...), "tags": append([]string{}, in.Tags...)})
}

// StateInput names the wanted state.
type StateInput struct {
	State  string `json:"state" schema:"required,format=code"`
	Reason string `json:"reason" schema:"max=500"`
}

func (m *Module) moveClient(c *core.C, in StateInput) (Client, error) {
	v, err := core.Lock[Client](c, "clients", "client", c.ID("id"))
	if err != nil {
		return v, err
	}
	if in.State == "ARCHIVED" {
		open, err := c.Exists(`mandates WHERE client_id=$1 AND state IN ('PENDING','ACTIVE','PAUSED')`, v.ID)
		if err != nil || open {
			return v, errors.Join(err, core.Refuse("OPEN_MANDATES", "This client still has open work."))
		}
	}
	if in.State != "ACTIVE" {
		if _, err = c.Exec(`UPDATE client_access SET revoked_at=now() WHERE client_id=$1 AND revoked_at IS NULL`, v.ID); err != nil {
			return v, err
		}
	}
	c.Audit("client.state_changed", "client", v.ID, map[string]any{"to": in.State})
	return core.Transition[Client](c, "clients", v.Base, in.State, nil)
}

// AccessLink is shown once.
type AccessLink struct {
	ID          ids.ID    `json:"id"`
	AccessToken string    `json:"access_token"`
	ExpiresAt   time.Time `json:"expires_at"`
}

// AccessInput sets how long a link lives.
type AccessInput struct {
	Days int `json:"days" schema:"required,min=1,max=90"`
}

// grantAccess stores only the hash; the answer is not kept for replays.
func (m *Module) grantAccess(c *core.C, in AccessInput) (AccessLink, error) {
	l := AccessLink{ID: ids.New(), AccessToken: security.RandomToken(32), ExpiresAt: c.Now().AddDate(0, 0, in.Days)}
	return l, c.InTx(func() error {
		v, err := core.Lock[Client](c, "clients", "client", c.ID("id"))
		if err != nil {
			return err
		}
		if v.State != "ACTIVE" || v.Kind == "PLATFORM" {
			return core.Refuse("ACCESS_NOT_AVAILABLE", "Only an active off-platform client uses a private link.")
		}
		if _, err = c.Exec(`UPDATE client_access SET revoked_at=now() WHERE client_id=$1 AND revoked_at IS NULL`, v.ID); err != nil {
			return err
		}
		c.Audit("client.access_granted", "client", v.ID, map[string]any{"expires_at": l.ExpiresAt})
		_, err = c.Exec(`INSERT INTO client_access(id,workspace_id,client_id,token_hash,created_by,expires_at) VALUES($1,$2,$3,$4,$5,$6)`, l.ID, c.P.Workspace, v.ID, security.SHA256Hex([]byte(l.AccessToken)), c.P.Account, l.ExpiresAt)
		return err
	})
}

func (m *Module) revokeAccess(c *core.C) (core.Ref, error) {
	v, err := core.Own[Client](c, "clients", "client", c.ID("id"))
	if err == nil {
		_, err = c.Exec(`UPDATE client_access SET revoked_at=now() WHERE client_id=$1 AND revoked_at IS NULL`, v.ID)
	}
	c.Audit("client.access_revoked", "client", v.ID, nil)
	return core.Ref{ID: v.ID, State: "REVOKED"}, err
}

// Lead is a possible engagement.
type Lead struct {
	core.Base
	ClientID   *ids.ID    `json:"client_id"`
	Title      string     `json:"title"`
	Service    string     `json:"service"`
	Source     string     `json:"source"`
	ValueMinor *int64     `json:"value_minor"`
	Currency   *string    `json:"currency"`
	OwnerID    ids.ID     `json:"owner_id"`
	FollowUpAt *time.Time `json:"follow_up_at"`
	LostReason string     `json:"lost_reason"`
	RequestID  *ids.ID    `json:"request_id"`
}

// LeadInput records or changes a lead.
type LeadInput struct {
	Version    int64      `json:"version" schema:"min=0"`
	ClientID   *ids.ID    `json:"client_id"`
	Title      string     `json:"title" schema:"required,min=3,max=150"`
	Service    string     `json:"service" schema:"format=code"`
	Source     string     `json:"source" schema:"required,enum=REFERRAL|DIRECT|WEBSITE|MARKETPLACE|EVENT|REPEAT|OTHER"`
	ValueMinor *int64     `json:"value_minor" schema:"min=0"`
	Currency   *string    `json:"currency" schema:"format=currency"`
	OwnerID    *ids.ID    `json:"owner_id"`
	FollowUpAt *time.Time `json:"follow_up_at"`
}

func (m *Module) leadRefs(c *core.C, in *LeadInput) error {
	if in.OwnerID == nil {
		in.OwnerID = &c.P.Account
	}
	if ok, err := c.Exists(`workspace_memberships WHERE workspace_id=$1 AND account_id=$2 AND state='ACTIVE'`, c.P.Workspace, *in.OwnerID); err != nil || !ok {
		return errors.Join(err, core.Missing("member"))
	}
	if in.ClientID != nil {
		if _, err := core.Own[Client](c, "clients", "client", *in.ClientID); err != nil {
			return err
		}
	}
	return nil
}

func (m *Module) createLead(c *core.C, in LeadInput) (Lead, error) {
	if err := m.leadRefs(c, &in); err != nil {
		return Lead{}, err
	}
	return core.Insert(c, "leads", Lead{Base: c.New("NEW"), ClientID: in.ClientID, Title: in.Title, Service: in.Service, Source: in.Source, ValueMinor: in.ValueMinor, Currency: in.Currency, OwnerID: *in.OwnerID, FollowUpAt: in.FollowUpAt})
}

func (m *Module) updateLead(c *core.C, in LeadInput) (Lead, error) {
	v, err := core.Lock[Lead](c, "leads", "lead", c.ID("id"))
	if err != nil {
		return v, err
	}
	if err = m.leadRefs(c, &in); err != nil {
		return v, err
	}
	return core.Update[Lead](c, "leads", v.ID, in.Version, core.Set{"client_id": in.ClientID, "title": in.Title, "service": in.Service, "source": in.Source, "value_minor": in.ValueMinor, "currency": in.Currency, "owner_id": *in.OwnerID, "follow_up_at": in.FollowUpAt})
}

func (m *Module) moveLead(c *core.C, in StateInput) (Lead, error) {
	v, err := core.Lock[Lead](c, "leads", "lead", c.ID("id"))
	if err != nil {
		return v, err
	}
	if in.State == "LOST" && len(in.Reason) < 3 {
		return v, core.Bad("REASON_REQUIRED", "Say why the lead was lost.")
	}
	return core.Transition[Lead](c, "leads", v.Base, in.State, core.Set{"lost_reason": in.Reason})
}

// PlatformClient returns the workspace's record for a platform party,
// creating it from the party's own request.
func PlatformClient(c *core.C, workspace ids.ID, p Party, name string) (ids.ID, error) {
	if p.Domain == "" {
		if p.Workspace != workspace {
			return ids.Nil, core.Missing("service")
		}
		return p.Client, nil
	}
	if p.Domain == platform.DomainProfessionalServices && p.Org == workspace {
		return ids.Nil, core.Refuse("SELF_DEALING", "A practice cannot be its own client.")
	}
	var id ids.ID
	var org *ids.ID
	if !p.Org.IsZero() {
		org = &p.Org
	}
	_, err := c.Scan([]any{&id}, `INSERT INTO clients(id,workspace_id,kind,name,party_domain,party_id,party_org,consent_basis,consent_at,state) VALUES($1,$2,'PLATFORM',$3,$4,$5,$6,'CLIENT_REQUEST',$7,'ACTIVE')
		ON CONFLICT (workspace_id,party_domain,(coalesce(party_org,party_id))) WHERE party_id IS NOT NULL DO UPDATE SET version=clients.version+1,updated_at=now() RETURNING id`, ids.New(), workspace, name, p.Domain, p.ID, org, c.Now())
	return id, err
}
