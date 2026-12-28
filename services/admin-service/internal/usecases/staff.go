package usecases

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/admin-service/internal/catalogue"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// Staff administration. Nobody changes their own account, so the person who
// manages staff always remains; nobody gives or takes a power they lack.

// Staff is one member of staff.
type Staff struct {
	ID           ids.ID    `json:"id"`
	Email        string    `json:"email"`
	DisplayName  string    `json:"display_name"`
	Roles        []string  `json:"roles"`
	Status       string    `json:"status"`
	SecondFactor bool      `json:"second_factor"`
	Sessions     int       `json:"open_sessions"`
	CreatedAt    time.Time `json:"created_at"`
	Permissions  []string  `json:"permissions,omitempty"`
}

const staffSelect = `SELECT a.id,a.email,a.display_name,a.roles,a.status,EXISTS(SELECT 1 FROM admin_mfa m WHERE m.account_id=a.id AND m.confirmed_at IS NOT NULL),
	(SELECT count(*) FROM auth_sessions x WHERE x.account_id=a.id AND x.revoked_at IS NULL AND x.expires_at>now()),a.created_at FROM domain_accounts a `

func scanStaff(row pgx.CollectableRow) (x Staff, err error) {
	return x, row.Scan(&x.ID, &x.Email, &x.DisplayName, &x.Roles, &x.Status, &x.SecondFactor, &x.Sessions, &x.CreatedAt)
}

func (s *svc) listRoles(w http.ResponseWriter, _ *http.Request) {
	domainkit.Data(w, http.StatusOK, map[string]any{"roles": catalogue.Roles, "permissions": catalogue.Permissions})
}

func (s *svc) listStaff(w http.ResponseWriter, r *http.Request) {
	var after *ids.ID
	if raw := r.URL.Query().Get("cursor"); raw != "" {
		id, err := ids.Parse(raw)
		if err != nil {
			domainkit.Fail(w, r, apperrors.InvalidRequest("Use the next cursor of this list."))
			return
		}
		after = &id
	}
	rows, err := s.rt.Pool.Query(r.Context(), staffSelect+`WHERE ($1::uuid IS NULL OR a.id<$1) AND ($2='' OR a.status=$2) AND ($3='' OR $3=ANY(a.roles)) ORDER BY a.id DESC LIMIT 101`, after, r.URL.Query().Get("status"), r.URL.Query().Get("role"))
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	items, err := pgx.CollectRows(rows, scanStaff)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	next := ""
	if len(items) == 101 {
		items, next = items[:100], items[99].ID.String()
	}
	private(w, map[string]any{"items": append([]Staff{}, items...), "next_cursor": next})
}

func (s *svc) staff(ctx context.Context, q database.Querier, id ids.ID) (Staff, error) {
	rows, err := q.Query(ctx, staffSelect+`WHERE a.id=$1`, id)
	if err != nil {
		return Staff{}, err
	}
	x, err := pgx.CollectExactlyOneRow(rows, scanStaff)
	if errors.Is(err, pgx.ErrNoRows) {
		return x, apperrors.NotFound("ACCOUNT_NOT_FOUND", "Account not found.")
	}
	if err != nil {
		return x, err
	}
	x.Permissions, err = s.permissionsOf(ctx, q, id, x.Roles)
	return x, err
}

func (s *svc) getStaff(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	x, err := s.staff(r.Context(), s.rt.Pool, id)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	type decision struct {
		Permission string     `json:"permission"`
		Effect     string     `json:"effect"`
		Reason     string     `json:"reason"`
		DecidedBy  ids.ID     `json:"decided_by"`
		DecidedAt  time.Time  `json:"decided_at"`
		ExpiresAt  *time.Time `json:"expires_at"`
	}
	rows, err := s.rt.Pool.Query(r.Context(), `SELECT permission,effect,reason,decided_by,decided_at,expires_at FROM staff_permissions WHERE account_id=$1 ORDER BY id DESC LIMIT 100`, id)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	history, err := pgx.CollectRows(rows, pgx.RowToStructByPos[decision])
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	private(w, map[string]any{"staff": x, "permission_history": append([]decision{}, history...)})
}

// powers are what a set of roles gives beyond the governance roles.
func powers(roles []string) (out []string) {
	for _, role := range roles {
		if !slices.Contains(grantableRoles, role) {
			out = append(out, catalogue.Roles[role]...)
		}
	}
	return out
}

