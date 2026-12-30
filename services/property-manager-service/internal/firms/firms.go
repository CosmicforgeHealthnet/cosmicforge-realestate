// Package firms holds property management firms: the firm record, branches
// and teams, roles, staff invitations and memberships, per-mandate scope
// grants, shifts and capacity (spec §§8-9). A firm is administered only by
// its live members within their role; nobody can grant a capability they do
// not hold, and privileged changes need a recent step-up.
package firms

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/api"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/identity"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

const tag = "02 Firms & Staff"

// StepUp checks a recent step-up on the request's session.
type StepUp func(ctx context.Context) error

// Deps are the module's external dependencies.
type Deps struct {
	// StepUp is identity's step-up check (required for privileged changes).
	StepUp StepUp
	// Mailer sends invitations (nil: invitations unavailable).
	Mailer identity.Mailer
	// InvitationURL is the app link an invitation points to; the invitation
	// id and token are appended as query parameters.
	InvitationURL string
	// InvitationTTL defaults to 7 days.
	InvitationTTL time.Duration
}

// Module is the firms bounded context.
type Module struct {
	rt   *domainkit.Runtime
	deps Deps
}

// New builds the module.
func New(rt *domainkit.Runtime, deps Deps) *Module {
	if deps.InvitationTTL == 0 {
		deps.InvitationTTL = 7 * 24 * time.Hour
	}
	return &Module{rt: rt, deps: deps}
}

// Routes declares the module's HTTP operations.
func (m *Module) Routes() []api.Route {
	r := func(method, path string, status int, req any, h http.HandlerFunc, summary string, query ...api.Param) api.Route {
		return api.Route{Method: method, Path: path, Audience: api.Actor, Tag: tag, Status: status, Req: req, Handler: h, Summary: summary, Query: query}
	}
	g, p := http.MethodGet, http.MethodPost
	return []api.Route{
		r(g, "/firms", 200, nil, m.listFirms, "Firms the signed-in manager is a live member of, with the member's role."),
		r(p, "/firms", 201, firmInput{}, m.createFirm, "Create a firm (company representatives only). The creator becomes its FIRM_ADMIN and signatory; the firm is DRAFT until its KYB is VERIFIED."),
		r(g, "/firms/{firm_id}", 200, nil, m.getFirm, "One firm (members only)."),
		r(http.MethodPatch, "/firms/{firm_id}", 200, firmPatch{}, m.patchFirm, "Update trading name (firm.manage)."),
		r(g, "/firms/{firm_id}/branches", 200, nil, m.listBranches, "Branches of the firm."),
		r(p, "/firms/{firm_id}/branches", 201, branchInput{}, m.createBranch, "Create a branch (firm.manage)."),
		r(g, "/firms/{firm_id}/teams", 200, nil, m.listTeams, "Teams of the firm."),
		r(p, "/firms/{firm_id}/teams", 201, teamInput{}, m.createTeam, "Create a team, optionally in a branch (firm.manage)."),
		r(g, "/firms/{firm_id}/roles", 200, nil, m.listRoles, "System and custom roles with their capabilities."),
		r(p, "/firms/{firm_id}/roles", 201, roleInput{}, m.createRole, "Create a custom role (roles.manage, recent step-up). Its capabilities must all be held by the actor."),
		r(g, "/firms/{firm_id}/staff-invitations", 200, nil, m.listInvitations, "Pending and past invitations (staff.manage)."),
		r(p, "/firms/{firm_id}/staff-invitations", 201, invitationInput{}, m.invite, "Invite a person by email to a role (staff.manage, recent step-up, firm ACTIVE). The secret link is emailed, never returned."),
		r(p, "/firms/{firm_id}/staff-invitations/{invitation_id}/revoke", 200, nil, m.revokeInvitation, "Revoke a pending invitation (staff.manage)."),
		r(p, "/staff-invitations/{invitation_id}/accept", 200, acceptInput{}, m.acceptInvitation, "Accept an invitation with its emailed token; the signed-in account's verified email must match."),
		r(g, "/firms/{firm_id}/members", 200, nil, m.listMembers, "Live members of the firm."),
		r(http.MethodPatch, "/firms/{firm_id}/members/{member_id}", 200, memberPatch{}, m.patchMember, "Change a member's role, branch, team or term (staff.manage, recent step-up; never one's own role)."),
		r(p, "/firms/{firm_id}/members/{member_id}/revoke", 200, reasonInput{}, m.revokeMember, "Remove a member: their firm access and grants end immediately (staff.manage; the last admin cannot be removed)."),
		r(g, "/firms/{firm_id}/scope-grants", 200, nil, m.listGrants, "Active per-mandate scope grants."),
		r(p, "/firms/{firm_id}/scope-grants", 201, grantInput{}, m.createGrant, "Grant a member operational capabilities on one firm-held mandate (staff.manage, recent step-up; only capabilities the member's role and the actor hold)."),
		r(p, "/scope-grants/{grant_id}/revoke", 200, nil, m.revokeGrant, "Revoke a scope grant immediately (staff.manage in its firm)."),
		r(g, "/shifts", 200, nil, m.listShifts, "Shifts (query: firm_id required; from, to).", api.Param{Name: "firm_id", Required: true}, api.Param{Name: "from"}, api.Param{Name: "to"}),
		r(p, "/shifts", 201, shiftInput{}, m.createShift, "Schedule a member's shift (shifts.manage); overlapping shifts of the same member are refused."),
		r(g, "/memberships", 200, nil, m.listMemberships, "The signed-in manager's live firm memberships."),
		r(g, "/capacity-rules", 200, nil, m.listCapacity, "Capacity rules of the signed-in manager (query firm_id for a firm's), with units in use.", api.Param{Name: "firm_id"}),
		r(p, "/capacity-rules", 201, capacityInput{}, m.createCapacity, "Publish capacity for a service, property category and region: own (independent) or a firm's (capacity.manage)."),
		r(http.MethodPatch, "/capacity-rules/{rule_id}", 200, capacityPatch{}, m.patchCapacity, "Change max units or deactivate; never below units already in use."),
		{Method: g, Path: "/manager-staff-authorizations/{account_id}", Audience: api.Internal, Tag: "_Internal", Status: 200, Handler: m.internalAuthorization,
			Query:   []api.Param{{Name: "firm_id", Required: true}, {Name: "capability", Required: true}, {Name: "mandate_source", Description: "BUSINESS or OWNER (operational capabilities)"}, {Name: "mandate_id"}},
			Callers: "business-operations-service, individual-owner-service, admin-service",
			Summary: "Effective-scope decision for a firm member (advisory: the source re-checks its own mandate at commit)."},
	}
}

