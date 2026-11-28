package commands

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// ended are source mandate states that end the manager's authority.
var ended = map[string]bool{"REVOKED": true, "TERMINATED": true, "EXPIRED": true}

// MandateChanged applies a source mandate state to what PM holds for it,
// inside the delegation consumer's transaction (spec §8: revocation is
// immediate and invalidates local links). When the mandate ended, open
// approval references for it expire and staff scope grants on it are
// revoked; a suspended mandate keeps them, but every command is refused
// while it is not live (the source enforces this independently, even
// before the event arrives).
func MandateChanged(ctx context.Context, tx pgx.Tx, source string, mandate ids.ID, state string) error {
	if !ended[state] {
		return nil
	}
	if _, err := tx.Exec(ctx, `UPDATE source_approval_refs SET state='EXPIRED',updated_at=now() WHERE mandate_source=$1 AND mandate_id=$2 AND state IN ('REQUESTED','PENDING','UNKNOWN_PENDING_READBACK')`, source, mandate); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE staff_scope_grants SET state='REVOKED',revoked_at=now(),ended_reason=$3 WHERE mandate_source=$1 AND mandate_id=$2 AND state='ACTIVE'`, source, mandate, "MANDATE_"+state); err != nil {
		return err
	}
	// Communication contexts close with the mandate; every participant loses access.
	if _, err := tx.Exec(ctx, `UPDATE context_participants SET revoked_at=now(),revoked_reason=$3 WHERE revoked_at IS NULL AND context_id IN
		(SELECT id FROM communication_contexts WHERE mandate_source=$1 AND mandate_id=$2)`, source, mandate, "MANDATE_"+state); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE communication_contexts SET state='CLOSED',closed_at=now(),version=version+1,updated_at=now() WHERE mandate_source=$1 AND mandate_id=$2 AND state<>'CLOSED'`, source, mandate)
	return err
}
