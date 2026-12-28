package authority

import (
	"context"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/sessions"
	"github.com/jackc/pgx/v5"
)

type Origin string

const (
	Owner    Origin = "OWNER"
	Business Origin = "BUSINESS"
)

// OriginProof is produced by trusted signature verification, then checked
// again against source authority inside the exchange transaction.
type OriginProof struct {
	Origin      Origin
	AccountID   ids.ID
	SessionID   ids.ID
	WorkspaceID ids.ID
	TokenID     ids.ID
	ExpiresAt   time.Time
	// Managed marks a source session the server opened during canonical
	// sign-in. No client holds its token and it ends with the canonical one.
	Managed bool
}

// Exchange creates a canonical refresh family from a live, recently verified
// source session and a previously approved alias. It consumes the source
// token identifier once and stores only the refresh token's hash.
func (s *Store) Exchange(ctx context.Context, proof OriginProof, lifetime time.Duration, enroll bool) (sessions.Issued, error) {
	return s.ExchangeWith(ctx, proof, nil, lifetime, enroll)
}

// ExchangeWith also attaches an earlier company sign-in that a new person proved
// during set-up. If that sign-in already had a canonical account, the person
// continues with it, so nothing they had there is lost.
func (s *Store) ExchangeWith(ctx context.Context, proof OriginProof, company *OriginProof, lifetime time.Duration, enroll bool) (sessions.Issued, error) {
	if !proof.valid() || lifetime <= 0 {
		return sessions.Issued{}, ErrUnavailable
	}
	var issued sessions.Issued
	err := database.WithTx(ctx, s.pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		now, expires, err := freshOrigin(ctx, tx, proof)
		if err != nil {
			return err
		}
		account, err := findOrEnroll(ctx, tx, proof, company, enroll)
		if err != nil {
			return err
		}
		sourceWorkspace := optionalID(proof.WorkspaceID)
		sess := sessions.Session{ID: ids.New(), Subject: account, CreatedAt: now, LastRefreshedAt: now, ExpiresAt: now.Add(lifetime)}
		if expires.Before(sess.ExpiresAt) {
			sess.ExpiresAt = expires
		}
		if _, err = tx.Exec(ctx, `INSERT INTO property_operations.sessions
 (id,account_id,created_at,expires_at,source_origin,source_account_id,source_session_id,source_workspace_id,managed)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, sess.ID, account, now, sess.ExpiresAt, proof.Origin, proof.AccountID, proof.SessionID, sourceWorkspace, proof.Managed); err != nil {
			return err
		}
		if err = consumeProof(ctx, tx, proof, sess.ID); err != nil {
			return err
		}
		raw, hash := sessions.NewRawToken()
		token := sessions.RefreshToken{ID: ids.New(), SessionID: sess.ID, Hash: hash, IssuedAt: now, ExpiresAt: sess.ExpiresAt}
		if err = insertRefresh(ctx, tx, token); err != nil {
			return err
		}
		issued = sessions.Issued{Session: sess, TokenID: token.ID, RawToken: raw, TokenExpiresAt: token.ExpiresAt}
		return nil
	})
	if err != nil {
		return sessions.Issued{}, err
	}
	return issued, nil
}

func insertRefresh(ctx context.Context, tx pgx.Tx, t sessions.RefreshToken) error {
	_, err := tx.Exec(ctx, `INSERT INTO property_operations.refresh_tokens
 (id,session_id,token_hash,issued_at,expires_at) VALUES($1,$2,$3,$4,$5)`, t.ID, t.SessionID, t.Hash, t.IssuedAt, t.ExpiresAt)
	return err
}
