package authority

import (
	"context"
	"errors"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/sessions"
	"github.com/jackc/pgx/v5"
)

var _ sessions.Store = (*Store)(nil)

// CreateSession rejects password-only session creation through the shared
// manager. Origin sessions are initialized by Exchange.
func (s *Store) CreateSession(context.Context, sessions.Session, sessions.RefreshToken) error {
	return ErrUnavailable
}

func (s *Store) GetByTokenHash(ctx context.Context, hash string) (sessions.RefreshToken, sessions.Session, error) {
	var token sessions.RefreshToken
	var session sessions.Session
	var replacement *ids.ID
	var reason *string
	err := s.pool.QueryRow(ctx, `
 SELECT t.id,t.session_id,t.token_hash,t.issued_at,t.expires_at,t.consumed_at,t.replaced_by,
 s.id,s.account_id,s.created_at,s.expires_at,s.revoked_at,s.revoke_reason
 FROM property_operations.refresh_tokens t
 JOIN property_operations.sessions s ON s.id=t.session_id
 JOIN property_operations.accounts a ON a.id=s.account_id
 WHERE t.token_hash=$1 AND a.state='ACTIVE' AND (`+sourceAuthority+`)`, hash).Scan(
		&token.ID, &token.SessionID, &token.Hash, &token.IssuedAt, &token.ExpiresAt, &token.ConsumedAt, &replacement,
		&session.ID, &session.Subject, &session.CreatedAt, &session.ExpiresAt, &session.RevokedAt, &reason)
	if errors.Is(err, pgx.ErrNoRows) {
		return token, session, sessions.ErrNotFound
	}
	if err != nil {
		return token, session, err
	}
	if replacement != nil {
		token.ReplacedBy = *replacement
	}
	if reason != nil {
		session.RevokeReason = *reason
	}
	return token, session, nil
}

func (s *Store) Rotate(ctx context.Context, oldID ids.ID, next sessions.RefreshToken, at time.Time) error {
	return database.WithTx(ctx, s.pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		var account ids.ID
		err := tx.QueryRow(ctx, `
 SELECT s.account_id FROM property_operations.sessions s
 JOIN property_operations.accounts a ON a.id=s.account_id
 WHERE s.id=$1 AND s.revoked_at IS NULL AND s.expires_at>$2 AND a.state='ACTIVE'
 AND (`+sourceAuthority+`) FOR UPDATE OF s`, next.SessionID, at).Scan(&account)
		if errors.Is(err, pgx.ErrNoRows) {
			return sessions.ErrSessionRevoked
		}
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `
 UPDATE property_operations.refresh_tokens SET consumed_at=$4,replaced_by=$3
 WHERE id=$1 AND session_id=$2 AND consumed_at IS NULL AND expires_at>$4`, oldID, next.SessionID, next.ID, at)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return sessions.ErrAlreadyConsumed
		}
		return insertRefresh(ctx, tx, next)
	})
}

func (s *Store) RevokeSession(ctx context.Context, id ids.ID, reason string, at time.Time) error {
	_, err := s.pool.Exec(ctx, `UPDATE property_operations.sessions
 SET revoked_at=$2,revoke_reason=$3 WHERE id=$1 AND revoked_at IS NULL`, id, at, reason)
	return err
}

func (s *Store) RevokeSubject(ctx context.Context, subject ids.ID, reason string, at time.Time) error {
	_, err := s.pool.Exec(ctx, `UPDATE property_operations.sessions
 SET revoked_at=$2,revoke_reason=$3 WHERE account_id=$1 AND revoked_at IS NULL`, subject, at, reason)
	return err
}
