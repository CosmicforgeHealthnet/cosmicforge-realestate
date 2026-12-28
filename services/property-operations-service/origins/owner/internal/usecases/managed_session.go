package usecases

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/auth"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/sessions"
)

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

// Known reports whether an open account has this address.
func (s *Service) Known(ctx context.Context, email string) (bool, error) {
	_, err := s.q.GetOpenAccountByEmail(ctx, s.Pool, NormalizeEmail(email))
	if isNoRows(err) {
		return false, nil
	}
	return err == nil, err
}

// Contact returns the account's address, once verified, and its holder's name.
func (s *Service) Contact(ctx context.Context, account ids.ID) (email, name string, err error) {
	acc, err := s.q.GetAccount(ctx, s.Pool, account)
	if err == nil && acc.EmailVerifiedAt != nil {
		email = acc.Email
	}
	return email, acc.DisplayName, err
}

// Access issues an access token for a live session of the account.
func (s *Service) Access(ctx context.Context, account, session ids.ID) (string, time.Time, error) {
	if _, err := s.AuthenticateSession(ctx, account, session); err != nil {
		return "", time.Time{}, err
	}
	token, claims, err := s.Issuer.Issue(auth.IssueRequest{Subject: account, SessionID: session})
	return token, claims.ExpiresAt.Time(), err
}
