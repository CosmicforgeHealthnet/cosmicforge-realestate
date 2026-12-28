// Package enterprise serves institutions that commission qualified work for
// whole portfolios: standing agreements, batches, allocation, statements,
// exports, API credentials and signed webhooks. Every assignment is an
// ordinary mandate, with its own conflict check, signature and payment.
package enterprise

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
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

func init() {
	core.Machine("institutions", "APPLIED>APPROVED,APPLIED>REJECTED,REJECTED>APPLIED,APPROVED>SUSPENDED,SUSPENDED>APPROVED")
	core.Machine("portfolios", "ACTIVE>CLOSED")
	core.Machine("standing_agreements", "PROPOSED>ACTIVE,PROPOSED>DECLINED,ACTIVE>ENDED,PROPOSED>ENDED")
	core.Machine("institution_clients", "ACTIVE>REVOKED")
	core.Machine("batches", "DRAFT>RUNNING,DRAFT>CANCELLED,RUNNING>FINISHED,RUNNING>CANCELLED,FINISHED>RUNNING")
	core.Machine("batch_rows", "VALID>QUEUED,VALID>CANCELLED,QUEUED>ASSIGNED,QUEUED>UNALLOCATED,QUEUED>CANCELLED,UNALLOCATED>QUEUED,UNALLOCATED>ASSIGNED,UNALLOCATED>CANCELLED,ASSIGNED>ACCEPTED,ASSIGNED>QUEUED,ACCEPTED>DELIVERED,ACCEPTED>COMPLETED,ACCEPTED>ENDED,DELIVERED>COMPLETED,DELIVERED>ENDED,ENDED>QUEUED,ENDED>CANCELLED")
	core.Machine("portfolio_statements", "OPEN>APPROVED")
	core.Machine("portfolio_exports", "READY>REVOKED")
	core.Machine("webhooks", "UNVERIFIED>ACTIVE,UNVERIFIED>REVOKED,ACTIVE>REVOKED")
	core.Machine("webhook_deliveries", "PENDING>DELIVERED,PENDING>DEAD,PENDING>CANCELLED")
}

// Module runs institutional work.
type Module struct {
	Engagements *engagements.Module
	Finance     *finance.Module
	Reports     *reports.Module
	Signer      *reports.Signer
	hooks       sender
	// Meter counts a feature once for each key and refuses it at its limit.
	Meter func(c *core.C, workspace ids.ID, feature, key string, amount int) error
}

// New reads the webhook configuration. Without a key no webhook is sent.
func New(l *config.Loader) *Module { return &Module{hooks: newSender(l)} }

// Institution is a firm that an administrator admitted for portfolio work.
type Institution struct {
	core.Base
	Kind      string     `json:"kind"`
	Purpose   string     `json:"purpose"`
	AppliedBy ids.ID     `json:"applied_by"`
	MaxRows   int        `json:"max_rows"`
	MaxOpen   int        `json:"max_open"`
	DecidedBy string     `json:"decided_by"`
	DecidedAt *time.Time `json:"decided_at"`
	Reason    string     `json:"reason"`
}

// Apply asks for institutional access.
type Apply struct {
	Kind    string `json:"kind" schema:"required,enum=LENDER|INSURER|INVESTOR|PROPERTY_FIRM|DEVELOPER|GOVERNMENT|CONSTRUCTION"`
	Purpose string `json:"purpose" schema:"required,min=20,max=2000"`
}

func apply(c *core.C, in Apply) (Institution, error) {
	if c.P.Kind != "FIRM" {
		return Institution{}, core.Denied("FIRM_REQUIRED", "Switch to the organisation that commissions the work.")
	}
	if err := workspaces.Verified(c); err != nil {
		return Institution{}, err
	}
	list, err := core.All[Institution](c, `institutions WHERE workspace_id=$1 FOR UPDATE`, c.P.Workspace)
	if err != nil {
		return Institution{}, err
	}
	var x Institution
	if len(list) > 0 {
		x, err = core.Transition[Institution](c, "institutions", list[0].Base, "APPLIED", core.Set{"kind": in.Kind, "purpose": in.Purpose, "applied_by": c.P.Account})
	} else {
		x, err = core.Insert(c, "institutions", Institution{Base: c.New("APPLIED"), Kind: in.Kind, Purpose: in.Purpose, AppliedBy: c.P.Account, MaxRows: 1000, MaxOpen: 5000})
	}
	c.Audit("institution.applied", "institution", x.ID, map[string]any{"kind": in.Kind})
	return x, err
}

