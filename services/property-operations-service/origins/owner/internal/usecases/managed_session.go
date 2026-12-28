package usecases

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/domain"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/repositories/db"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/passwords"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/sessions"
)

// OpenManaged opens a session for an owner who signed in to Property
// Operations with their linked company identity. Its token is discarded, so
// only the server can use it. It has no step-up: every sensitive owner action
// still asks for this account's own second factor.
func (s *Service) OpenManaged(ctx context.Context, account ids.ID, method string, at, expires time.Time, ci ClientInfo) (ids.ID, error) {
	var id ids.ID
	err := s.tx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		acc, err := s.lockAccount(ctx, tx, account)
		if err != nil {
			return err
		}
		now := s.now()
		if !domain.AccountStatus(acc.Status).CanAuthenticate() || !acc.MfaEnabled || acc.EmailVerifiedAt == nil || at.After(now) || !expires.After(now) {
			return domain.ErrAccountUnavailable()
		}
		if err := s.checkLock(acc); err != nil {
			return err
		}
		// OAUTH records that another verified sign-in vouched for this one.
		create := &db.CreateSessionParams{AuthMethod: "OAUTH", MfaMethod: &method, AuthenticatedAt: at,
			UserAgent: strp(truncate(ci.UserAgent, 512)), IpAddress: ci.IP}
		cfg := s.Sessions
		if left := expires.Sub(now); cfg.MaxSessionLifetime <= 0 || left < cfg.MaxSessionLifetime {
			cfg.MaxSessionLifetime = left
		}
		issued, err := sessions.NewManager(&sessionStore{q: s.q, db: tx, create: create}, cfg).Start(ctx, account, sessions.Device{})
		if err != nil {
			return err
		}
		id = issued.Session.ID
		ctx = withAccountActor(ctx, account)
		md := map[string]any{"via": "LINKED_IDENTITY"}
		if err := s.securityEvent(ctx, tx, account, "LOGIN_SUCCEEDED", id, ids.Nil, ci, md); err != nil {
			return err
		}
		return s.auditTx(ctx, tx, "owner.account.session_started", account, audit.ResultSuccess, nil, md)
	})
	return id, err
}

// CloseManaged ends sessions that canonical sign-in opened.
func (s *Service) CloseManaged(ctx context.Context, account ids.ID, sessionIDs []ids.ID, ci ClientInfo) error {
	return s.tx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		for _, id := range sessionIDs {
			tag, err := tx.Exec(ctx, `UPDATE auth_sessions SET revoked_at=$3,revoke_reason=$4 WHERE id=$1 AND account_id=$2 AND revoked_at IS NULL`, id, account, s.now(), sessions.ReasonLogout)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				continue
			}
			if err := s.securityEvent(ctx, tx, account, "SESSION_REVOKED", id, ids.Nil, ci, nil); err != nil {
				return err
			}
		}
		return nil
	})
}

// PasswordMatches tells canonical sign-in which identity an address and
// password belong to. It signs nobody in: the caller always follows with
// Login, which applies the lock and counts a failure.
func (s *Service) PasswordMatches(ctx context.Context, email, password string) (bool, error) {
	stored := s.dummyPW
	acc, err := s.q.GetOpenAccountByEmail(ctx, s.Pool, NormalizeEmail(email))
	known := err == nil
	if err != nil && !isNoRows(err) {
		return false, err
	}
	if known {
		stored = acc.PasswordHash
	}
	_, err = s.Passwords.Verify(ctx, password, stored)
	if err != nil && err != passwords.ErrMismatch {
		return false, err
	}
	return known && err == nil, nil
}
