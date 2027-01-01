package identity

import (
	"context"
	"errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/api"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// Me is the signed-in account.
type Me struct {
	ID              ids.ID     `json:"id"`
	Email           string     `json:"email"`
	DisplayName     string     `json:"display_name"`
	Roles           []string   `json:"roles"`
	Status          string     `json:"status"`
	AccountType     string     `json:"account_type"`
	OnboardingState string     `json:"onboarding_state"`
	EmailVerifiedAt *time.Time `json:"email_verified_at"`
	Phone           *string    `json:"phone"`
	PhoneVerifiedAt *time.Time `json:"phone_verified_at"`
	Locale          string     `json:"locale"`
	Timezone        string     `json:"timezone"`
	Version         int64      `json:"version"`
}

func (m *Module) loadMe(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, id ids.ID) (Me, error) {
	var me Me
	err := q.QueryRow(ctx, `SELECT a.id,a.email,a.display_name,a.roles,a.status,p.account_type,p.onboarding_state,p.email_verified_at,a.phone,a.phone_verified_at,p.locale,p.timezone,p.version
		FROM domain_accounts a JOIN account_profiles p ON p.account_id=a.id WHERE a.id=$1`, id).
		Scan(&me.ID, &me.Email, &me.DisplayName, &me.Roles, &me.Status, &me.AccountType, &me.OnboardingState, &me.EmailVerifiedAt, &me.Phone, &me.PhoneVerifiedAt, &me.Locale, &me.Timezone, &me.Version)
	return me, err
}

func (m *Module) me(w http.ResponseWriter, r *http.Request) {
	me, err := m.loadMe(r.Context(), m.rt.Pool, domainkit.ActorID(r.Context()))
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, me)
}

type meInput struct {
	DisplayName *string `json:"display_name,omitempty" schema:"min=2,max=120"`
	Locale      *string `json:"locale,omitempty" schema:"pattern=^[a-z]{2}(-[A-Z]{2})?$"`
	Timezone    *string `json:"timezone,omitempty" schema:"max=64"`
	Version     int64   `json:"version" schema:"required"`
}

func (m *Module) updateMe(w http.ResponseWriter, r *http.Request) {
	var in meInput
	m.rt.Command(w, r, "account.update", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		id := domainkit.ActorID(ctx)
		me, err := m.loadMe(ctx, tx, id)
		if err != nil {
			return domainkit.Change{}, err
		}
		if in.Version != me.Version {
			return domainkit.Change{}, apperrors.Conflict("VERSION_CONFLICT", "The account has changed; reload and retry.")
		}
		changes := map[string]any{}
		if in.DisplayName != nil {
			n := strings.TrimSpace(*in.DisplayName)
			if len(n) < 2 || len(n) > 120 {
				return domainkit.Change{}, apperrors.InvalidRequest("display_name must be 2-120 characters.")
			}
			if _, err = tx.Exec(ctx, `UPDATE domain_accounts SET display_name=$2,version=version+1,updated_at=now() WHERE id=$1`, id, n); err != nil {
				return domainkit.Change{}, err
			}
			changes["display_name"] = n
		}
		if in.Locale != nil {
			changes["locale"] = *in.Locale
		}
		if in.Timezone != nil {
			if _, err := time.LoadLocation(*in.Timezone); err != nil || *in.Timezone == "" || *in.Timezone == "Local" {
				return domainkit.Change{}, apperrors.InvalidRequest("timezone must be an IANA zone such as Africa/Lagos.")
			}
			changes["timezone"] = *in.Timezone
		}
		tag, err := tx.Exec(ctx, `UPDATE account_profiles SET locale=coalesce($2,locale),timezone=coalesce($3,timezone),version=version+1,updated_at=now() WHERE account_id=$1 AND version=$4`, id, in.Locale, in.Timezone, in.Version)
		if err != nil {
			return domainkit.Change{}, apperrors.InvalidRequest("locale must look like en or en-NG.")
		}
		// A concurrent edit can commit between loadMe and the update.
		// Return a conflict so this transaction also rolls back its display name.
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, apperrors.Conflict("VERSION_CONFLICT", "The account has changed; reload and retry.")
		}
		if me, err = m.loadMe(ctx, tx, id); err != nil {
			return domainkit.Change{}, err
		}
		return domainkit.Change{Body: me, Audit: &audit.Event{Action: "account.updated", TargetType: "account", TargetID: id, Changes: changes}}, nil
	})
}

