package usecases

import (
	"context"
	"errors"
	"net/http"
	"net/mail"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	"github.com/jackc/pgx/v5"
)

func (s *svc) mailboxRequest(purpose string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Email         string `json:"email"`
			RequestReview bool   `json:"request_review"`
		}
		if e := httpx.DecodeJSON(w, r, &in, 4096); e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		if in.RequestReview && purpose != "RECOVERY" {
			domainkit.Fail(w, r, apperrors.InvalidRequest("Only mailbox recovery supports review requests."))
			return
		}
		target := strings.ToLower(strings.TrimSpace(in.Email))
		addr, e := mail.ParseAddress(target)
		if e != nil || len(target) > 254 || addr.Address != target {
			domainkit.Fail(w, r, apperrors.InvalidRequest("A valid email is required."))
			return
		}
		if s.mail == nil || s.rt.Accounts == nil {
			domainkit.Fail(w, r, apperrors.Unavailable("Email verification is unavailable."))
			return
		}
		challenge := ids.New()
		now := s.rt.Now()
		e = database.WithTx(r.Context(), s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
			var session *ids.ID
			actor := domainkit.ActorID(ctx)
			if purpose == "EMAIL_CHANGE" {
				principal, _ := serviceauth.PrincipalFrom(ctx)
				session = &principal.Delegation.ActorSessionID
				if e := requireStaffStepUp(ctx, tx); e != nil {
					return e
				}
				if _, e := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended('change:'||$1,0))", actor.String()); e != nil {
					return e
				}
			}
			if _, e := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended('provider-email:'||$1,0))", target); e != nil {
				return e
			}
			var count int
			var latest *time.Time
			if e := tx.QueryRow(ctx, `SELECT count(*),max(created_at) FROM provider_email_challenges WHERE purpose=$1 AND (email=$2 OR ($1='EMAIL_CHANGE' AND recipient_id=$3)) AND created_at>$4`, purpose, target, actor, now.Add(-15*time.Minute)).Scan(&count, &latest); e != nil {
				return e
			}
			if count >= 3 || latest != nil && now.Sub(*latest) < resendDelay {
				e := tx.QueryRow(ctx, `SELECT id FROM provider_email_challenges WHERE purpose=$1 AND email=$2 AND bound_session_id IS NOT DISTINCT FROM $3 AND inactive_at IS NULL AND expires_at>$4 ORDER BY created_at DESC LIMIT 1`, purpose, target, session, now).Scan(&challenge)
				if errors.Is(e, pgx.ErrNoRows) {
					return nil
				}
				if e == nil && in.RequestReview {
					return requestMailboxReview(ctx, tx, challenge)
				}
				return e
			}
			var existing ids.ID
			var status string
			err := tx.QueryRow(ctx, `SELECT id,status FROM domain_accounts WHERE email=$1`, target).Scan(&existing, &status)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			// Keep the response and cooldown identical for unknown, occupied and
			// suspended mailboxes. Unusable challenges cannot be redeemed or sent.
			attempts := 0
			if purpose == "RECOVERY" {
				actor = existing
				if status != "ACTIVE" {
					actor = ids.New()
					attempts = maxOTPTries
				}
			} else if err == nil {
				attempts = maxOTPTries
			}
			if _, err = tx.Exec(ctx, `UPDATE provider_email_challenges SET inactive_at=$1 WHERE purpose=$2 AND inactive_at IS NULL AND (email=$3 OR ($2='EMAIL_CHANGE' AND recipient_id=$4))`, now, purpose, target, actor); err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `INSERT INTO provider_email_challenges(id,email,recipient_id,code_digest,created_at,expires_at,next_delivery_at,purpose,bound_session_id,attempts) VALUES($1,$2,$3,$4,$5,$6,$5,$7,$8,$9)`, challenge, target, actor, s.emailCodeDigest(challenge, s.emailCode(challenge)), now, now.Add(emailCodeTTL), purpose, session, attempts)
			if err == nil && in.RequestReview {
				return requestMailboxReview(ctx, tx, challenge)
			}
			return err
		})
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		domainkit.Data(w, http.StatusAccepted, map[string]any{"challenge_id": challenge, "resend_after_seconds": int(resendDelay.Seconds())})
	}
}

