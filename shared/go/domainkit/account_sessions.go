package domainkit

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/sessions"
)

// SignedInDevice is one place where the account is signed in now.
type SignedInDevice struct {
	ID              ids.ID    `json:"id"`
	CreatedAt       time.Time `json:"created_at"`
	ExpiresAt       time.Time `json:"expires_at"`
	LastRefreshedAt time.Time `json:"last_refreshed_at"`
	UserAgent       string    `json:"user_agent"`
	Current         bool      `json:"current"`
}

func (a *Accounts) listSessions(w http.ResponseWriter, r *http.Request) {
	ctx, current := r.Context(), actorSession(r.Context())
	rows, err := a.rt.Pool.Query(ctx, `SELECT id,created_at,expires_at,last_refreshed_at,coalesce(user_agent,''),id IS NOT DISTINCT FROM $3 FROM auth_sessions
 WHERE account_id=$1 AND revoked_at IS NULL AND expires_at>$2 ORDER BY 6 DESC,last_refreshed_at DESC,id DESC LIMIT 50`, ActorID(ctx), a.rt.Now(), current)
	var found []SignedInDevice
	if err == nil {
		found, err = pgx.CollectRows(rows, pgx.RowToStructByPos[SignedInDevice])
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if found == nil {
		found = []SignedInDevice{}
	}
	w.Header().Set("Cache-Control", "private, no-store")
	httpx.WriteData(w, http.StatusOK, map[string]any{"items": found})
}

// endSession signs one device out. A session that ended already stays ended;
// one of somebody else does not exist for the caller.
func (a *Accounts) endSession(ctx context.Context, account, session ids.ID, reason string) error {
	return database.WithTx(ctx, a.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		var ended *time.Time
		err := tx.QueryRow(ctx, `SELECT revoked_at FROM auth_sessions WHERE id=$1 AND account_id=$2 FOR UPDATE`, session, account).Scan(&ended)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperrors.NotFound("SESSION_NOT_FOUND", "The session was not found.")
		}
		if err != nil || ended != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `UPDATE auth_sessions SET revoked_at=$2,revoke_reason=$3 WHERE id=$1`, session, a.rt.Now(), reason); err != nil {
			return err
		}
		return a.rt.Commit(ctx, tx, Change{Audit: &audit.Event{Action: "account.session_ended", TargetType: "session", TargetID: session}})
	})
}

func (a *Accounts) revokeSession(w http.ResponseWriter, r *http.Request) {
	id, err := ids.ParseV7(chi.URLParam(r, "id"))
	if err != nil {
		err = apperrors.InvalidRequest("A valid session identifier is required.")
	} else {
		err = a.endSession(r.Context(), ActorID(r.Context()), id, "USER_REVOKED")
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// logout signs out the device that asks, and no other.
func (a *Accounts) logout(w http.ResponseWriter, r *http.Request) {
	session := actorSession(r.Context())
	err := error(apperrors.AuthenticationRequired())
	if !session.IsZero() {
		err = a.endSession(r.Context(), ActorID(r.Context()), session, sessions.ReasonLogout)
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *Accounts) logoutAll(w http.ResponseWriter, r *http.Request) {
	err := database.WithTx(r.Context(), a.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		account := ActorID(ctx)
		tag, err := tx.Exec(ctx, `UPDATE auth_sessions SET revoked_at=$2,revoke_reason=$3 WHERE account_id=$1 AND revoked_at IS NULL`, account, a.rt.Now(), sessions.ReasonLogoutAll)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		return a.rt.Commit(ctx, tx, Change{Audit: &audit.Event{Action: "account.all_sessions_ended", TargetType: "account", TargetID: account}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// versions change with every update of an app, which makes no new device.
var versions = regexp.MustCompile(`[0-9][0-9._]*`)

// newDevice says that an account with a history signs in from a kind of device
// that it never used. The first sign-in of an account is not news.
func (a *Accounts) newDevice(ctx context.Context, account ids.ID, agent string) (bool, error) {
	rows, err := a.rt.Pool.Query(ctx, `SELECT DISTINCT coalesce(user_agent,'') FROM auth_sessions WHERE account_id=$1`, account)
	if err != nil {
		return false, err
	}
	known, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return false, err
	}
	for _, k := range known {
		if versions.ReplaceAllString(k, "") == versions.ReplaceAllString(agent, "") {
			return false, nil
		}
	}
	return len(known) > 0, nil
}

// tellOfNewDevice writes to the account's own address. Losing the message does
// not lose the sign-in: the device stands in the list of sessions all the same.
func (a *Accounts) tellOfNewDevice(ctx context.Context, account, session ids.ID) {
	var email string
	if err := a.rt.Pool.QueryRow(ctx, `SELECT email FROM domain_accounts WHERE id=$1`, account).Scan(&email); err != nil {
		a.rt.Log.Warn("new device not announced", "error", err)
		return
	}
	a.deliver(CodeMessage{Account: account, Channel: "EMAIL", Destination: email, Template: "account.security_alert",
		Variables: map[string]string{"event": "Your account was used to sign in on a new device. If this was not you, sign out of all devices in your security settings."}, Key: "new-device-" + session.String()})
}