// Admission is an administrator's decision about an institution.
type Admission struct {
	Version           int64  `json:"version" schema:"required,min=1"`
	Outcome           string `json:"outcome" schema:"required,enum=APPROVED|REJECTED|SUSPENDED"`
	MaxRows           int    `json:"max_rows" schema:"min=0,max=1000"`
	MaxOpen           int    `json:"max_open" schema:"min=0,max=100000"`
	Reason            string `json:"reason" schema:"required,min=10,max=1000"`
	DecisionReference string `json:"decision_reference" schema:"required,min=3,max=200"`
}

func admit(c *core.C, in Admission) (Institution, error) {
	x, err := core.One[Institution](c, "institution", `institutions WHERE id=$1 FOR UPDATE`, c.ID("id"))
	if err != nil {
		return x, err
	}
	if err = core.Expect(x.Version, in.Version); err != nil {
		return x, err
	}
	if x.MaxRows, x.MaxOpen = max(in.MaxRows, 0), max(in.MaxOpen, 0); x.MaxRows == 0 {
		x.MaxRows = 1000
	}
	if x.MaxOpen == 0 {
		x.MaxOpen = 5000
	}
	if x, err = core.Transition[Institution](c, "institutions", x.Base, in.Outcome, core.Set{"max_rows": x.MaxRows, "max_open": x.MaxOpen, "decided_by": "admin:" + c.P.Delegated.ActorID.String(), "decided_at": c.Now(), "reason": in.Reason}); err != nil {
		return x, err
	}
	c.Audit("institution."+strings.ToLower(in.Outcome), "institution", x.ID, map[string]any{"reference": in.DecisionReference, "reason": in.Reason})
	return x, c.Notify(core.Notice{Kind: "INSTITUTION", Account: x.AppliedBy, Workspace: x.WorkspaceID, Title: "Your institutional access was decided", Message: "Open the app for details.", LinkType: "institution", Link: x.ID, Dedupe: "institution:" + x.ID.String() + ":" + x.UpdatedAt.String()})
}

// admitted returns the institution of the caller's workspace, live.
func admitted(c *core.C) (Institution, error) {
	x, err := core.One[Institution](c, "institution", `institutions WHERE workspace_id=$1`, c.P.Workspace)
	if core.Code(err) == "INSTITUTION_NOT_FOUND" || err == nil && x.State != "APPROVED" {
		return x, core.Denied("INSTITUTION_NOT_APPROVED", "This organisation has no current institutional access.")
	}
	if err != nil {
		return x, err
	}
	if ok, err := c.Exists(standing, x.WorkspaceID, c.Now()); err != nil || !ok {
		return x, errors.Join(err, core.Denied("FIRM_NOT_VERIFIED", "The organisation's registration is not currently verified."))
	}
	return x, nil
}

// standing is a live institution: approved, open and still verified.
const standing = `institutions i JOIN workspaces w ON w.id=i.workspace_id JOIN firms f ON f.id=w.firm_id WHERE i.workspace_id=$1 AND i.state='APPROVED' AND w.state='ACTIVE' AND f.state='VERIFIED' AND (f.expires_at IS NULL OR f.expires_at>$2)`

// Portfolio is a budgeted group of assignments.
type Portfolio struct {
	core.Base
	UnitID         *ids.ID `json:"unit_id"`
	Name           string  `json:"name"`
	Currency       string  `json:"currency"`
	BudgetMinor    int64   `json:"budget_minor"`
	CommittedMinor int64   `json:"committed_minor"`
	SLADays        int     `json:"sla_days"`
	CreatedBy      ids.ID  `json:"created_by"`
}