// Events declares the event types the module produces.
func (m *Module) Events() []api.Event {
	return []api.Event{
		{Type: "property_manager.firm.updated.v1", Aggregate: "firm",
			Payload: map[string]any{"firm_id": api.UUID, "state": api.Enum("DRAFT", "KYB_PENDING", "ACTIVE", "SUSPENDED", "CLOSED"), "action": api.Str, "version": api.Int}, Required: []string{"firm_id", "state", "action"}},
		{Type: "property_manager.staff.scope.changed.v1", Aggregate: "staff_membership",
			Payload: map[string]any{"firm_id": api.UUID, "membership_id": api.UUID, "account_id": api.UUID, "change": api.Str, "membership_version": api.Int,
				"mandate_source": api.Str, "mandate_id": api.UUID, "capabilities": api.Strs()}, Required: []string{"firm_id", "membership_id", "account_id", "change"}},
		{Type: "property_manager.capacity.changed.v1", Aggregate: "capacity_rule",
			Payload: map[string]any{"rule_id": api.UUID, "owner_type": api.Enum("ACCOUNT", "FIRM"), "owner_id": api.UUID, "service_code": api.Str, "property_category": api.Str,
				"region_code": api.Str, "max_units": api.Int, "units_in_use": api.Int, "active": map[string]any{"type": "boolean"}}, Required: []string{"rule_id", "owner_type", "owner_id", "max_units"}},
	}
}

// ---- shared helpers ----

func param(r *http.Request, name string) (ids.ID, error) {
	id, err := ids.ParseV7(chi.URLParam(r, name))
	if err != nil {
		return ids.Nil, apperrors.InvalidRequest("A canonical " + name + " is required.")
	}
	return id, nil
}

func errNotFound() error { return apperrors.NotFound("FIRM_NOT_FOUND", "Firm not found.") }

