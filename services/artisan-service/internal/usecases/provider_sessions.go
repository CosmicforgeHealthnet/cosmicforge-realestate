package usecases

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/sessions"
)

const providerStepUpTTL = 10 * time.Minute

func (s *svc) requestProviderStepUp(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	assertion, _ := serviceauth.PrincipalFrom(ctx)
	session := assertion.Delegation.ActorSessionID
	account, _ := domainkit.AccountFrom(ctx)
	if session.IsZero() {
		domainkit.Fail(w, r, apperrors.AuthenticationRequired())
		return
	}
	if s.mail == nil {
		domainkit.Fail(w, r, apperrors.Unavailable("Email step-up is unavailable."))
		return
	}
	now := s.rt.Now()
	challenge := ids.New()
	err := database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('provider-step-up:' || $1,0))`, account.ID.String()); err != nil {
			return err
		}
		var count int
		var latest *time.Time
		if err := tx.QueryRow(ctx, `SELECT count(*),max(created_at) FROM provider_email_challenges
			WHERE purpose='STEP_UP' AND recipient_id=$1 AND created_at>$2`, account.ID, now.Add(-15*time.Minute)).Scan(&count, &latest); err != nil {
			return err
		}
		if count >= 3 || latest != nil && now.Sub(*latest) < resendDelay {
			return apperrors.New(http.StatusTooManyRequests, "STEP_UP_CODE_LIMIT", "Wait before requesting another verification code.").WithRetryAfter(int(resendDelay.Seconds()))
		}
		if _, err := tx.Exec(ctx, `UPDATE provider_email_challenges SET inactive_at=$2 WHERE purpose='STEP_UP' AND bound_session_id=$1 AND inactive_at IS NULL`, session, now); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO provider_email_challenges(id,email,recipient_id,code_digest,created_at,expires_at,next_delivery_at,purpose,bound_session_id)
			VALUES($1,$2,$3,$4,$5,$6,$5,'STEP_UP',$7)`, challenge, account.Email, account.ID, s.emailCodeDigest(challenge, s.emailCode(challenge)), now, now.Add(emailCodeTTL), session)
		return err
	})
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusAccepted, map[string]any{"challenge_id": challenge, "resend_after_seconds": int(resendDelay.Seconds())})
}

