package usecases

import (
	"context"
	"errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

// A Business counterparty is not by itself a mandate to suspend an account.
// The Admin caller binds the exact restriction, case and organisation to an
// existing work relationship. Business can confirm that receipt on replay.
func (s *svc) accountDecision(ctx context.Context, tx pgx.Tx, id ids.ID, in statusInput) (string, error) {
	denied := apperrors.PermissionDenied("A matching account restriction and work relationship are required.")
	principal, err := domainkit.RequireCaller(ctx, platform.BusinessOperationsService, platform.AdminService)
	if err != nil {
		return "", err
	}
	if in.Case.ValidateV7() != nil || in.Restriction.ValidateV7() != nil || in.Organisation.ValidateV7() != nil || in.Status != "ACTIVE" && in.Status != "SUSPENDED" {
		return "", denied
	}
	var status string
	err = tx.QueryRow(ctx, `SELECT status FROM domain_accounts WHERE id=$1 AND EXISTS(SELECT FROM work_requests WHERE artisan_account_id=$1 AND organisation_id=$2) FOR UPDATE`, id, in.Organisation).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", denied
	}
	if err != nil {
		return "", err
	}
	var matches bool
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM provider_account_restrictions WHERE id=$1 AND case_id=$2 AND organisation_id=$3 AND account_id=$4 AND (lifted_at IS NULL)=($5='SUSPENDED'))`, in.Restriction, in.Case, in.Organisation, id, in.Status).Scan(&matches)
	if err != nil {
		return "", err
	}
	if principal.Service == platform.BusinessOperationsService && principal.Delegation.OrganizationID != in.Organisation {
		return "", denied
	}
	if status == in.Status && matches {
		return "account.restriction_confirmed", nil
	}
	if principal.Service != platform.AdminService || status == in.Status {
		return "", denied
	}
	query := `INSERT INTO provider_account_restrictions(id,case_id,organisation_id,account_id) VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING`
	if in.Status == "ACTIVE" {
		query = `UPDATE provider_account_restrictions SET lifted_at=now() WHERE id=$1 AND case_id=$2 AND organisation_id=$3 AND account_id=$4 AND lifted_at IS NULL`
	}
	tag, err := tx.Exec(ctx, query, in.Restriction, in.Case, in.Organisation, id)
	if err != nil {
		return "", err
	}
	if tag.RowsAffected() != 1 {
		return "", denied
	}
	return "account.status_changed", s.rt.Accounts.SetStatus(ctx, tx, id, in.Status)
}