// Access is one person's place on a portfolio.
type Access struct {
	PortfolioID ids.ID    `json:"portfolio_id"`
	AccountID   ids.ID    `json:"account_id"`
	Role        string    `json:"role"`
	GrantedBy   ids.ID    `json:"granted_by"`
	CreatedAt   time.Time `json:"created_at"`
}

// PortfolioInput opens a portfolio or changes its limits.
type PortfolioInput struct {
	Name        string  `json:"name" schema:"required,min=2,max=150"`
	UnitID      *ids.ID `json:"unit_id"`
	Currency    string  `json:"currency" schema:"required,format=currency"`
	BudgetMinor int64   `json:"budget_minor" schema:"required,min=1"`
	SLADays     int     `json:"sla_days" schema:"required,min=1,max=365"`
	Version     int64   `json:"version" schema:"min=0"`
}

func unit(c *core.C, id *ids.ID) error {
	if id == nil {
		return nil
	}
	ok, err := c.Exists(`firm_units WHERE id=$1 AND firm_id=$2 AND active`, *id, c.P.Firm)
	if err == nil && !ok {
		err = core.Missing("branch")
	}
	return err
}

// chief is a person who sees every portfolio of the institution.
func chief(c *core.C) bool { return slices.Contains(c.P.Roles, core.RoleProprietor) }

func openPortfolio(c *core.C, in PortfolioInput) (Portfolio, error) {
	if _, err := admitted(c); err != nil {
		return Portfolio{}, err
	}
	if !chief(c) {
		return Portfolio{}, core.Denied("PROPRIETOR_ONLY", "The organisation's representative opens portfolios and sets budgets.")
	}
	if err := unit(c, in.UnitID); err != nil {
		return Portfolio{}, err
	}
	x, err := core.Insert(c, "portfolios", Portfolio{Base: c.New("ACTIVE"), UnitID: in.UnitID, Name: in.Name, Currency: in.Currency, BudgetMinor: in.BudgetMinor, SLADays: in.SLADays, CreatedBy: c.P.Account})
	if err == nil {
		c.Audit("portfolio.opened", "portfolio", x.ID, map[string]any{"budget_minor": x.BudgetMinor, "currency": x.Currency})
	}
	return x, err
}

func changePortfolio(c *core.C, in PortfolioInput) (Portfolio, error) {
	x, err := core.Lock[Portfolio](c, "portfolios", "portfolio", c.ID("id"))
	if err != nil {
		return x, err
	}
	if !chief(c) {
		return x, core.Denied("PROPRIETOR_ONLY", "The organisation's representative opens portfolios and sets budgets.")
	}
	if in.Currency != x.Currency || in.BudgetMinor < x.CommittedMinor {
		return x, core.Refuse("BUDGET_COMMITTED", "The currency is fixed and the budget cannot fall below what is committed.")
	}
	if err = unit(c, in.UnitID); err != nil {
		return x, err
	}
	x, err = core.Update[Portfolio](c, "portfolios", x.ID, in.Version, core.Set{"name": in.Name, "unit_id": in.UnitID, "budget_minor": in.BudgetMinor, "sla_days": in.SLADays})
	if err == nil {
		c.Audit("portfolio.changed", "portfolio", x.ID, map[string]any{"budget_minor": x.BudgetMinor})
	}
	return x, err
}

var rank = map[string]int{"VIEWER": 1, "REQUESTER": 2, "APPROVER": 3}

// portfolio loads a portfolio on which the caller holds at least role. A
// portfolio of somebody else does not exist for the caller.
func portfolio(c *core.C, id ids.ID, role string) (Portfolio, error) {
	if _, err := admitted(c); err != nil {
		return Portfolio{}, err
	}
	x, err := core.Own[Portfolio](c, "portfolios", "portfolio", id)
	if err != nil || chief(c) {
		return x, err
	}
	var have string
	if _, err = c.Scan([]any{&have}, `SELECT role FROM portfolio_access WHERE portfolio_id=$1 AND account_id=$2`, x.ID, c.P.Account); err != nil {
		return x, err
	}
	if rank[have] == 0 {
		return Portfolio{}, core.Missing("portfolio")
	}
	if rank[have] < rank[role] {
		return x, core.Denied("PORTFOLIO_ROLE_REQUIRED", "This needs the role "+role+" on the portfolio.")
	}
	return x, nil
}

