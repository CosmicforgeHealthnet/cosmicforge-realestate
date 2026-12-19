package usecases

import (
	"context"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

// A pending withdrawal or closure freezes new business before it can become
// final. Keep this check separate from the proof checks used to service
// existing obligations, including cancellation, handover and settlement.
func requireIntake(ctx context.Context, db querier, role string, workspaces ...ids.ID) error {
	if len(workspaces) == 0 {
		return staleSale()
	}
	// Withdrawal and closure both lock the workspace. A second statement sees
	// the new request even if the first statement had to wait for that lock.
	distinct := make(map[ids.ID]bool, len(workspaces))
	for _, workspace := range workspaces {
		distinct[workspace] = true
	}
	var count int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM (SELECT id FROM provider_workspaces
 WHERE id=ANY($1::uuid[]) AND closed_at IS NULL ORDER BY id FOR SHARE) locked`, workspaces).Scan(&count); err != nil {
		return err
	}
	var paused bool
	if err := db.QueryRow(ctx, `SELECT EXISTS(
 SELECT FROM provider_intake_paused WHERE role=$2 AND workspace_id=ANY($1::uuid[]))`, workspaces, role).Scan(&paused); err != nil {
		return err
	}
	if count != len(distinct) || paused {
		return apperrors.Conflict("INTAKE_PAUSED", "This workspace is no longer accepting new commitments for that role.")
	}
	return nil
}

func (checks saleChecks) allowNewSale(ctx context.Context, tx pgx.Tx) error {
	workspaces := make([]ids.ID, 0, len(checks.scopes))
	for _, scope := range checks.scopes {
		workspaces = append(workspaces, scope.Workspace)
	}
	return requireIntake(ctx, tx, vendorRole, workspaces...)
}

func (checks saleChecks) lockNewSale(ctx context.Context, tx pgx.Tx, q domainkit.CommerceQuote) error {
	if err := checks.lock(ctx, tx, q); err != nil {
		return err
	}
	return checks.allowNewSale(ctx, tx)
}
