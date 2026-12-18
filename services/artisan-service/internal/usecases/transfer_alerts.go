package usecases

import (
	"context"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

// A missed deadline needs review. Neither credit stock nor invalidate the
// receiving version until the actual receiver confirms the transfer.
func (s *svc) overdueTransfers(ctx context.Context) error {
	return database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		rows, e := tx.Query(ctx, `WITH due AS (SELECT id FROM vendor_transfers WHERE state='IN_TRANSIT' AND due_at<=now() AND overdue_at IS NULL
 ORDER BY due_at,id LIMIT 100 FOR UPDATE SKIP LOCKED)
 UPDATE vendor_transfers t SET overdue_at=clock_timestamp() FROM due WHERE due.id=t.id RETURNING t.id,t.workspace_id,t.version`)
		if e != nil {
			return e
		}
		type missed struct {
			ID, Workspace ids.ID
			Version       int64
		}
		overdue, e := pgx.CollectRows(rows, pgx.RowToStructByPos[missed])
		if e != nil {
			return e
		}
		for _, item := range overdue {
			if e = s.emit(ctx, tx, "artisan.warehouse.transfer_changed.v1", "warehouse_transfer", item.ID, map[string]any{"workspace_id": item.Workspace, "transfer_id": item.ID, "version": item.Version, "state": "IN_TRANSIT", "overdue": true}); e != nil {
				return e
			}
		}
		return nil
	})
}