// member requires a live membership in firm (else 404, never revealing the
// firm) holding every capability in caps (else 403).
func (m *Module) member(ctx context.Context, q querier, firm ids.ID, caps ...string) (Member, error) {
	mem, err := LiveMember(ctx, q, firm, domainkit.ActorID(ctx), m.rt.Now())
	if errors.Is(err, ErrNotMember) {
		return mem, errNotFound()
	}
	if err != nil {
		return mem, err
	}
	for _, c := range caps {
		if !mem.Has(c) {
			return mem, apperrors.PermissionDenied("Your firm role does not include " + c + ".")
		}
	}
	return mem, nil
}

func (m *Module) stepUp(ctx context.Context) error {
	if m.deps.StepUp == nil {
		return apperrors.Unavailable("Step-up is not configured.")
	}
	return m.deps.StepUp(ctx)
}

func (m *Module) history(ctx context.Context, tx pgx.Tx, firm ids.ID, membership *ids.ID, change string, details map[string]any) error {
	raw, _ := json.Marshal(details)
	_, err := tx.Exec(ctx, `INSERT INTO staff_assignment_history(id,firm_id,membership_id,change,details,actor_id) VALUES($1,$2,$3,$4,$5,$6)`, ids.New(), firm, membership, change, raw, domainkit.ActorID(ctx))
	return err
}

func (m *Module) firmEvent(ctx context.Context, firm ids.ID, state, action string, version int64) (events.Envelope, error) {
	return m.rt.Event(ctx, "property_manager.firm.updated.v1", "firm", firm, map[string]any{"firm_id": firm, "state": state, "action": action, "version": version})
}

func (m *Module) scopeEvent(ctx context.Context, firm, membership, account ids.ID, change string, version int64, extra map[string]any) (events.Envelope, error) {
	p := map[string]any{"firm_id": firm, "membership_id": membership, "account_id": account, "change": change, "membership_version": version}
	for k, v := range extra {
		p[k] = v
	}
	return m.rt.Event(ctx, "property_manager.staff.scope.changed.v1", "staff_membership", membership, p)
}

func list[T any](ctx context.Context, m *Module, w http.ResponseWriter, r *http.Request, sql string, scan func(pgx.Rows) (T, error), args ...any) {
	rows, err := m.rt.Pool.Query(ctx, sql, args...)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []T{}
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		out = append(out, v)
	}
	if err = rows.Err(); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": out})
}

// ---- firms ----

// Firm is a firm record.
type Firm struct {
	ID                 ids.ID    `json:"id"`
	LegalName          string    `json:"legal_name"`
	TradingName        string    `json:"trading_name"`
	RegistrationNumber string    `json:"registration_number"`
	CountryCode        string    `json:"country_code"`
	State              string    `json:"state"`
	Version            int64     `json:"version"`
	CreatedAt          time.Time `json:"created_at"`
	MyRole             string    `json:"my_role,omitempty"`
}

const firmCols = `f.id,f.legal_name,f.trading_name,f.registration_number,f.country_code,f.state,f.version,f.created_at`

func scanFirm(row pgx.Row, extra ...any) (Firm, error) {
	var f Firm
	err := row.Scan(append([]any{&f.ID, &f.LegalName, &f.TradingName, &f.RegistrationNumber, &f.CountryCode, &f.State, &f.Version, &f.CreatedAt}, extra...)...)
	if errors.Is(err, pgx.ErrNoRows) {
		return f, errNotFound()
	}
	return f, err
}

type firmInput struct {
	LegalName          string `json:"legal_name" schema:"required,min=2,max=200"`
	TradingName        string `json:"trading_name" schema:"max=200"`
	RegistrationNumber string `json:"registration_number" schema:"required,min=2,max=64"`
	CountryCode        string `json:"country_code" schema:"required,pattern=^[A-Z]{2}$"`
}

var (
	countryRE = regexp.MustCompile(`^[A-Z]{2}$`)
	regionRE  = regexp.MustCompile(`^[A-Z]{2}(-[A-Z0-9]{1,3})?$`)
	keyRE     = regexp.MustCompile(`^[A-Z][A-Z0-9_]{1,63}$`)
)

