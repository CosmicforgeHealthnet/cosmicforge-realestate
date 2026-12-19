package usecases

import (
	"context"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

// A reminder is operational. It is not a consumer deadline and cannot
// approve a claim, move goods or settle a refund.
func (s *svc) overdueReturns(ctx context.Context) error {
	return database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		if _, e := tx.Exec(ctx, `WITH due AS (
 SELECT return_id FROM vendor_return_collections WHERE state IN ('REQUESTED','BOOKED') AND ends_at<=clock_timestamp()
 ORDER BY ends_at LIMIT 100 FOR UPDATE SKIP LOCKED)
 UPDATE vendor_return_collections c SET state='EXPIRED',code_hash=NULL,pickup_ref=NULL FROM due WHERE c.return_id=due.return_id`); e != nil {
			return e
		}
		rows, e := tx.Query(ctx, `WITH due AS (
 SELECT r.id,r.version,r.shipment_id,r.state FROM vendor_return_followups f
 JOIN vendor_returns r ON r.id=f.return_id AND r.version=f.version
 WHERE f.escalated_at IS NULL AND f.due_at<=now() AND r.state IN ('REQUESTED','AUTHORIZED','RECEIVED','INSPECTED','PENDING_PAYMENT','FAILED')
 ORDER BY f.due_at,f.return_id LIMIT 100 FOR UPDATE OF r SKIP LOCKED)
 UPDATE vendor_return_followups f SET escalated_at=clock_timestamp()
 FROM due WHERE f.return_id=due.id AND f.version=due.version AND f.escalated_at IS NULL
 RETURNING due.id,due.shipment_id,due.version,due.state`)
		if e != nil {
			return e
		}
		type reminder struct {
			ID, Shipment ids.ID
			Version      int64
			State        string
		}
		pending, e := pgx.CollectRows(rows, pgx.RowToStructByPos[reminder])
		if e != nil {
			return e
		}
		for _, x := range pending {
			if e = s.emit(ctx, tx, "artisan.return.overdue.v1", "goods_return", x.ID, map[string]any{"id": x.ID, "shipment_id": x.Shipment, "version": x.Version, "state": x.State}); e != nil {
				return e
			}
		}
		return nil
	})
}
