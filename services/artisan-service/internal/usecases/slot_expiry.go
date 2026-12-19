package usecases

import (
	"context"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

// These are changes to the service calendar, never an authorization to
// book. Consumers must read eligibility, roster and reservations afresh.
func (s *svc) slotEvent(ctx context.Context, tx pgx.Tx, slot, service ids.ID, state string) error {
	version := 1
	if state != "LISTED" {
		version = 2
	}
	return s.emit(ctx, tx, "artisan.slot.changed.v1", "service_slot", slot, map[string]any{"id": slot, "version": version, "service_id": service, "state": state})
}

func (s *svc) expireServiceSlots(ctx context.Context) error {
	return database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		rows, e := tx.Query(ctx, `WITH due AS (SELECT t.id FROM artisan_service_slots t
 WHERE t.closed_at IS NULL AND t.ends_at<=now() AND NOT EXISTS(
 SELECT FROM artisan_service_bookings b WHERE b.slot_id=t.id AND b.state IN ('HELD','CONFIRMED'))
 ORDER BY t.ends_at,t.id LIMIT 100 FOR UPDATE OF t SKIP LOCKED)
 UPDATE artisan_service_slots s SET closed_at=clock_timestamp() FROM due
 WHERE s.id=due.id AND s.closed_at IS NULL RETURNING s.id,s.service_id`)
		if e != nil {
			return e
		}
		type item struct{ Slot, Service ids.ID }
		due, e := pgx.CollectRows(rows, pgx.RowToStructByPos[item])
		if e != nil {
			return e
		}
		for _, v := range due {
			if e = s.slotEvent(ctx, tx, v.Slot, v.Service, "EXPIRED"); e != nil {
				return e
			}
		}
		return nil
	})
}