func (m *Module) createFirm(w http.ResponseWriter, r *http.Request) {
	var in firmInput
	m.rt.Command(w, r, "firm.create", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		actor := domainkit.ActorID(ctx)
		in.LegalName, in.TradingName, in.RegistrationNumber = strings.TrimSpace(in.LegalName), strings.TrimSpace(in.TradingName), strings.ToUpper(strings.TrimSpace(in.RegistrationNumber))
		if len(in.LegalName) < 2 || len(in.LegalName) > 200 || len(in.TradingName) > 200 || len(in.RegistrationNumber) < 2 || len(in.RegistrationNumber) > 64 || !countryRE.MatchString(in.CountryCode) {
			return domainkit.Change{}, apperrors.InvalidRequest("legal_name, registration_number and an ISO country_code are required.")
		}
		var accountType string
		if err := tx.QueryRow(ctx, `SELECT account_type FROM account_profiles WHERE account_id=$1`, actor).Scan(&accountType); err != nil {
			return domainkit.Change{}, err
		}
		if accountType != identity.TypeCompanyRep {
			return domainkit.Change{}, apperrors.PermissionDenied("Only company representative accounts can create a firm.")
		}
		f := Firm{ID: ids.New(), LegalName: in.LegalName, TradingName: in.TradingName, RegistrationNumber: in.RegistrationNumber, CountryCode: in.CountryCode, State: "DRAFT", Version: 1}
		if err := tx.QueryRow(ctx, `INSERT INTO manager_firms(id,legal_name,trading_name,registration_number,country_code,created_by) VALUES($1,$2,$3,$4,$5,$6) RETURNING created_at`,
			f.ID, f.LegalName, f.TradingName, f.RegistrationNumber, f.CountryCode, actor).Scan(&f.CreatedAt); err != nil {
			if database.IsUniqueViolation(err, "") {
				return domainkit.Change{}, apperrors.Conflict("FIRM_EXISTS", "A firm with this registration number already exists in this country.")
			}
			return domainkit.Change{}, err
		}
		var admin ids.ID
		for _, sr := range SystemRoles {
			id := ids.New()
			if sr.key == "FIRM_ADMIN" {
				admin = id
			}
			if _, err := tx.Exec(ctx, `INSERT INTO firm_roles(id,firm_id,key,name,capabilities,all_mandates,system) VALUES($1,$2,$3,$4,$5,$6,true)`, id, f.ID, sr.key, sr.name, sr.caps, sr.allMandates); err != nil {
				return domainkit.Change{}, err
			}
		}
		membership := ids.New()
		if _, err := tx.Exec(ctx, `INSERT INTO staff_memberships(id,firm_id,account_id,role_id,is_signatory) VALUES($1,$2,$3,$4,true)`, membership, f.ID, actor, admin); err != nil {
			return domainkit.Change{}, err
		}
		if err := m.history(ctx, tx, f.ID, &membership, "FIRM_CREATED", map[string]any{"role": "FIRM_ADMIN", "signatory": true}); err != nil {
			return domainkit.Change{}, err
		}
		f.MyRole = "FIRM_ADMIN"
		ev, err := m.firmEvent(ctx, f.ID, f.State, "CREATED", f.Version)
		if err != nil {
			return domainkit.Change{}, err
		}
		return domainkit.Change{Status: http.StatusCreated, Body: f, Events: []events.Envelope{ev},
			Audit: &audit.Event{Action: "firm.created", TargetType: "firm", TargetID: f.ID, Changes: map[string]any{"legal_name": f.LegalName, "country_code": f.CountryCode}}}, nil
	})
}

func (m *Module) listFirms(w http.ResponseWriter, r *http.Request) {
	list(r.Context(), m, w, r, `SELECT `+firmCols+`,ro.key FROM manager_firms f JOIN staff_memberships s ON s.firm_id=f.id JOIN firm_roles ro ON ro.id=s.role_id
		WHERE s.account_id=$1 AND s.state='ACTIVE' ORDER BY f.created_at DESC`, func(rows pgx.Rows) (Firm, error) {
		var f Firm
		return scanFirm(rows, &f.MyRole)
	}, domainkit.ActorID(r.Context()))
}

