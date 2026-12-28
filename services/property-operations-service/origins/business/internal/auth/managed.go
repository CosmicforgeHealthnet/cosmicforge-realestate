package auth

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/repositories/db"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/sessions"
)

// StepUpWindow is how long a second factor counts as recent for a company.
const StepUpWindow = 5 * time.Minute

// OpenManaged opens one company session each for a person whom canonical
// sign-in authenticated. Their tokens are discarded, so only the server can
// use them. mfaAt is when the person last used a second factor. If they did so
// for another identity, every sensitive company action still asks for this
// account's own factor.
func (s *Service) OpenManaged(ctx context.Context, account ids.ID, organisations []ids.ID, mfaAt time.Time, sameIdentity bool, expires time.Time) (map[ids.ID]ids.ID, error) {
	out := make(map[ids.ID]ids.ID, len(organisations))
	now := s.Now().UTC()
	if !sameIdentity {
		mfaAt = mfaAt.Add(-StepUpWindow)
	}
	if len(organisations) == 0 || mfaAt.After(now) || !expires.After(now) {
		return nil, apperrors.PermissionDenied("Organisation access denied.")
	}
	err := database.WithTx(ctx, s.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		device := ids.New()
		if _, err := tx.Exec(ctx, `INSERT INTO business_devices(id,account_id,label,platform,risk_flags) SELECT $1,id,'Property Operations sign-in','',jsonb_build_array('CANONICAL_SIGN_IN')
 FROM business_accounts WHERE id=$2 AND status='ACTIVE'`, device, account); err != nil {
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