func (s *svc) mailboxVerify(purpose string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			ID   ids.ID `json:"challenge_id"`
			Code string `json:"code"`
		}
		if e := httpx.DecodeJSON(w, r, &in, 4096); e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		if s.mail == nil || s.rt.Accounts == nil {
			domainkit.Fail(w, r, apperrors.Unavailable("Email verification is unavailable."))
			return
		}
		var actor ids.ID
		var invalid bool
		e := database.WithTx(r.Context(), s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
			var session *ids.ID
			var email, digest string
			err := tx.QueryRow(ctx, `SELECT recipient_id,email,bound_session_id,code_digest FROM provider_email_challenges WHERE id=$1 AND purpose=$2 AND attempts<5 AND inactive_at IS NULL AND expires_at>clock_timestamp() FOR UPDATE`, in.ID, purpose).Scan(&actor, &email, &session, &digest)
			if errors.Is(err, pgx.ErrNoRows) {
				return invalidEmailCode
			}
			if err != nil {
				return err
			}
			if purpose == "EMAIL_CHANGE" {
				principal, _ := serviceauth.PrincipalFrom(ctx)
				if actor != domainkit.ActorID(ctx) || session == nil || *session != principal.Delegation.ActorSessionID {
					return invalidEmailCode
				}
				if err = requireStaffStepUp(ctx, tx); err != nil {
					return err
				}
			}
			if len(in.Code) != 6 || !security.ConstantTimeEqual(s.emailCodeDigest(in.ID, in.Code), digest) {
				invalid = true
				_, err = tx.Exec(ctx, "UPDATE provider_email_challenges SET attempts=attempts+1 WHERE id=$1", in.ID)
				return err
			}
			// Recovery is restricted to the same active account and its current
			// mailbox. A change also requires the old mailbox's session-bound proof.
			var previous string
			err = tx.QueryRow(ctx, "SELECT email FROM domain_accounts WHERE id=$1 AND status='ACTIVE' FOR UPDATE", actor).Scan(&previous)
			if errors.Is(err, pgx.ErrNoRows) {
				return invalidEmailCode
			}
			if err != nil {
				return err
			}
			if purpose == "RECOVERY" && previous != email || purpose == "EMAIL_CHANGE" && previous == email {
				return invalidEmailCode
			}
			if _, err = tx.Exec(ctx, `UPDATE domain_accounts SET email=$2,email_verified_at=now(),version=version+1,updated_at=now() WHERE id=$1`, actor, email); err != nil {
				if database.IsUniqueViolation(err, "") {
					return invalidEmailCode
				}
				return err
			}
			if _, err = tx.Exec(ctx, `UPDATE provider_email_challenges SET inactive_at=clock_timestamp() WHERE inactive_at IS NULL AND (recipient_id=$1 OR email IN ($2,$3))`, actor, email, previous); err != nil {
				return err
			}
			if _, err = tx.Exec(ctx, `UPDATE auth_sessions SET revoked_at=clock_timestamp(),revoke_reason=$2 WHERE account_id=$1 AND revoked_at IS NULL`, actor, purpose); err != nil {
				return err
			}
			if err = s.emit(ctx, tx, "artisan.account.security_changed.v1", "account", actor, map[string]any{"account_id": actor, "action": purpose}); err != nil {
				return err
			}
			return s.rt.Commit(ctx, tx, domainkit.Change{Audit: &audit.Event{Action: "provider.account." + strings.ToLower(purpose), TargetType: "account", TargetID: actor}})
		})
		if e == nil && invalid {
			e = invalidEmailCode
		}
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		if purpose == "RECOVERY" {
			s.rt.Accounts.StartVerifiedSession(w, r, actor)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// recovered voids what the previous address of a recovered account still had
// open.
func recovered(ctx context.Context, tx pgx.Tx, account ids.ID, channel, address string, now time.Time) error {
	if _, err := tx.Exec(ctx, `UPDATE provider_email_challenges SET inactive_at=$3 WHERE inactive_at IS NULL AND (recipient_id=$1 OR email=$2)`, account, address, now); err != nil {
		return err
	}
	return domainkit.CloseSignInCodes(ctx, tx, account, channel, now)
}