// SecurityEvent is one entry of the account's security log.
type SecurityEvent struct {
	ID        ids.ID         `json:"id"`
	Kind      string         `json:"kind"`
	SessionID *ids.ID        `json:"session_id"`
	DeviceID  *ids.ID        `json:"device_id"`
	Metadata  map[string]any `json:"metadata"`
	CreatedAt time.Time      `json:"created_at"`
}

func (m *Module) listSecurityEvents(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, at, last, err := api.BeforePage(q, 200)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	if !q.Has("limit") {
		limit = 50
	}
	if q.Has("before") {
		stamp, e := time.Parse(time.RFC3339Nano, q.Get("before"))
		if e != nil || len(q["before"]) != 1 || last != nil {
			domainkit.Fail(w, r, apperrors.InvalidRequest("Specify either before as an RFC 3339 timestamp or cursor."))
			return
		}
		at = &stamp
	}
	rows, err := m.rt.Pool.Query(r.Context(), `SELECT id,kind,session_id,device_id,metadata,created_at FROM security_events WHERE account_id=$1
 AND ($2::timestamptz IS NULL OR created_at<$2 OR (created_at=$2 AND id<$3::uuid)) ORDER BY created_at DESC,id DESC LIMIT $4`, domainkit.ActorID(r.Context()), at, last, limit+1)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []SecurityEvent{}
	var next *string
	for rows.Next() {
		if len(out) == limit {
			item := out[len(out)-1]
			next = api.BeforeCursor(item.CreatedAt, item.ID)
			break
		}
		var e SecurityEvent
		if err = rows.Scan(&e.ID, &e.Kind, &e.SessionID, &e.DeviceID, &e.Metadata, &e.CreatedAt); err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		out = append(out, e)
	}
	if err = rows.Err(); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	page := map[string]any{"items": out, "next_cursor": next}
	if len(out) == limit {
		page["next_before"] = out[len(out)-1].CreatedAt.Format(time.RFC3339Nano)
	}
	domainkit.Data(w, http.StatusOK, page)
}

type statusInput struct {
	Status string `json:"status" schema:"required,enum=ACTIVE|SUSPENDED"`
	Reason string `json:"reason" schema:"required,min=5"`
}

func (m *Module) internalAccountStatus(w http.ResponseWriter, r *http.Request) {
	id, err := ids.ParseV7(chi.URLParam(r, "id"))
	if err != nil {
		domainkit.Fail(w, r, apperrors.InvalidRequest("A canonical identifier is required."))
		return
	}
	var in statusInput
	m.rt.Command(w, r, "accounts.status", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if _, err := domainkit.RequireCaller(ctx, platform.BusinessOperationsService, platform.AdminService); err != nil {
			return domainkit.Change{}, err
		}
		if len(strings.TrimSpace(in.Reason)) < 5 {
			return domainkit.Change{}, apperrors.InvalidRequest("A reason is required.")
		}
		var current string
		if err := tx.QueryRow(ctx, `SELECT status FROM domain_accounts WHERE id=$1 FOR UPDATE`, id).Scan(&current); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return domainkit.Change{}, apperrors.NotFound("ACCOUNT_NOT_FOUND", "Account not found.")
			}
			return domainkit.Change{}, err
		}
		if current != "ACTIVE" && current != "SUSPENDED" {
			// An unverified or closing account cannot be activated or suspended here.
			return domainkit.Change{}, apperrors.Conflict("ACCOUNT_STATUS_NOT_CHANGEABLE", "The account is "+current+"; its status cannot be changed by this operation.")
		}
		if err := m.rt.Accounts.SetStatus(ctx, tx, id, in.Status); err != nil {
			return domainkit.Change{}, err
		}
		return domainkit.Change{Body: map[string]any{"account_id": id, "status": in.Status}, Audit: &audit.Event{Action: "account.status_changed", TargetType: "account", TargetID: id, Changes: map[string]any{"status": in.Status}, Metadata: map[string]any{"reason": in.Reason}}}, nil
	})
}