func lacks(have, need []string) bool {
	return slices.ContainsFunc(need, func(p string) bool { return !slices.Contains(have, p) })
}

// changeStaff serialises changes to staff and checks the acting person again
// inside the change, so two people cannot remove each other at once.
func (s *svc) changeStaff(ctx context.Context, tx pgx.Tx, id ids.ID) (me []string, x Staff, err error) {
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('admin-staff'))`); err != nil {
		return nil, x, err
	}
	var roles []string
	var status string
	if err = tx.QueryRow(ctx, `SELECT roles,status FROM domain_accounts WHERE id=$1`, domainkit.ActorID(ctx)).Scan(&roles, &status); err != nil {
		return nil, x, err
	}
	if me, err = s.permissionsOf(ctx, tx, domainkit.ActorID(ctx), roles); err != nil {
		return nil, x, err
	}
	if status != "ACTIVE" || !slices.Contains(me, "staff.manage") {
		return nil, x, apperrors.PermissionDenied("You no longer manage staff.")
	}
	x, err = s.staff(ctx, tx, id)
	return me, x, err
}

type staffReason struct {
	Reason string `json:"reason"`
}

// staffCommand runs one change of another member of staff after a fresh
// second factor.
func (s *svc) staffCommand(w http.ResponseWriter, r *http.Request, scope string, in any, reason *string, check func() error, change func(ctx context.Context, tx pgx.Tx, me []string, x Staff) (string, map[string]any, error)) {
	id, err := pathID(r, "id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	pre := func(ctx context.Context) error {
		if check != nil {
			if err := check(); err != nil {
				return err
			}
		}
		if n := len(strings.TrimSpace(*reason)); n < 5 || n > 1000 {
			return apperrors.InvalidRequest("A reason is required.")
		}
		if id == domainkit.ActorID(ctx) {
			return apperrors.PermissionDenied("Nobody changes their own staff account.")
		}
		return s.stepUp(ctx, r)
	}
	s.rt.CommandWithPre(w, r, scope, in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		me, x, err := s.changeStaff(ctx, tx, id)
		if err != nil {
			return domainkit.Change{}, err
		}
		action, changes, err := change(ctx, tx, me, x)
		if err != nil {
			return domainkit.Change{}, err
		}
		if x, err = s.staff(ctx, tx, id); err != nil {
			return domainkit.Change{}, err
		}
		return domainkit.Change{Body: x, Audit: &audit.Event{Action: action, TargetType: "account", TargetID: id, Changes: changes, Metadata: map[string]any{"reason": *reason}}}, nil
	})
}

func beyond() error {
	return apperrors.PermissionDenied("You cannot give, take or restore a permission that you do not have.")
}

func (s *svc) staffStatus(status string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in staffReason
		s.staffCommand(w, r, "staff.status:"+status, &in, &in.Reason, nil, func(ctx context.Context, tx pgx.Tx, me []string, x Staff) (string, map[string]any, error) {
			// Stopping somebody is always possible; bringing powers back is not.
			if status == "ACTIVE" && lacks(me, x.Permissions) {
				return "", nil, beyond()
			}
			if x.Status == status {
				return "", nil, apperrors.Conflict("STAFF_STATUS_UNCHANGED", "The account already has this status.")
			}
			return "staff.status_changed", map[string]any{"from": x.Status, "to": status}, s.rt.Accounts.SetStatus(ctx, tx, x.ID, status)
		})
	}
}

func (s *svc) staffSignOut(w http.ResponseWriter, r *http.Request) {
	var in staffReason
	s.staffCommand(w, r, "staff.sign_out", &in, &in.Reason, nil, func(ctx context.Context, tx pgx.Tx, _ []string, x Staff) (string, map[string]any, error) {
		tag, err := tx.Exec(ctx, `UPDATE auth_sessions SET revoked_at=now(),revoke_reason='SIGNED_OUT_BY_ADMINISTRATION' WHERE account_id=$1 AND revoked_at IS NULL`, x.ID)
		return "staff.signed_out", map[string]any{"sessions": tag.RowsAffected()}, err
	})
}

// resetFactor removes a second factor that was lost. The person signs in
// again and enrols a new one before any action that needs it.
func (s *svc) resetFactor(w http.ResponseWriter, r *http.Request) {
	var in staffReason
	s.staffCommand(w, r, "staff.reset_factor", &in, &in.Reason, nil, func(ctx context.Context, tx pgx.Tx, me []string, x Staff) (string, map[string]any, error) {
		if lacks(me, x.Permissions) {
			return "", nil, beyond()
		}
		tag, err := tx.Exec(ctx, `DELETE FROM admin_mfa WHERE account_id=$1`, x.ID)
		if err == nil && tag.RowsAffected() == 0 {
			err = apperrors.Conflict("MFA_NOT_ENROLLED", "This person has no second factor.")
		}
		if err == nil {
			_, err = tx.Exec(ctx, `UPDATE auth_sessions SET revoked_at=now(),revoke_reason='SECOND_FACTOR_RESET' WHERE account_id=$1 AND revoked_at IS NULL`, x.ID)
		}
		return "staff.second_factor_reset", nil, err
	})
}

type permissionInput struct {
	Permission string     `json:"permission"`
	Effect     string     `json:"effect"`
	Reason     string     `json:"reason"`
	ExpiresAt  *time.Time `json:"expires_at"`
}

func (s *svc) setPermission(w http.ResponseWriter, r *http.Request) {
	var in permissionInput
	check := func() error {
		if !slices.Contains(catalogue.Permissions, in.Permission) || !slices.Contains([]string{"ALLOW", "DENY", "CLEAR"}, in.Effect) {
			return apperrors.InvalidRequest("Name an existing permission and ALLOW, DENY or CLEAR.")
		}
		if in.ExpiresAt != nil && !in.ExpiresAt.After(s.rt.Now()) {
			return apperrors.InvalidRequest("expires_at must be in the future.")
		}
		return nil
	}
	s.staffCommand(w, r, "staff.permission", &in, &in.Reason, check, func(ctx context.Context, tx pgx.Tx, me []string, x Staff) (string, map[string]any, error) {
		if !slices.Contains(me, in.Permission) {
			return "", nil, beyond()
		}
		_, err := tx.Exec(ctx, `INSERT INTO staff_permissions(id,account_id,permission,effect,reason,decided_by,decided_at,expires_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, ids.New(), x.ID, in.Permission, in.Effect, in.Reason, domainkit.ActorID(ctx), s.rt.Now(), in.ExpiresAt)
		return "staff.permission_set", map[string]any{"permission": in.Permission, "effect": in.Effect, "expires_at": in.ExpiresAt}, err
	})
}