// visible limits lists to the caller's portfolios ($1 workspace, $2 account, $3 chief).
const visible = `workspace_id=$1 AND ($3 OR id IN (SELECT portfolio_id FROM portfolio_access WHERE account_id=$2))`

// Grant gives or removes a person's place.
type Grant struct {
	AccountID ids.ID `json:"account_id" schema:"required"`
	Role      string `json:"role" schema:"enum=VIEWER|REQUESTER|APPROVER"`
}

func grant(c *core.C, in Grant) (core.Page[Access], error) {
	out := core.Page[Access]{}
	x, err := core.Lock[Portfolio](c, "portfolios", "portfolio", c.ID("id"))
	if err != nil {
		return out, err
	}
	if !chief(c) {
		return out, core.Denied("PROPRIETOR_ONLY", "The organisation's representative gives access.")
	}
	if in.Role == "" {
		_, err = c.Exec(`DELETE FROM portfolio_access WHERE portfolio_id=$1 AND account_id=$2`, x.ID, in.AccountID)
	} else {
		var ok bool
		if ok, err = c.Exists(`workspace_memberships WHERE workspace_id=$1 AND account_id=$2 AND state='ACTIVE'`, c.P.Workspace, in.AccountID); err == nil && !ok {
			err = core.Missing("member")
		}
		if err == nil {
			_, err = c.Exec(`INSERT INTO portfolio_access(portfolio_id,account_id,role,granted_by) VALUES($1,$2,$3,$4) ON CONFLICT (portfolio_id,account_id) DO UPDATE SET role=EXCLUDED.role,granted_by=EXCLUDED.granted_by`, x.ID, in.AccountID, in.Role, c.P.Account)
		}
	}
	if err != nil {
		return out, err
	}
	c.Audit("portfolio.access", "portfolio", x.ID, map[string]any{"account_id": in.AccountID, "role": in.Role})
	out.Items, err = core.All[Access](c, `portfolio_access WHERE portfolio_id=$1 ORDER BY created_at LIMIT 200`, x.ID)
	return out, err
}

func closePortfolio(c *core.C, in engagements.Reason) (Portfolio, error) {
	x, err := core.Lock[Portfolio](c, "portfolios", "portfolio", c.ID("id"))
	if err != nil {
		return x, err
	}
	if !chief(c) {
		return x, core.Denied("PROPRIETOR_ONLY", "The organisation's representative closes portfolios.")
	}
	if busy, err := c.Exists(`batch_rows WHERE portfolio_id=$1 AND state IN ('VALID','QUEUED','ASSIGNED','ACCEPTED')`, x.ID); err != nil || busy {
		return x, errors.Join(err, core.Refuse("PORTFOLIO_BUSY", "Finish or cancel its batches first."))
	}
	c.Audit("portfolio.closed", "portfolio", x.ID, map[string]any{"reason": in.Reason})
	return core.Transition[Portfolio](c, "portfolios", x.Base, "CLOSED", nil)
}

// Price is one agreed service.
type Price struct {
	Service       string   `json:"service" schema:"required,format=code"`
	Regions       []string `json:"regions" schema:"required,format=region,items=60"`
	AmountMinor   int64    `json:"amount_minor" schema:"required,min=1"`
	ExpensesMinor int64    `json:"expenses_minor" schema:"min=0"`
	Days          int      `json:"days" schema:"required,min=1,max=365"`
	Deliverables  []string `json:"deliverables" schema:"required,max=200,items=30"`
}

