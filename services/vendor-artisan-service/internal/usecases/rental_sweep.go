package usecases

import (
	"context"
	"errors"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

func (s *svc) sweepRentals(ctx context.Context) error {
	return errors.Join(s.syncRentalRemedies(ctx), s.syncRentalPayments(ctx), database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		now := s.rt.Now().UTC()
		rows, e := tx.Query(ctx, `SELECT agreement FROM vendor_rentals WHERE (state IN ('HELD','QUOTED') AND expires_at<=$1)
 OR (state='OUT' AND ends_at<=$1) OR pending_return_at<=$1 ORDER BY id LIMIT 100 FOR UPDATE SKIP LOCKED`, now)
		if e != nil {
			return e
		}
		bookings, e := pgx.CollectRows(rows, pgx.RowTo[domainkit.Rental])
		if e != nil {
			return e
		}
		for _, b := range bookings {
			action := "sweep"
			if b.State == "OUT" && b.EarlyReturn != nil && !b.EarlyReturn.Accepted {
				b.EarlyReturn = nil
				action = "expire-early-return"
				if !b.DueAt().After(now) {
					b.State = "OVERDUE"
				}
			} else if b.State == "OUT" {
				b.State = "OVERDUE"
			} else {
				b.State = "EXPIRED"
			}
			b.Version++
			if _, e = tx.Exec(ctx, "UPDATE vendor_rentals SET state=$2,version=$3,agreement=$4,pending_return_at=NULL WHERE id=$1", b.ID, b.State, b.Version, b); e != nil {
				return e
			}
			if _, e = s.rentalEvent(ctx, tx, b, action, "SYSTEM", "", nil); e != nil {
				return e
			}
		}
		rows, e = tx.Query(ctx, `WITH due AS (SELECT id FROM vendor_equipment e WHERE state='SAFE' AND (inspection_until<=now() OR
 EXISTS(SELECT FROM vendor_equipment_logs l WHERE l.equipment_id=e.id AND l.action='maintenance' AND l.starts_at<=now()
 AND l.version>(SELECT coalesce(max(version),0) FROM vendor_equipment_logs s WHERE s.equipment_id=e.id AND s.action='inspections')))
 ORDER BY id LIMIT 100 FOR UPDATE SKIP LOCKED)
 UPDATE vendor_equipment e SET state='UNINSPECTED',inspection_until=NULL,version=e.version+1 FROM due WHERE e.id=due.id RETURNING e.id,e.version`)
		if e != nil {
			return e
		}
		type changed struct {
			ID      ids.ID
			Version int64
		}
		dirty, e := pgx.CollectRows(rows, pgx.RowToStructByPos[changed])
		if e != nil {
			return e
		}
		for _, d := range dirty {
			if _, e = s.equipmentEvent(ctx, tx, d.ID, "expired", "UNINSPECTED", d.Version, 200); e != nil {
				return e
			}
		}
		return nil
	}))
}

// Errors or unknown collection outcomes retain the reservation. Only a
// definitive response can release capacity or reopen a reversed refund.
func (s *svc) syncRentalPayments(ctx context.Context) error {
	if s.payment == nil {
		return nil
	}
	rows, e := s.rt.Pool.Query(ctx, `WITH due AS (SELECT id FROM vendor_rentals WHERE state IN ('PAYMENT_PENDING','REFUND_DUE','CLOSED') AND next_payment_check<=now() AND payment_quote IS NOT NULL AND (state<>'CLOSED' OR (agreement->>'refunded_minor')::bigint>0) ORDER BY next_payment_check,id LIMIT 20 FOR UPDATE SKIP LOCKED)
 UPDATE vendor_rentals x SET next_payment_check=now()+CASE WHEN x.state='CLOSED' THEN interval '1 day' ELSE interval '1 minute' END FROM due WHERE x.id=due.id RETURNING x.agreement,x.buyer_ref,x.payment_quote`)
	if e != nil {
		return e
	}
	batch, e := pgx.CollectRows(rows, func(row pgx.CollectableRow) (rentalRecord, error) {
		var rec rentalRecord
		err := row.Scan(&rec.Rental, &rec.Buyer, &rec.Payment)
		return rec, err
	})
	if e != nil {
		return e
	}
	var failures error
	for _, rec := range batch {
		d, err := s.rentalBacking(ctx, rec, *rec.Payment)
		if err != nil {
			failures = errors.Join(failures, err)
			continue
		}
		b := rec.Rental
		switch {
		case b.State == "PAYMENT_PENDING" && (d.State == "CANCELLED" || d.State == "VERIFIED_FAILURE" || d.State == "EXPIRED"):
			b.State = "CANCELLED"
		case canCloseRental(b, d) && d.Refund > 0:
			b.State = "CLOSED"
			b.Refund = d.Refund
		case b.State == "CLOSED" && b.Refund != d.Refund:
			b.State = "REFUND_DUE"
			b.Refund = d.Refund
		default:
			continue
		}
		b.Version++
		err = database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
			tag, e := tx.Exec(ctx, "UPDATE vendor_rentals SET state=$2,version=$3,agreement=$4 WHERE id=$1 AND version=$5", b.ID, b.State, b.Version, b, rec.Version)
			if e != nil || tag.RowsAffected() == 0 {
				return e
			}
			_, e = s.rentalEvent(ctx, tx, b, "payment_readback", "SYSTEM", "", nil)
			return e
		})
		failures = errors.Join(failures, err)
	}
	return failures
}
