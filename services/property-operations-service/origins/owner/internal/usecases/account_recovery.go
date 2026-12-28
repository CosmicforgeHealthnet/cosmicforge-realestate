package usecases

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/domain"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/repositories/db"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// FindForRecovery names the active account that signs in with this confirmed
// contact point, or none. channel is EMAIL or SMS.
func (s *Service) FindForRecovery(ctx context.Context, tx pgx.Tx, channel, address string) (id ids.ID, err error) {
	err = tx.QueryRow(ctx, `SELECT account_id FROM owner_accounts WHERE status IN ('ACTIVE','RESTRICTED')
 AND ($1='EMAIL' AND email=$2 AND email_verified_at IS NOT NULL OR $1='SMS' AND phone_e164=$2 AND phone_verified_at IS NOT NULL)`, channel, address).Scan(&id)
	if isNoRows(err) {
		err = nil
	}
	return id, err
}

// ContactInUse reports whether another open account has this contact point.
func (s *Service) ContactInUse(ctx context.Context, tx pgx.Tx, except ids.ID, channel, address string) (used bool, err error) {
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM owner_accounts WHERE account_id IS DISTINCT FROM $1 AND status<>'CLOSED'
 AND ($2='EMAIL' AND email=$3 OR $2='SMS' AND phone_e164=$3 AND phone_verified_at IS NOT NULL))`, idp(except), channel, address).Scan(&used)
	return used, err
}

// RecoveryNotices lists the confirmed contact points of an account.
func (s *Service) RecoveryNotices(ctx context.Context, tx pgx.Tx, account ids.ID) (email, phone string, err error) {
	err = tx.QueryRow(ctx, `SELECT CASE WHEN email_verified_at IS NOT NULL THEN email ELSE '' END,CASE WHEN phone_verified_at IS NOT NULL THEN phone_e164 ELSE '' END FROM owner_accounts WHERE account_id=$1`, account).Scan(&email, &phone)
	return email, phone, err
}

// Recover confirms the contact point after an identity check, removes the
// second factor and ends every session and open code. Restrictions stay.
func (s *Service) Recover(ctx context.Context, tx pgx.Tx, account ids.ID, channel, address string) error {
	acc, err := s.lockAccount(ctx, tx, account)
	if err != nil {
		return err
	}
	if acc.Status != string(domain.StatusActive) && acc.Status != string(domain.StatusRestricted) {
		return apperrors.Conflict("ACCOUNT_NOT_ACTIVE", "The account is not active.")
	}
	now := s.now()
	if channel == "SMS" {
		_, err = s.q.SetPhoneVerified(ctx, tx, db.SetPhoneVerifiedParams{PhoneE164: address, Now: now, AccountID: account})
	} else {
		_, err = s.q.SetEmailVerified(ctx, tx, db.SetEmailVerifiedParams{Email: address, Now: now, AccountID: account})
	}
	if database.IsUniqueViolation(err, "") {
		return apperrors.Conflict("CONTACT_IN_USE", "Another account signs in with this contact.")
	}
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE mfa_totp_credentials SET status='DISABLED',disabled_at=$2 WHERE account_id=$1 AND status<>'DISABLED'`, account, now); err != nil {
		return err
	}
	if err = s.q.InvalidateRecoveryCodes(ctx, tx, db.InvalidateRecoveryCodesParams{AccountID: account, InvalidatedAt: &now}); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE auth_challenges SET invalidated_at=$2 WHERE account_id=$1 AND consumed_at IS NULL AND invalidated_at IS NULL`, account, now); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE owner_accounts SET mfa_enabled=false,failed_login_count=0,locked_until=NULL,updated_at=$2 WHERE account_id=$1`, account, now); err != nil {
		return err
	}
	ended, err := s.q.RevokeAccountSessions(ctx, tx, db.RevokeAccountSessionsParams{Now: now, Reason: "ACCOUNT_RECOVERED", AccountID: account})
	if err != nil {
		return err
	}
	if err = s.securityEvent(ctx, tx, account, "ACCOUNT_RECOVERED", ids.Nil, ids.Nil, ClientInfo{}, map[string]any{"channel": channel, "revoked": ended}); err != nil {
		return err
	}
	return s.auditTx(ctx, tx, "owner.account.recovered", account, audit.ResultSuccess, map[string]any{"contact": channel, "mfa_enabled": false}, nil)
}