// Agreement is a master service agreement with one practice.
type Agreement struct {
	core.Base
	ProviderID ids.ID     `json:"provider_id"`
	Title      string     `json:"title"`
	Currency   string     `json:"currency"`
	Prices     []Price    `json:"prices"`
	Reliance   string     `json:"reliance"`
	Terms      string     `json:"terms"`
	MaxOpen    int        `json:"max_open"`
	StartsOn   time.Time  `json:"starts_on"`
	EndsOn     time.Time  `json:"ends_on"`
	Digest     string     `json:"digest"`
	ProposedBy ids.ID     `json:"proposed_by"`
	SignedBy   *ids.ID    `json:"signed_by"`
	SignedAt   *time.Time `json:"signed_at"`
	Reason     string     `json:"reason"`
}

// price is the agreed line for a service in a region.
func (a Agreement) price(service, region string) (Price, bool) {
	for _, p := range a.Prices {
		if p.Service == service && slices.ContainsFunc(p.Regions, func(r string) bool { return credentials.Covers(r, region) }) {
			return p, true
		}
	}
	return Price{}, false
}

// AgreementInput proposes an agreement. The practice is named by one of its
// published services.
type AgreementInput struct {
	OfferingID ids.ID    `json:"offering_id" schema:"required"`
	Title      string    `json:"title" schema:"required,min=5,max=200"`
	Currency   string    `json:"currency" schema:"required,format=currency"`
	Prices     []Price   `json:"prices" schema:"required,items=100"`
	Reliance   string    `json:"reliance" schema:"required,min=10,max=2000"`
	Terms      string    `json:"terms" schema:"required,min=10,max=10000"`
	MaxOpen    int       `json:"max_open" schema:"required,min=1,max=100000"`
	StartsOn   core.Date `json:"starts_on" schema:"required"`
	EndsOn     core.Date `json:"ends_on" schema:"required"`
}

func digest(v any) string {
	raw, _ := json.Marshal(v) // plain values always encode
	return security.SHA256Hex(raw)
}

func propose(c *core.C, in AgreementInput) (Agreement, error) {
	if _, err := admitted(c); err != nil {
		return Agreement{}, err
	}
	var provider ids.ID
	found, err := c.Scan([]any{&provider}, `SELECT o.workspace_id FROM offerings o JOIN workspaces w ON w.id=o.workspace_id WHERE o.id=$1 AND o.state='PUBLISHED' AND w.state='ACTIVE'`, in.OfferingID)
	if err != nil || !found {
		return Agreement{}, errors.Join(err, core.Missing("service"))
	}
	if provider == c.P.Workspace {
		return Agreement{}, core.Refuse("SELF_DEALING", "An institution cannot commission its own practice.")
	}
	seen := map[string]bool{}
	for _, p := range in.Prices {
		if ok, err := c.Exists(`current_services WHERE code=$1 AND active`, p.Service); err != nil || !ok {
			return Agreement{}, errors.Join(err, core.Bad("UNKNOWN_SERVICE", "%s is not a service of this platform.", p.Service))
		}
		for _, r := range p.Regions {
			if seen[p.Service+r] {
				return Agreement{}, core.Bad("DUPLICATE_PRICE", "%s has two prices in %s.", p.Service, r)
			}
			seen[p.Service+r] = true
		}
	}
	a := Agreement{Base: c.New("PROPOSED"), ProviderID: provider, Title: in.Title, Currency: in.Currency, Prices: in.Prices, Reliance: in.Reliance, Terms: in.Terms, MaxOpen: in.MaxOpen, StartsOn: *core.Day(in.StartsOn), EndsOn: *core.Day(in.EndsOn), ProposedBy: c.P.Account}
	if a.EndsOn.Before(a.StartsOn) || a.EndsOn.Before(c.Now()) {
		return a, core.Bad("INVALID_DATES", "The agreement ends after it starts, in the future.")
	}
	a.Digest = digest(map[string]any{"institution": a.WorkspaceID, "provider": a.ProviderID, "title": a.Title, "currency": a.Currency, "prices": a.Prices, "reliance": a.Reliance, "terms": a.Terms, "max_open": a.MaxOpen, "starts_on": in.StartsOn, "ends_on": in.EndsOn})
	if a, err = core.Insert(c, "standing_agreements", a); err != nil {
		return a, err
	}
	c.Audit("agreement.proposed", "standing_agreement", a.ID, map[string]any{"digest": a.Digest, "provider_id": provider})
	return a, tellPractice(c, provider, "An institution proposes a standing agreement", a.ID, "proposed")
}

