package firms

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/identity"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

// TemplateStaffInvitation is seeded by notification-service.
const TemplateStaffInvitation = "manager.staff_invitation" // variables: firm_name, role_name, accept_url, expires_at

// ---- roles ----

// Role is a firm role.
type Role struct {
	ID                 ids.ID   `json:"id"`
	Key                string   `json:"key"`
	Name               string   `json:"name"`
	Capabilities       []string `json:"capabilities"`
	AllMandates        bool     `json:"all_mandates"`
	ApprovalLimitMinor *int64   `json:"approval_limit_minor"`
	Currency           *string  `json:"currency"`
	System             bool     `json:"system"`
	Version            int64    `json:"version"`
}

const roleCols = `id,key,name,capabilities,all_mandates,approval_limit_minor,currency,system,version`

func scanRole(row pgx.Row) (Role, error) {
	var r Role
	err := row.Scan(&r.ID, &r.Key, &r.Name, &r.Capabilities, &r.AllMandates, &r.ApprovalLimitMinor, &r.Currency, &r.System, &r.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, apperrors.NotFound("ROLE_NOT_FOUND", "Role not found in this firm.")
	}
	return r, err
}

func (m *Module) listRoles(w http.ResponseWriter, r *http.Request) {
	firm, err := param(r, "firm_id")
	if err == nil {
		_, err = m.member(r.Context(), m.rt.Pool, firm)
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	list(r.Context(), m, w, r, `SELECT `+roleCols+` FROM firm_roles WHERE firm_id=$1 ORDER BY system DESC, key`, func(rows pgx.Rows) (Role, error) { return scanRole(rows) }, firm)
}

type roleInput struct {
	Key                string   `json:"key" schema:"required,pattern=^[A-Z][A-Z0-9_]{1,63}$"`
	Name               string   `json:"name" schema:"required,min=2,max=120"`
	Capabilities       []string `json:"capabilities" schema:"required"`
	ApprovalLimitMinor *int64   `json:"approval_limit_minor,omitempty"`
	Currency           *string  `json:"currency,omitempty" schema:"pattern=^[A-Z]{3}$"`
}

func (m *Module) createRole(w http.ResponseWriter, r *http.Request) {
	firm, err := param(r, "firm_id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in roleInput
	m.rt.Command(w, r, "firm.role.create", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		actor, err := m.member(ctx, tx, firm, CapRolesManage)
		if err != nil {
			return domainkit.Change{}, err
		}
		if err = m.stepUp(ctx); err != nil {
			return domainkit.Change{}, err
		}
		in.Name = strings.TrimSpace(in.Name)
		if !keyRE.MatchString(in.Key) || len(in.Name) < 2 || len(in.Name) > 120 || len(in.Capabilities) == 0 || (in.ApprovalLimitMinor == nil) != (in.Currency == nil) ||
			in.ApprovalLimitMinor != nil && *in.ApprovalLimitMinor < 0 || in.Currency != nil && (len(*in.Currency) != 3 || strings.ToUpper(*in.Currency) != *in.Currency) {
			return domainkit.Change{}, apperrors.InvalidRequest("key, name and capabilities are required; approval_limit_minor and currency go together.")
		}
		for _, sr := range SystemRoles {
			if sr.key == in.Key {
				return domainkit.Change{}, apperrors.Conflict("ROLE_EXISTS", "That key is a system role.")
			}
		}
		slices.Sort(in.Capabilities)
		in.Capabilities = slices.Compact(in.Capabilities)
		for _, c := range in.Capabilities {
			if !Known(c) {
				return domainkit.Change{}, apperrors.InvalidRequest("Unknown capability " + c + ".")
			}
			if !actor.Has(c) {
				return domainkit.Change{}, apperrors.PermissionDenied("You cannot grant " + c + ", which your own role does not include.")
			}
		}
		role := Role{ID: ids.New(), Key: in.Key, Name: in.Name, Capabilities: in.Capabilities, ApprovalLimitMinor: in.ApprovalLimitMinor, Currency: in.Currency, Version: 1}
		if _, err = tx.Exec(ctx, `INSERT INTO firm_roles(id,firm_id,key,name,capabilities,approval_limit_minor,currency) VALUES($1,$2,$3,$4,$5,$6,$7)`,
			role.ID, firm, role.Key, role.Name, role.Capabilities, role.ApprovalLimitMinor, role.Currency); err != nil {
			if database.IsUniqueViolation(err, "") {
				return domainkit.Change{}, apperrors.Conflict("ROLE_EXISTS", "A role with this key exists.")
			}
			return domainkit.Change{}, err
		}
		if err = m.history(ctx, tx, firm, nil, "ROLE_CREATED", map[string]any{"role_id": role.ID, "key": role.Key, "capabilities": role.Capabilities}); err != nil {
			return domainkit.Change{}, err
		}
		return domainkit.Change{Status: http.StatusCreated, Body: role, Audit: &audit.Event{Action: "firm.role_created", TargetType: "firm", TargetID: firm, Changes: map[string]any{"key": role.Key, "capabilities": role.Capabilities}}}, nil
	})
}

// ---- invitations ----

// Invitation is a staff invitation (never including its token).
type Invitation struct {
	ID        ids.ID     `json:"id"`
	FirmID    ids.ID     `json:"firm_id"`
	Email     string     `json:"email"`
	RoleID    ids.ID     `json:"role_id"`
	BranchID  *ids.ID    `json:"branch_id"`
	TeamID    *ids.ID    `json:"team_id"`
	State     string     `json:"state"`
	ExpiresAt time.Time  `json:"expires_at"`
	CreatedAt time.Time  `json:"created_at"`
	Accepted  *time.Time `json:"accepted_at"`
}

const invCols = `id,firm_id,email,role_id,branch_id,team_id,CASE WHEN state='PENDING' AND expires_at<=now() THEN 'EXPIRED' ELSE state END,expires_at,created_at,accepted_at`

func scanInv(row pgx.Row) (Invitation, error) {
	var i Invitation
	err := row.Scan(&i.ID, &i.FirmID, &i.Email, &i.RoleID, &i.BranchID, &i.TeamID, &i.State, &i.ExpiresAt, &i.CreatedAt, &i.Accepted)
	if errors.Is(err, pgx.ErrNoRows) {
		return i, apperrors.NotFound("INVITATION_NOT_FOUND", "Invitation not found.")
	}
	return i, err
}

func (m *Module) listInvitations(w http.ResponseWriter, r *http.Request) {
	firm, err := param(r, "firm_id")
	if err == nil {
		_, err = m.member(r.Context(), m.rt.Pool, firm, CapStaffManage)
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	list(r.Context(), m, w, r, `SELECT `+invCols+` FROM staff_invitations WHERE firm_id=$1 ORDER BY created_at DESC LIMIT 200`, func(rows pgx.Rows) (Invitation, error) { return scanInv(rows) }, firm)
}

type invitationInput struct {
	Email    string  `json:"email" schema:"required,max=254"`
	RoleID   ids.ID  `json:"role_id" schema:"required"`
	BranchID *ids.ID `json:"branch_id,omitempty"`
	TeamID   *ids.ID `json:"team_id,omitempty"`
}

func hashToken(raw string) string { return security.SHA256Hex([]byte("pm-invitation:" + raw)) }

func (m *Module) invite(w http.ResponseWriter, r *http.Request) {
	firm, err := param(r, "firm_id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in invitationInput
	var token, firmName, roleName string
	var inv Invitation
	m.rt.Command(w, r, "firm.staff.invite", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if m.deps.Mailer == nil || m.deps.InvitationURL == "" {
			return domainkit.Change{}, apperrors.New(http.StatusServiceUnavailable, "FEATURE_UNAVAILABLE", "Staff invitations are not configured.")
		}
		actor, err := m.member(ctx, tx, firm, CapStaffManage)
		if err != nil {
			return domainkit.Change{}, err
		}
		if err = m.stepUp(ctx); err != nil {
			return domainkit.Change{}, err
		}
		if actor.FirmState != "ACTIVE" {
			return domainkit.Change{}, apperrors.Conflict("FIRM_NOT_ACTIVE", "Staff can be invited once the firm's KYB is verified.")
		}
		email := strings.ToLower(strings.TrimSpace(in.Email))
		if !strings.Contains(email, "@") || len(email) > 254 {
			return domainkit.Change{}, apperrors.InvalidRequest("A valid email is required.")
		}
		role, err := scanRole(tx.QueryRow(ctx, `SELECT `+roleCols+` FROM firm_roles WHERE id=$1 AND firm_id=$2`, in.RoleID, firm))
		if err != nil {
			return domainkit.Change{}, err
		}
		for _, c := range role.Capabilities {
			if !actor.Has(c) {
				return domainkit.Change{}, apperrors.PermissionDenied("You cannot invite into a role with " + c + ", which your own role does not include.")
			}
		}
		if err = m.inFirm(ctx, tx, "firm_branches", firm, in.BranchID); err != nil {
			return domainkit.Change{}, err
		}
		if err = m.inFirm(ctx, tx, "firm_teams", firm, in.TeamID); err != nil {
			return domainkit.Change{}, err
		}
		var already bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM staff_memberships s JOIN domain_accounts a ON a.id=s.account_id WHERE s.firm_id=$1 AND a.email=$2 AND s.state<>'REVOKED')`, firm, email).Scan(&already); err != nil {
			return domainkit.Change{}, err
		}
		if already {
			return domainkit.Change{}, apperrors.Conflict("ALREADY_MEMBER", "That person is already a member of this firm.")
		}
		// An earlier pending invitation to the same address is replaced.
		if _, err = tx.Exec(ctx, `UPDATE staff_invitations SET state=CASE WHEN expires_at<=now() THEN 'EXPIRED' ELSE 'REVOKED' END WHERE firm_id=$1 AND email=$2 AND state='PENDING'`, firm, email); err != nil {
			return domainkit.Change{}, err
		}
		token = security.RandomToken(32)
		inv = Invitation{ID: ids.New(), FirmID: firm, Email: email, RoleID: role.ID, BranchID: in.BranchID, TeamID: in.TeamID, State: "PENDING", ExpiresAt: m.rt.Now().Add(m.deps.InvitationTTL)}
		if err = tx.QueryRow(ctx, `INSERT INTO staff_invitations(id,firm_id,email,role_id,branch_id,team_id,token_hash,expires_at,invited_by) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING created_at`,
			inv.ID, firm, email, role.ID, in.BranchID, in.TeamID, hashToken(token), inv.ExpiresAt, actor.AccountID).Scan(&inv.CreatedAt); err != nil {
			return domainkit.Change{}, err
		}
		if err = tx.QueryRow(ctx, `SELECT CASE WHEN trading_name<>'' THEN trading_name ELSE legal_name END FROM manager_firms WHERE id=$1`, firm).Scan(&firmName); err != nil {
			return domainkit.Change{}, err
		}
		roleName = role.Name
		if err = m.history(ctx, tx, firm, nil, "STAFF_INVITED", map[string]any{"invitation_id": inv.ID, "role": role.Key}); err != nil {
			return domainkit.Change{}, err
		}
		return domainkit.Change{Status: http.StatusCreated, Body: inv, Audit: &audit.Event{Action: "firm.staff_invited", TargetType: "firm", TargetID: firm, Metadata: map[string]any{"invitation_id": inv.ID, "role_id": role.ID}}}, nil
	})
	if token != "" {
		// After commit; a replayed request carries no token and sends nothing.
		link := m.deps.InvitationURL + "?invitation_id=" + inv.ID.String() + "&token=" + url.QueryEscape(token)
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if _, err := m.deps.Mailer.Send(ctx, identity.Mail{AccountID: inv.ID, Channel: "EMAIL", Destination: inv.Email, Template: TemplateStaffInvitation,
			Variables: map[string]string{"firm_name": firmName, "role_name": roleName, "accept_url": link, "expires_at": inv.ExpiresAt.UTC().Format(time.RFC3339)},
			Key:       "pm-invitation:" + inv.ID.String(), Reference: "pm-invitation:" + inv.ID.String()}); err != nil {
			m.rt.Log.Warn("invitation email not accepted; revoke and re-invite to resend", "invitation_id", inv.ID, "error", err)
		}
	}
}

func (m *Module) revokeInvitation(w http.ResponseWriter, r *http.Request) {
	firm, err := param(r, "firm_id")
	var id ids.ID
	if err == nil {
		id, err = param(r, "invitation_id")
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	m.rt.Command(w, r, "firm.staff.invitation.revoke", nil, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if _, err := m.member(ctx, tx, firm, CapStaffManage); err != nil {
			return domainkit.Change{}, err
		}
		tag, err := tx.Exec(ctx, `UPDATE staff_invitations SET state='REVOKED' WHERE id=$1 AND firm_id=$2 AND state='PENDING'`, id, firm)
		if err != nil {
			return domainkit.Change{}, err
		}
		if tag.RowsAffected() == 0 {
			return domainkit.Change{}, apperrors.Conflict("INVITATION_NOT_PENDING", "Only a pending invitation can be revoked.")
		}
		inv, err := scanInv(tx.QueryRow(ctx, `SELECT `+invCols+` FROM staff_invitations WHERE id=$1`, id))
		if err != nil {
			return domainkit.Change{}, err
		}
		return domainkit.Change{Body: inv, Audit: &audit.Event{Action: "firm.staff_invitation_revoked", TargetType: "firm", TargetID: firm, Metadata: map[string]any{"invitation_id": id}}}, nil
	})
}

// ValidInvitation reports whether token is a pending, unexpired invitation
// for email (identity uses it to allow STAFF registration).
func ValidInvitation(ctx context.Context, q querier, email, token string) (bool, error) {
	var ok bool
	err := q.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM staff_invitations WHERE token_hash=$1 AND email=$2 AND state='PENDING' AND expires_at>now())`, hashToken(token), strings.ToLower(email)).Scan(&ok)
	return ok, err
}

type acceptInput struct {
	Token string `json:"token" schema:"required"`
}

func (m *Module) acceptInvitation(w http.ResponseWriter, r *http.Request) {
	id, err := param(r, "invitation_id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in acceptInput
	m.rt.Command(w, r, "firm.staff.invitation.accept", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		actor := domainkit.ActorID(ctx)
		invalid := apperrors.New(http.StatusBadRequest, "INVALID_INVITATION", "The invitation is invalid, expired or for another email address.")
		var inv Invitation
		var hash string
		err := tx.QueryRow(ctx, `SELECT id,firm_id,email,role_id,branch_id,team_id,state,expires_at,token_hash FROM staff_invitations WHERE id=$1 FOR UPDATE`, id).
			Scan(&inv.ID, &inv.FirmID, &inv.Email, &inv.RoleID, &inv.BranchID, &inv.TeamID, &inv.State, &inv.ExpiresAt, &hash)
		if errors.Is(err, pgx.ErrNoRows) {
			return domainkit.Change{}, invalid
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		var email string
		var verified *time.Time
		if err = tx.QueryRow(ctx, `SELECT a.email,p.email_verified_at FROM domain_accounts a JOIN account_profiles p ON p.account_id=a.id WHERE a.id=$1`, actor).Scan(&email, &verified); err != nil {
			return domainkit.Change{}, err
		}
		if inv.State != "PENDING" || !m.rt.Now().Before(inv.ExpiresAt) || !security.ConstantTimeEqual(hash, hashToken(in.Token)) || email != inv.Email || verified == nil {
			return domainkit.Change{}, invalid
		}
		var firmState string
		if err = tx.QueryRow(ctx, `SELECT state FROM manager_firms WHERE id=$1`, inv.FirmID).Scan(&firmState); err != nil {
			return domainkit.Change{}, err
		}
		if firmState != "ACTIVE" {
			return domainkit.Change{}, apperrors.Conflict("FIRM_NOT_ACTIVE", "The firm is not active.")
		}
		membership := ids.New()
		if _, err = tx.Exec(ctx, `INSERT INTO staff_memberships(id,firm_id,account_id,role_id,branch_id,team_id) VALUES($1,$2,$3,$4,$5,$6)`, membership, inv.FirmID, actor, inv.RoleID, inv.BranchID, inv.TeamID); err != nil {
			if database.IsUniqueViolation(err, "") {
				return domainkit.Change{}, apperrors.Conflict("ALREADY_MEMBER", "You are already a member of this firm.")
			}
			return domainkit.Change{}, err
		}
		if _, err = tx.Exec(ctx, `UPDATE staff_invitations SET state='ACCEPTED',accepted_by=$2,accepted_at=now() WHERE id=$1`, id, actor); err != nil {
			return domainkit.Change{}, err
		}
		if err = m.history(ctx, tx, inv.FirmID, &membership, "MEMBER_JOINED", map[string]any{"invitation_id": id, "role_id": inv.RoleID}); err != nil {
			return domainkit.Change{}, err
		}
		ev, err := m.scopeEvent(ctx, inv.FirmID, membership, actor, "JOINED", 1, nil)
		if err != nil {
			return domainkit.Change{}, err
		}
		return domainkit.Change{Body: map[string]any{"membership_id": membership, "firm_id": inv.FirmID, "role_id": inv.RoleID}, Events: []events.Envelope{ev},
			Audit: &audit.Event{Action: "firm.member_joined", TargetType: "firm", TargetID: inv.FirmID, Metadata: map[string]any{"membership_id": membership}}}, nil
	})
}

// ---- members ----

// MemberView is a firm member.
type MemberView struct {
	ID            ids.ID     `json:"id"`
	AccountID     ids.ID     `json:"account_id"`
	DisplayName   string     `json:"display_name"`
	Email         string     `json:"email"`
	RoleID        ids.ID     `json:"role_id"`
	RoleKey       string     `json:"role_key"`
	BranchID      *ids.ID    `json:"branch_id"`
	TeamID        *ids.ID    `json:"team_id"`
	State         string     `json:"state"`
	IsSignatory   bool       `json:"is_signatory"`
	EffectiveFrom time.Time  `json:"effective_from"`
	EffectiveTo   *time.Time `json:"effective_to"`
	Version       int64      `json:"version"`
}

const memberCols = `s.id,s.account_id,a.display_name,a.email,s.role_id,r.key,s.branch_id,s.team_id,s.state,s.is_signatory,s.effective_from,s.effective_to,s.version`
const memberFrom = ` FROM staff_memberships s JOIN domain_accounts a ON a.id=s.account_id JOIN firm_roles r ON r.id=s.role_id `

func scanMember(row pgx.Row) (MemberView, error) {
	var v MemberView
	err := row.Scan(&v.ID, &v.AccountID, &v.DisplayName, &v.Email, &v.RoleID, &v.RoleKey, &v.BranchID, &v.TeamID, &v.State, &v.IsSignatory, &v.EffectiveFrom, &v.EffectiveTo, &v.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return v, apperrors.NotFound("MEMBER_NOT_FOUND", "Member not found.")
	}
	return v, err
}

func (m *Module) listMembers(w http.ResponseWriter, r *http.Request) {
	firm, err := param(r, "firm_id")
	if err == nil {
		_, err = m.member(r.Context(), m.rt.Pool, firm)
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	list(r.Context(), m, w, r, `SELECT `+memberCols+memberFrom+`WHERE s.firm_id=$1 AND s.state<>'REVOKED' ORDER BY s.created_at`, func(rows pgx.Rows) (MemberView, error) { return scanMember(rows) }, firm)
}

func (m *Module) listMemberships(w http.ResponseWriter, r *http.Request) {
	type view struct {
		MemberView
		FirmID        ids.ID `json:"firm_id"`
		ScopeRevision string `json:"scope_revision"`
	}
	// A grant can change or expire without a member edit. Return a change
	// indicator for this actor only, never the underlying grant identifiers.
	const scope = `,s.firm_id,encode(sha256(convert_to(jsonb_build_array(r.capabilities,
      (SELECT jsonb_agg(jsonb_build_array(g.id,g.capabilities) ORDER BY g.id)
       FROM staff_scope_grants g WHERE g.membership_id=s.id AND g.firm_id=s.firm_id AND g.state='ACTIVE'
       AND g.effective_from<=now() AND (g.effective_to IS NULL OR g.effective_to>now())))::text,'UTF8')),'hex')`
	list(r.Context(), m, w, r, `SELECT `+memberCols+scope+memberFrom+`WHERE s.account_id=$1 AND s.state<>'REVOKED' ORDER BY s.created_at`, func(rows pgx.Rows) (view, error) {
		var v view
		err := rows.Scan(&v.ID, &v.AccountID, &v.DisplayName, &v.Email, &v.RoleID, &v.RoleKey, &v.BranchID, &v.TeamID, &v.State, &v.IsSignatory, &v.EffectiveFrom, &v.EffectiveTo, &v.Version, &v.FirmID, &v.ScopeRevision)
		return v, err
	}, domainkit.ActorID(r.Context()))
}

type memberPatch struct {
	RoleID      *ids.ID    `json:"role_id,omitempty"`
	BranchID    *ids.ID    `json:"branch_id,omitempty"`
	TeamID      *ids.ID    `json:"team_id,omitempty"`
	EffectiveTo *time.Time `json:"effective_to,omitempty"`
	Version     int64      `json:"version" schema:"required"`
}

// admins counts live FIRM_ADMIN members other than except.
func admins(ctx context.Context, tx pgx.Tx, firm, except ids.ID, at time.Time) (int, error) {
	var n int
	err := tx.QueryRow(ctx, `SELECT count(*) FROM staff_memberships s JOIN firm_roles r ON r.id=s.role_id WHERE s.firm_id=$1 AND s.state='ACTIVE' AND r.key='FIRM_ADMIN' AND s.id<>$2 AND s.effective_from<=$3 AND (s.effective_to IS NULL OR s.effective_to>$3)`, firm, except, at).Scan(&n)
	return n, err
}

func (m *Module) patchMember(w http.ResponseWriter, r *http.Request) {
	firm, err := param(r, "firm_id")
	var id ids.ID
	if err == nil {
		id, err = param(r, "member_id")
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in memberPatch
	m.rt.Command(w, r, "firm.member.update", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		// Serialize changes that can remove the last administrator. Re-read
		// actor authority only after any concurrent change has committed.
		if _, err := tx.Exec(ctx, `SELECT 1 FROM manager_firms WHERE id=$1 FOR UPDATE`, firm); err != nil {
			return domainkit.Change{}, err
		}
		actor, err := m.member(ctx, tx, firm, CapStaffManage)
		if err != nil {
			return domainkit.Change{}, err
		}
		if err = m.stepUp(ctx); err != nil {
			return domainkit.Change{}, err
		}
		cur, err := scanMember(tx.QueryRow(ctx, `SELECT `+memberCols+memberFrom+`WHERE s.id=$1 AND s.firm_id=$2 AND s.state<>'REVOKED' FOR UPDATE OF s`, id, firm))
		if err != nil {
			return domainkit.Change{}, err
		}
		if cur.Version != in.Version {
			return domainkit.Change{}, apperrors.Conflict("VERSION_CONFLICT", "The membership has changed; reload and retry.")
		}
		changes := map[string]any{}
		if in.RoleID != nil && *in.RoleID != cur.RoleID {
			if cur.AccountID == actor.AccountID {
				return domainkit.Change{}, apperrors.PermissionDenied("You cannot change your own role.")
			}
			role, err := scanRole(tx.QueryRow(ctx, `SELECT `+roleCols+` FROM firm_roles WHERE id=$1 AND firm_id=$2`, *in.RoleID, firm))
			if err != nil {
				return domainkit.Change{}, err
			}
			for _, c := range role.Capabilities {
				if !actor.Has(c) {
					return domainkit.Change{}, apperrors.PermissionDenied("You cannot assign a role with " + c + ", which your own role does not include.")
				}
			}
			if cur.RoleKey == "FIRM_ADMIN" && role.Key != "FIRM_ADMIN" {
				if n, err := admins(ctx, tx, firm, id, m.rt.Now()); err != nil || n == 0 {
					if err == nil {
						err = apperrors.Conflict("LAST_ADMIN", "The firm must keep at least one administrator.")
					}
					return domainkit.Change{}, err
				}
			}
			changes["role"] = map[string]any{"from": cur.RoleKey, "to": role.Key}
			cur.RoleID, cur.RoleKey = role.ID, role.Key
		}
		if in.BranchID != nil {
			if err = m.inFirm(ctx, tx, "firm_branches", firm, in.BranchID); err != nil {
				return domainkit.Change{}, err
			}
			cur.BranchID, changes["branch_id"] = in.BranchID, *in.BranchID
		}
		if in.TeamID != nil {
			if err = m.inFirm(ctx, tx, "firm_teams", firm, in.TeamID); err != nil {
				return domainkit.Change{}, err
			}
			cur.TeamID, changes["team_id"] = in.TeamID, *in.TeamID
		}
		if in.EffectiveTo != nil {
			if cur.RoleKey == "FIRM_ADMIN" {
				if n, err := admins(ctx, tx, firm, id, *in.EffectiveTo); err != nil {
					return domainkit.Change{}, err
				} else if n == 0 {
					return domainkit.Change{}, apperrors.Conflict("LAST_ADMIN", "Assign a continuing administrator before ending this membership.")
				}
			}
			if !in.EffectiveTo.After(cur.EffectiveFrom) {
				return domainkit.Change{}, apperrors.InvalidRequest("effective_to must be after effective_from.")
			}
			cur.EffectiveTo, changes["effective_to"] = in.EffectiveTo, *in.EffectiveTo
		}
		if err = tx.QueryRow(ctx, `UPDATE staff_memberships SET role_id=$2,branch_id=$3,team_id=$4,effective_to=$5,version=version+1,updated_at=now() WHERE id=$1 RETURNING version`,
			id, cur.RoleID, cur.BranchID, cur.TeamID, cur.EffectiveTo).Scan(&cur.Version); err != nil {
			return domainkit.Change{}, err
		}
		if err = m.history(ctx, tx, firm, &id, "MEMBER_UPDATED", changes); err != nil {
			return domainkit.Change{}, err
		}
		ev, err := m.scopeEvent(ctx, firm, id, cur.AccountID, "UPDATED", cur.Version, nil)
		if err != nil {
			return domainkit.Change{}, err
		}
		return domainkit.Change{Body: cur, Events: []events.Envelope{ev}, Audit: &audit.Event{Action: "firm.member_updated", TargetType: "staff_membership", TargetID: id, Changes: changes}}, nil
	})
}

type reasonInput struct {
	Reason string `json:"reason" schema:"required,min=3,max=500"`
	// SuccessorMemberID (member removal): the live member who takes over
	// the departing member's open tasks and the keys they hold for the firm.
	// Without one, tasks return to PLANNED for reassignment and held keys
	// are listed for physical handover.
	SuccessorMemberID *ids.ID `json:"successor_member_id,omitempty"`
}

// Continuity is what a member's removal did with their work.
type Continuity struct {
	SuccessorAccountID *ids.ID  `json:"successor_account_id"`
	TasksReassigned    int      `json:"tasks_reassigned"`
	TasksReleased      int      `json:"tasks_released"`
	KeysTransferred    int      `json:"keys_transferred"`
	KeysAwaitingReturn []ids.ID `json:"keys_awaiting_return"`
}

// handOver moves the departing account's open firm tasks and held firm keys
// to the successor (or releases them for reassignment), in tx.
func handOver(ctx context.Context, tx pgx.Tx, firm, departing, actor ids.ID, successor *ids.ID) (Continuity, error) {
	out := Continuity{SuccessorAccountID: successor, KeysAwaitingReturn: []ids.ID{}}
	rows, err := tx.Query(ctx, `SELECT id,state FROM field_tasks WHERE manager_owner_type='FIRM' AND manager_owner_id=$1 AND assignee_id=$2
		AND state IN ('ASSIGNED','IN_PROGRESS','REWORK','BLOCKED','PLANNED') FOR UPDATE`, firm, departing)
	if err != nil {
		return out, err
	}
	type task struct {
		id    ids.ID
		state string
	}
	var tasks []task
	for rows.Next() {
		var t task
		if err = rows.Scan(&t.id, &t.state); err != nil {
			rows.Close()
			return out, err
		}
		tasks = append(tasks, t)
	}
	rows.Close()
	for _, t := range tasks {
		to, reason := t.state, "MEMBER_DEPARTED_REASSIGNED"
		if successor != nil {
			if t.state == "IN_PROGRESS" {
				to = "ASSIGNED" // the successor starts it again
			}
			_, err = tx.Exec(ctx, `UPDATE field_tasks SET assignee_id=$2,state=$3,version=version+1,updated_at=now() WHERE id=$1`, t.id, *successor, to)
			out.TasksReassigned++
		} else {
			to, reason = "PLANNED", "MEMBER_DEPARTED_UNASSIGNED"
			_, err = tx.Exec(ctx, `UPDATE field_tasks SET assignee_id=NULL,state='PLANNED',version=version+1,updated_at=now() WHERE id=$1`, t.id)
			out.TasksReleased++
		}
		if err != nil {
			return out, err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO field_task_history(id,task_id,from_state,to_state,reason,actor_id,source) VALUES($1,$2,$3,$4,$5,$6,'SYSTEM')`, ids.New(), t.id, t.state, to, reason, actor); err != nil {
			return out, err
		}
	}
	krows, err := tx.Query(ctx, `SELECT k.id FROM key_references k WHERE k.custodian_id=$2 AND k.state='IN_CUSTODY'
		AND (EXISTS(SELECT 1 FROM owner_mandates o WHERE k.mandate_source='OWNER' AND o.id=k.mandate_id AND o.firm_id=$1)
		  OR EXISTS(SELECT 1 FROM mandates b WHERE k.mandate_source='BUSINESS' AND b.id=k.mandate_id AND b.firm_id=$1)) FOR UPDATE OF k`, firm, departing)
	if err != nil {
		return out, err
	}
	var keys []ids.ID
	for krows.Next() {
		var id ids.ID
		if err = krows.Scan(&id); err != nil {
			krows.Close()
			return out, err
		}
		keys = append(keys, id)
	}
	krows.Close()
	for _, k := range keys {
		if successor == nil {
			out.KeysAwaitingReturn = append(out.KeysAwaitingReturn, k)
			continue
		}
		if _, err = tx.Exec(ctx, `UPDATE key_references SET custodian_id=$2,version=version+1,updated_at=now() WHERE id=$1`, k, *successor); err != nil {
			return out, err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO key_custody_events(id,key_id,kind,from_account,to_account,note,actor_id) VALUES($1,$2,'TRANSFERRED',$3,$4,'Member departed: custody handed to the successor',$5)`,
			ids.New(), k, departing, *successor, actor); err != nil {
			return out, err
		}
		out.KeysTransferred++
	}
	return out, nil
}

func (m *Module) revokeMember(w http.ResponseWriter, r *http.Request) {
	firm, err := param(r, "firm_id")
	var id ids.ID
	if err == nil {
		id, err = param(r, "member_id")
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in reasonInput
	m.rt.Command(w, r, "firm.member.revoke", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		// Serialize changes that can remove the last administrator. Re-read
		// actor authority only after any concurrent change has committed.
		if _, err := tx.Exec(ctx, `SELECT 1 FROM manager_firms WHERE id=$1 FOR UPDATE`, firm); err != nil {
			return domainkit.Change{}, err
		}
		actor, err := m.member(ctx, tx, firm, CapStaffManage)
		if err != nil {
			return domainkit.Change{}, err
		}
		in.Reason = strings.TrimSpace(in.Reason)
		if len(in.Reason) < 3 || len(in.Reason) > 500 {
			return domainkit.Change{}, apperrors.InvalidRequest("A reason of 3-500 characters is required.")
		}
		cur, err := scanMember(tx.QueryRow(ctx, `SELECT `+memberCols+memberFrom+`WHERE s.id=$1 AND s.firm_id=$2 AND s.state<>'REVOKED' FOR UPDATE OF s`, id, firm))
		if err != nil {
			return domainkit.Change{}, err
		}
		if cur.RoleKey == "FIRM_ADMIN" {
			if n, err := admins(ctx, tx, firm, id, m.rt.Now()); err != nil || n == 0 {
				if err == nil {
					err = apperrors.Conflict("LAST_ADMIN", "The firm must keep at least one administrator.")
				}
				return domainkit.Change{}, err
			}
		}
		var successor *ids.ID
		if in.SuccessorMemberID != nil {
			if *in.SuccessorMemberID == id {
				return domainkit.Change{}, apperrors.InvalidRequest("The successor must be another member.")
			}
			next, err := scanMember(tx.QueryRow(ctx, `SELECT `+memberCols+memberFrom+`WHERE s.id=$1 AND s.firm_id=$2 AND s.state='ACTIVE' AND s.effective_from<=$3 AND (s.effective_to IS NULL OR s.effective_to>$3) FOR UPDATE OF s`, *in.SuccessorMemberID, firm, m.rt.Now()))
			if err != nil {
				return domainkit.Change{}, apperrors.Unprocessable("SUCCESSOR_NOT_LIVE", "The successor must be a live member of the firm.")
			}
			successor = &next.AccountID
		}
		if err = tx.QueryRow(ctx, `UPDATE staff_memberships SET state='REVOKED',revoked_at=now(),revoked_by=$2,version=version+1,updated_at=now() WHERE id=$1 RETURNING version`, id, actor.AccountID).Scan(&cur.Version); err != nil {
			return domainkit.Change{}, err
		}
		continuity, err := handOver(ctx, tx, firm, cur.AccountID, actor.AccountID, successor)
		if err != nil {
			return domainkit.Change{}, err
		}
		cur.State = "REVOKED"
		if _, err = tx.Exec(ctx, `UPDATE staff_scope_grants SET state='REVOKED',revoked_by=$2,revoked_at=now() WHERE membership_id=$1 AND state='ACTIVE'`, id, actor.AccountID); err != nil {
			return domainkit.Change{}, err
		}
		if _, err = tx.Exec(ctx, `UPDATE staff_shifts SET state='CANCELLED' WHERE membership_id=$1 AND state='SCHEDULED' AND starts_at>now()`, id); err != nil {
			return domainkit.Change{}, err
		}
		if err = m.history(ctx, tx, firm, &id, "MEMBER_REVOKED", map[string]any{"reason": in.Reason, "continuity": continuity}); err != nil {
			return domainkit.Change{}, err
		}
		ev, err := m.scopeEvent(ctx, firm, id, cur.AccountID, "REVOKED", cur.Version, nil)
		if err != nil {
			return domainkit.Change{}, err
		}
		return domainkit.Change{Body: map[string]any{"member": cur, "continuity": continuity}, Events: []events.Envelope{ev}, Audit: &audit.Event{Action: "firm.member_revoked", TargetType: "staff_membership", TargetID: id, Metadata: map[string]any{"reason": in.Reason}}}, nil
	})
}
