package auth

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/repositories/db"
	sharedauth "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/auth"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/sessions"
)

// OpenManaged opens one company session each for a person whom canonical
// sign-in authenticated. Their tokens are discarded, so only the server can
// use them. mfaAt is when the person last used their second factor. The account is
// now part of that one identity: a second factor it had of its own is retired,
// and notices go to the person's current address.
func (s *Service) OpenManaged(ctx context.Context, account ids.ID, organisations []ids.ID, email string, mfaAt, expires time.Time) (map[ids.ID]ids.ID, error) {
	out := make(map[ids.ID]ids.ID, len(organisations))
	now := s.Now().UTC()
	if len(organisations) == 0 || mfaAt.After(now) || !expires.After(now) {
		return nil, apperrors.PermissionDenied("Organisation access denied.")
	}
	err := database.WithTx(ctx, s.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		device := ids.New()
		if _, err := tx.Exec(ctx, `INSERT INTO business_devices(id,account_id,label,platform,risk_flags) SELECT $1,id,'Property Operations sign-in','',jsonb_build_array('CANONICAL_SIGN_IN')
 FROM business_accounts WHERE id=$2 AND status='ACTIVE'`, device, account); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE business_mfa_methods SET status='REMOVED',removed_at=$2,encrypted_secret=''::bytea WHERE account_id=$1 AND status<>'REMOVED'`, account, now); err != nil {
			return err
		}
		if err := contacted(ctx, tx, account, email); err != nil {
			return err
		}
		for _, org := range organisations {
			var member bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM staff_memberships m JOIN organisations o ON o.id=m.organisation_id JOIN business_accounts a ON a.id=m.account_id
 WHERE m.account_id=$1 AND m.organisation_id=$2 AND m.status='ACTIVE' AND m.effective_at<=$3 AND (m.expires_at IS NULL OR m.expires_at>$3) AND o.state<>'CLOSED' AND a.status='ACTIVE')`, account, org, now).Scan(&member); err != nil {
				return err
			}
			if !member {
				return apperrors.PermissionDenied("Organisation access denied.")
			}
			store := &sessionStore{q: s.q, tx: tx, create: db.CreateSessionParams{DeviceID: &device, OrganisationID: &org, MfaAt: &mfaAt}}
			issued, err := sessions.NewManager(store, sessions.Config{Now: s.Now, MaxSessionLifetime: expires.Sub(now)}).Start(ctx, account, sessions.Device{})
			if err != nil {
				return err
			}
			out[org] = issued.Session.ID
		}
		return s.record(ctx, tx, &account, "CANONICAL_SIGN_IN", device)
	})
	return out, err
}

// Contacted sends the account's notices to the person's current address. An
// address that another account still has stays with that account.
func (s *Service) Contacted(ctx context.Context, account ids.ID, email string) error {
	return database.WithTx(ctx, s.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		return contacted(ctx, tx, account, email)
	})
}

func contacted(ctx context.Context, tx pgx.Tx, account ids.ID, email string) error {
	_, err := tx.Exec(ctx, `UPDATE business_accounts a SET email=$2,version=version+1,updated_at=now() WHERE id=$1 AND email<>$2 AND $2<>'' AND NOT EXISTS(SELECT 1 FROM business_accounts o WHERE o.email=$2)`, account, email)
	return err
}

// Recovered moves a company account to the address that its person recovered
// and ends every session it has. Memberships stay.
func (s *Service) Recovered(ctx context.Context, account ids.ID, email string, now time.Time) error {
	return database.WithTx(ctx, s.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		if err := contacted(ctx, tx, account, email); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE business_sessions SET revoked_at=$2,revoke_reason='ACCOUNT_RECOVERED' WHERE account_id=$1 AND revoked_at IS NULL`, account, now); err != nil {
			return err
		}
		// The recovery itself tells the person; this is the company's record.
		_, err := tx.Exec(ctx, `INSERT INTO security_events(id,account_id,event_type,target_id,correlation_id) VALUES($1,$2,'ACCOUNT_RECOVERED',$2,$3)`, ids.New(), account, requestcontext.From(ctx).RequestID)
		return err
	})
}

// Confirmed records a step-up on the sessions that canonical sign-in opened.
func (s *Service) Confirmed(ctx context.Context, account ids.ID, sessionIDs []ids.ID, at time.Time) error {
	return database.WithTx(ctx, s.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE business_sessions SET mfa_at=$3 WHERE account_id=$1 AND id=ANY($2) AND revoked_at IS NULL`, account, sessionIDs, at)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		return s.record(ctx, tx, &account, "MFA_STEP_UP", sessionIDs[0])
	})
}

// Holder finds the active company account that has this address.
func (s *Service) Holder(ctx context.Context, email string) (ids.ID, string, error) {
	var id ids.ID
	var name string
	err := s.Pool.QueryRow(ctx, `SELECT id,display_name FROM business_accounts WHERE email=$1 AND status='ACTIVE'`, email).Scan(&id, &name)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return id, name, err
}

// Created finds the active company account that was created for this person.
func (s *Service) Created(ctx context.Context, person ids.ID) (ids.ID, error) {
	var id ids.ID
	err := s.Pool.QueryRow(ctx, `SELECT id FROM business_accounts WHERE person_id=$1 AND status='ACTIVE'`, person).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return id, err
}

// Access issues a short access token for one live session that canonical
// sign-in opened. It cannot be refreshed: it ends with the canonical session.
func (s *Service) Access(ctx context.Context, account, session ids.ID) (string, time.Time, error) {
	live, err := s.q.GetLiveSession(ctx, s.Pool, db.GetLiveSessionParams{ID: session, AccountID: account})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", time.Time{}, apperrors.InvalidToken()
	}
	if err != nil {
		return "", time.Time{}, err
	}
	in := sharedauth.IssueRequest{Subject: account, SessionID: session}
	if live.OrganisationID != nil {
		in.OrganizationID = *live.OrganisationID
	}
	token, claims, err := s.Issuer.Issue(in)
	return token, claims.ExpiresAt.Time(), err
}

// CloseManaged ends sessions that canonical sign-in opened.
func (s *Service) CloseManaged(ctx context.Context, account ids.ID, sessionIDs []ids.ID) error {
	return database.WithTx(ctx, s.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE business_sessions SET revoked_at=$3,revoke_reason=$4 WHERE account_id=$1 AND id=ANY($2) AND revoked_at IS NULL`, account, sessionIDs, s.Now().UTC(), sessions.ReasonLogout)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		return s.record(ctx, tx, &account, "SESSION_REVOKED", sessionIDs[0])
	})
}