// tellPractice reaches the people who may sign for a practice.
func tellPractice(c *core.C, workspace ids.ID, title string, id ids.ID, key string) error {
	list, err := core.All[struct {
		ID ids.ID `json:"account_id"`
	}](c, `workspace_memberships WHERE workspace_id=$1 AND state='ACTIVE' AND 'PROPRIETOR'=ANY(roles) ORDER BY id LIMIT 5`, workspace)
	if err != nil {
		return err
	}
	for _, p := range list {
		if err = c.Notify(core.Notice{Kind: "INSTITUTION", Account: p.ID, Workspace: workspace, Title: title, Message: "Open the app for details.", LinkType: "standing_agreement", Link: id, Dedupe: "agreement:" + id.String() + ":" + key + ":" + p.ID.String()}); err != nil {
			return err
		}
	}
	return nil
}

// Signing answers one exact agreement.
type Signing struct {
	Digest string `json:"digest" schema:"required,min=64,max=64"`
	Accept *bool  `json:"accept" schema:"required"`
	Reason string `json:"reason" schema:"max=1000"`
}

func signAgreement(c *core.C, in Signing) (Agreement, error) {
	a, err := core.One[Agreement](c, "agreement", `standing_agreements WHERE id=$1 AND provider_id=$2 FOR UPDATE`, c.ID("id"), c.P.Workspace)
	if err != nil {
		return a, err
	}
	if in.Digest != a.Digest {
		return a, core.Refuse("TERMS_CHANGED", "These are not the terms that were proposed.")
	}
	to, set := "DECLINED", core.Set{"reason": in.Reason}
	if *in.Accept {
		if err = workspaces.Verified(c); err != nil {
			return a, err
		}
		if !a.EndsOn.After(c.Now()) {
			return a, core.Refuse("AGREEMENT_OVER", "The agreed period has ended.")
		}
		to, set = "ACTIVE", core.Set{"signed_by": c.P.Account, "signed_at": c.Now()}
	}
	if a, err = core.Transition[Agreement](c, "standing_agreements", a.Base, to, set); err != nil {
		return a, err
	}
	c.Audit("agreement."+strings.ToLower(to), "standing_agreement", a.ID, map[string]any{"digest": a.Digest})
	return a, c.Notify(core.Notice{Kind: "INSTITUTION", Account: a.ProposedBy, Workspace: a.WorkspaceID, Title: "A practice answered your agreement", Message: "Open the app for details.", LinkType: "standing_agreement", Link: a.ID, Dedupe: "agreement:" + a.ID.String() + ":" + to})
}

// endAgreement stops new assignments. Signed mandates go on.
func endAgreement(c *core.C, in engagements.Reason) (Agreement, error) {
	a, err := core.One[Agreement](c, "agreement", `standing_agreements WHERE id=$1 AND $2 IN (workspace_id,provider_id) FOR UPDATE`, c.ID("id"), c.P.Workspace)
	if err != nil {
		return a, err
	}
	if a, err = core.Transition[Agreement](c, "standing_agreements", a.Base, "ENDED", core.Set{"reason": in.Reason}); err != nil {
		return a, err
	}
	c.Audit("agreement.ended", "standing_agreement", a.ID, map[string]any{"reason": in.Reason})
	other := a.ProviderID
	if other == c.P.Workspace {
		other = a.WorkspaceID
	}
	return a, tellPractice(c, other, "A standing agreement ended", a.ID, "ended")
}

// client is the party of a portfolio's mandates: the institution.
func client(workspace, account ids.ID) engagements.Party {
	return engagements.Party{Domain: platform.DomainProfessionalServices, ID: account, Org: workspace}
}