func (m *Module) getFirm(w http.ResponseWriter, r *http.Request) {
	firm, err := param(r, "firm_id")
	var mem Member
	if err == nil {
		mem, err = m.member(r.Context(), m.rt.Pool, firm)
	}
	var f Firm
	if err == nil {
		f, err = scanFirm(m.rt.Pool.QueryRow(r.Context(), `SELECT `+firmCols+` FROM manager_firms f WHERE f.id=$1`, firm))
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	f.MyRole = mem.RoleKey
	domainkit.Data(w, http.StatusOK, f)
}

type firmPatch struct {
	TradingName *string `json:"trading_name,omitempty" schema:"max=200"`
	Version     int64   `json:"version" schema:"required"`
}

func (m *Module) patchFirm(w http.ResponseWriter, r *http.Request) {
	firm, err := param(r, "firm_id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in firmPatch
	m.rt.Command(w, r, "firm.update", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if _, err := m.member(ctx, tx, firm, CapFirmManage); err != nil {
			return domainkit.Change{}, err
		}
		f, err := scanFirm(tx.QueryRow(ctx, `SELECT `+firmCols+` FROM manager_firms f WHERE f.id=$1 FOR UPDATE`, firm))
		if err != nil {
			return domainkit.Change{}, err
		}
		if f.Version != in.Version {
			return domainkit.Change{}, apperrors.Conflict("VERSION_CONFLICT", "The firm has changed; reload and retry.")
		}
		if in.TradingName != nil {
			if len(strings.TrimSpace(*in.TradingName)) > 200 {
				return domainkit.Change{}, apperrors.InvalidRequest("trading_name is at most 200 characters.")
			}
			f.TradingName = strings.TrimSpace(*in.TradingName)
		}
		if err = tx.QueryRow(ctx, `UPDATE manager_firms SET trading_name=$2,version=version+1,updated_at=now() WHERE id=$1 RETURNING version`, firm, f.TradingName).Scan(&f.Version); err != nil {
			return domainkit.Change{}, err
		}
		ev, err := m.firmEvent(ctx, firm, f.State, "UPDATED", f.Version)
		if err != nil {
			return domainkit.Change{}, err
		}
		return domainkit.Change{Body: f, Events: []events.Envelope{ev}, Audit: &audit.Event{Action: "firm.updated", TargetType: "firm", TargetID: firm, Changes: map[string]any{"trading_name": f.TradingName}}}, nil
	})
}

// ApplyKYB moves the firm with its KYB verification status (called by the
// verification module inside its transaction). It returns the envelope to
// publish when the firm state changed.
func ApplyKYB(ctx context.Context, rt *domainkit.Runtime, tx pgx.Tx, firm ids.ID, status string) (*events.Envelope, error) {
	var state string
	var version int64
	if err := tx.QueryRow(ctx, `SELECT state,version FROM manager_firms WHERE id=$1 FOR UPDATE`, firm).Scan(&state, &version); err != nil {
		return nil, err
	}
	next := state
	switch status {
	case "VERIFIED":
		if state != "CLOSED" {
			next = "ACTIVE"
		}
	case "SUBMITTED", "PROCESSING", "MANUAL_REVIEW":
		if state == "DRAFT" {
			next = "KYB_PENDING"
		}
	case "REJECTED", "EXPIRED":
		switch state {
		case "ACTIVE":
			next = "SUSPENDED"
		case "KYB_PENDING":
			next = "DRAFT"
		}
	}
	if next == state {
		return nil, nil
	}
	if err := tx.QueryRow(ctx, `UPDATE manager_firms SET state=$2,version=version+1,updated_at=now() WHERE id=$1 RETURNING version`, firm, next).Scan(&version); err != nil {
		return nil, err
	}
	ev, err := rt.Event(ctx, "property_manager.firm.updated.v1", "firm", firm, map[string]any{"firm_id": firm, "state": next, "action": "KYB_" + status, "version": version})
	return &ev, err
}

// ---- branches and teams ----

// Branch is a firm branch.
type Branch struct {
	ID         ids.ID `json:"id"`
	Name       string `json:"name"`
	RegionCode string `json:"region_code"`
	City       string `json:"city"`
	Active     bool   `json:"active"`
	Version    int64  `json:"version"`
}

type branchInput struct {
	Name       string `json:"name" schema:"required,min=2,max=120"`
	RegionCode string `json:"region_code" schema:"required,pattern=^[A-Z]{2}(-[A-Z0-9]{1,3})?$"`
	City       string `json:"city" schema:"max=120"`
}

func (m *Module) listBranches(w http.ResponseWriter, r *http.Request) {
	firm, err := param(r, "firm_id")
	if err == nil {
		_, err = m.member(r.Context(), m.rt.Pool, firm)
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	list(r.Context(), m, w, r, `SELECT id,name,region_code,city,active,version FROM firm_branches WHERE firm_id=$1 ORDER BY name`, func(rows pgx.Rows) (Branch, error) {
		var b Branch
		return b, rows.Scan(&b.ID, &b.Name, &b.RegionCode, &b.City, &b.Active, &b.Version)
	}, firm)
}

func (m *Module) createBranch(w http.ResponseWriter, r *http.Request) {
	firm, err := param(r, "firm_id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in branchInput
	m.rt.Command(w, r, "firm.branch.create", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if _, err := m.member(ctx, tx, firm, CapFirmManage); err != nil {
			return domainkit.Change{}, err
		}
		b := Branch{ID: ids.New(), Name: strings.TrimSpace(in.Name), RegionCode: in.RegionCode, City: strings.TrimSpace(in.City), Active: true, Version: 1}
		if len(b.Name) < 2 || len(b.Name) > 120 || !regionRE.MatchString(b.RegionCode) || len(b.City) > 120 {
			return domainkit.Change{}, apperrors.InvalidRequest("name (2-120) and an ISO 3166 region_code (e.g. NG-LA) are required.")
		}
		if _, err := tx.Exec(ctx, `INSERT INTO firm_branches(id,firm_id,name,region_code,city) VALUES($1,$2,$3,$4,$5)`, b.ID, firm, b.Name, b.RegionCode, b.City); err != nil {
			if database.IsUniqueViolation(err, "") {
				return domainkit.Change{}, apperrors.Conflict("BRANCH_EXISTS", "A branch with this name exists.")
			}
			return domainkit.Change{}, err
		}
		return domainkit.Change{Status: http.StatusCreated, Body: b, Audit: &audit.Event{Action: "firm.branch_created", TargetType: "firm", TargetID: firm, Metadata: map[string]any{"branch_id": b.ID}}}, nil
	})
}

// Team is a firm team.
type Team struct {
	ID       ids.ID  `json:"id"`
	BranchID *ids.ID `json:"branch_id"`
	Name     string  `json:"name"`
	Active   bool    `json:"active"`
	Version  int64   `json:"version"`
}

type teamInput struct {
	Name     string  `json:"name" schema:"required,min=2,max=120"`
	BranchID *ids.ID `json:"branch_id,omitempty"`
}

func (m *Module) listTeams(w http.ResponseWriter, r *http.Request) {
	firm, err := param(r, "firm_id")
	if err == nil {
		_, err = m.member(r.Context(), m.rt.Pool, firm)
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	list(r.Context(), m, w, r, `SELECT id,branch_id,name,active,version FROM firm_teams WHERE firm_id=$1 ORDER BY name`, func(rows pgx.Rows) (Team, error) {
		var t Team
		return t, rows.Scan(&t.ID, &t.BranchID, &t.Name, &t.Active, &t.Version)
	}, firm)
}

func (m *Module) createTeam(w http.ResponseWriter, r *http.Request) {
	firm, err := param(r, "firm_id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in teamInput
	m.rt.Command(w, r, "firm.team.create", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if _, err := m.member(ctx, tx, firm, CapFirmManage); err != nil {
			return domainkit.Change{}, err
		}
		t := Team{ID: ids.New(), BranchID: in.BranchID, Name: strings.TrimSpace(in.Name), Active: true, Version: 1}
		if len(t.Name) < 2 || len(t.Name) > 120 {
			return domainkit.Change{}, apperrors.InvalidRequest("name must be 2-120 characters.")
		}
		if err := m.inFirm(ctx, tx, "firm_branches", firm, t.BranchID); err != nil {
			return domainkit.Change{}, err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO firm_teams(id,firm_id,branch_id,name) VALUES($1,$2,$3,$4)`, t.ID, firm, t.BranchID, t.Name); err != nil {
			if database.IsUniqueViolation(err, "") {
				return domainkit.Change{}, apperrors.Conflict("TEAM_EXISTS", "A team with this name exists.")
			}
			return domainkit.Change{}, err
		}
		return domainkit.Change{Status: http.StatusCreated, Body: t, Audit: &audit.Event{Action: "firm.team_created", TargetType: "firm", TargetID: firm, Metadata: map[string]any{"team_id": t.ID}}}, nil
	})
}

// inFirm checks that an optional branch/team/role id belongs to firm.
func (m *Module) inFirm(ctx context.Context, q querier, table string, firm ids.ID, id *ids.ID) error {
	if id == nil {
		return nil
	}
	var ok bool
	if err := q.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM `+table+` WHERE id=$1 AND firm_id=$2)`, *id, firm).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return apperrors.InvalidRequest("The referenced " + strings.TrimPrefix(strings.TrimSuffix(table, "s"), "firm_") + " is not part of this firm.")
	}
	return nil
}