func (s *svc) verifyProviderStepUp(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	assertion, _ := serviceauth.PrincipalFrom(ctx)
	session := assertion.Delegation.ActorSessionID
	if session.IsZero() {
		domainkit.Fail(w, r, apperrors.AuthenticationRequired())
		return
	}
	if s.mail == nil {
		domainkit.Fail(w, r, apperrors.Unavailable("Email step-up is unavailable."))
		return
	}
	var in struct {
		Challenge ids.ID `json:"challenge_id"`
		Code      string `json:"code"`
	}
	if err := httpx.DecodeJSON(w, r, &in, 4096); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	now := s.rt.Now()
	account := domainkit.ActorID(ctx)
	var invalid bool
	err := database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		var digest string
		var attempts int
		err := tx.QueryRow(ctx, `SELECT code_digest,attempts FROM provider_email_challenges WHERE purpose='STEP_UP'
			AND id=$1 AND bound_session_id=$2 AND recipient_id=$3 AND inactive_at IS NULL AND expires_at>$4 FOR UPDATE`, in.Challenge, session, account, now).Scan(&digest, &attempts)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && attempts >= maxOTPTries {
			return invalidEmailCode
		}
		if err != nil {
			return err
		}
		code := strings.TrimSpace(in.Code)
		if len(code) != 6 || !security.ConstantTimeEqual(s.emailCodeDigest(in.Challenge, code), digest) {
			invalid = true
			_, err := tx.Exec(ctx, `UPDATE provider_email_challenges SET attempts=attempts+1 WHERE id=$1`, in.Challenge)
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE auth_sessions SET provider_step_up_at=$3 WHERE id=$1 AND account_id=$2 AND revoked_at IS NULL AND expires_at>$3`, session, account, now)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return invalidEmailCode
		}
		if _, err := tx.Exec(ctx, `UPDATE provider_email_challenges SET inactive_at=$2 WHERE id=$1`, in.Challenge, now); err != nil {
			return err
		}
		return s.rt.Commit(ctx, tx, domainkit.Change{Audit: &audit.Event{Action: "provider.session.step_up_verified", TargetType: "session", TargetID: session}})
	})
	if err == nil && invalid {
		err = invalidEmailCode
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"session_id": session, "step_up_expires_at": now.Add(providerStepUpTTL)})
}

func (s *svc) requireActiveProviderSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assertion, _ := serviceauth.PrincipalFrom(r.Context())
		session := assertion.Delegation.ActorSessionID
		if session.IsZero() {
			// Legacy signed gateway delegation has no end-user bearer. Edge
			// user requests must carry a gateway-verified session claim.
			if r.Header.Get("Authorization") != "" {
				domainkit.Fail(w, r, apperrors.InvalidToken())
				return
			}
			next.ServeHTTP(w, r)
			return
		}
		var active bool
		err := s.rt.Pool.QueryRow(r.Context(), `SELECT EXISTS (SELECT 1 FROM auth_sessions
			WHERE id=$1 AND account_id=$2 AND revoked_at IS NULL AND expires_at>$3)`,
			session, domainkit.ActorID(r.Context()), s.rt.Now()).Scan(&active)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		if !active {
			domainkit.Fail(w, r, apperrors.New(http.StatusUnauthorized, "SESSION_REVOKED", "The session has ended. Sign in again."))
			return
		}
		next.ServeHTTP(w, r)
	})
}

type providerSession struct {
	ID              ids.ID    `json:"id"`
	CreatedAt       time.Time `json:"created_at"`
	ExpiresAt       time.Time `json:"expires_at"`
	LastRefreshedAt time.Time `json:"last_refreshed_at"`
	UserAgent       string    `json:"user_agent"`
	Current         bool      `json:"current"`
}

func (s *svc) listProviderSessions(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	assertion, _ := serviceauth.PrincipalFrom(ctx)
	rows, err := s.rt.Pool.Query(ctx, `SELECT id,created_at,expires_at,last_refreshed_at,coalesce(user_agent,'')
		FROM auth_sessions WHERE account_id=$1 AND revoked_at IS NULL AND expires_at>$2
		ORDER BY (id=$3) DESC, last_refreshed_at DESC, id DESC LIMIT 50`, domainkit.ActorID(ctx), s.rt.Now(), assertion.Delegation.ActorSessionID)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	result, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (providerSession, error) {
		var session providerSession
		err := row.Scan(&session.ID, &session.CreatedAt, &session.ExpiresAt, &session.LastRefreshedAt, &session.UserAgent)
		session.Current = assertion.Delegation.ActorSessionID == session.ID
		return session, err
	})
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	if result == nil {
		result = []providerSession{}
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": result})
}

func (s *svc) revokeProviderSession(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	err = database.WithTx(r.Context(), s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		account := domainkit.ActorID(ctx)
		tag, err := tx.Exec(ctx, `UPDATE auth_sessions SET revoked_at=$3,revoke_reason='USER_REVOKED'
			WHERE id=$1 AND account_id=$2 AND revoked_at IS NULL`, id, account, s.rt.Now())
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			var exists bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM auth_sessions WHERE id=$1 AND account_id=$2)`, id, account).Scan(&exists); err != nil {
				return err
			}
			if !exists {
				return apperrors.NotFound("SESSION_NOT_FOUND", "The session was not found.")
			}
			return nil
		}
		if e := s.emit(ctx, tx, "artisan.session.revoked.v1", "account", account, map[string]any{"scope": "ONE", "count": 1}); e != nil {
			return e
		}
		return s.rt.Commit(ctx, tx, domainkit.Change{Audit: &audit.Event{Action: "provider.session.revoked", TargetType: "session", TargetID: id}})
	})
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *svc) revokeAllProviderSessions(w http.ResponseWriter, r *http.Request) {
	err := database.WithTx(r.Context(), s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		account := domainkit.ActorID(ctx)
		tag, err := tx.Exec(ctx, `UPDATE auth_sessions SET revoked_at=$2,revoke_reason=$3
			WHERE account_id=$1 AND revoked_at IS NULL`, account, s.rt.Now(), sessions.ReasonLogoutAll)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		if e := s.emit(ctx, tx, "artisan.session.revoked.v1", "account", account, map[string]any{"scope": "ALL", "count": tag.RowsAffected()}); e != nil {
			return e
		}
		return s.rt.Commit(ctx, tx, domainkit.Change{Audit: &audit.Event{Action: "provider.session.revoked_all", TargetType: "account", TargetID: account}})
	})
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