// grantRoles replaces the roles of another member of staff.
func (s *svc) grantRoles(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in rolesInput
	pre := func(ctx context.Context) error {
		for _, role := range in.Roles {
			if _, known := catalogue.Roles[role]; !known {
				return apperrors.InvalidRequest("One of the roles does not exist.")
			}
		}
		if len(strings.TrimSpace(in.Reason)) < 5 {
			return apperrors.InvalidRequest("A reason is required.")
		}
		if id == domainkit.ActorID(ctx) {
			return apperrors.PermissionDenied("Nobody changes their own roles.")
		}
		return s.stepUp(ctx, r)
	}
	s.rt.CommandWithPre(w, r, "account.roles", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		me, x, err := s.changeStaff(ctx, tx, id)
		if err != nil {
			return domainkit.Change{}, err
		}
		roles := slices.Compact(slices.Sorted(slices.Values(in.Roles)))
		if roles == nil {
			roles = []string{}
		}
		var changed []string
		for role := range catalogue.Roles {
			if slices.Contains(roles, role) != slices.Contains(x.Roles, role) {
				changed = append(changed, role)
			}
		}
		if lacks(me, powers(changed)) {
			return domainkit.Change{}, beyond()
		}
		if err := s.rt.Accounts.GrantRoles(ctx, tx, id, roles); err != nil {
			return domainkit.Change{}, err
		}
		return domainkit.Change{Body: map[string]any{"account_id": id, "roles": roles}, Audit: &audit.Event{Action: "account.roles_granted", TargetType: "account", TargetID: id, Changes: map[string]any{"roles": roles, "before": x.Roles}, Metadata: map[string]any{"reason": in.Reason}}}, nil
	})
}
