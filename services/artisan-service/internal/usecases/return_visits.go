package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

// A return uses the original price, region, worker and agreed duration.
// Only acceptance allocates capacity. Retain the prior slot and work record.
func returnVisit(ctx context.Context, tx pgx.Tx, id ids.ID, in domainkit.VisitInput, action string, until time.Time) error {
	var old, worker ids.ID
	var minutes int
	err := tx.QueryRow(ctx, `SELECT b.slot_id,t.worker_id,coalesce((b.snapshot->'quote'->>'duration_minutes')::int,(b.snapshot->'service'->>'duration_minutes')::int)
 FROM artisan_service_bookings b JOIN artisan_service_slots t ON t.id=b.slot_id WHERE b.id=$1`, id).Scan(&old, &worker, &minutes)
	if err != nil {
		return err
	}
	if action == "propose-return" {
		if in.Start == nil || minutes < 1 {
			return visitChanged()
		}
		start := in.Start.UTC().Truncate(time.Microsecond)
		end := start.Add(time.Duration(minutes) * time.Minute)
		if !end.Before(until) {
			return visitChanged()
		}
		raw, err := json.Marshal([]any{id, old, worker, in.Version + 1, start, end, in.Detail})
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, "UPDATE artisan_return_visits SET state='SUPERSEDED' WHERE booking_id=$1 AND state='PENDING'", id); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `INSERT INTO artisan_return_visits(booking_id,version,prior_slot,starts_at,ends_at,digest,state)
 SELECT $1,$2,$3,$4,$5,$6,'PENDING' WHERE $4::timestamptz>clock_timestamp() AND NOT EXISTS(SELECT FROM artisan_service_slots WHERE worker_id=$7 AND closed_at IS NULL AND starts_at<$5 AND ends_at>$4)`, id, in.Version+1, old, start, end, security.SHA256Hex(raw), worker)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return visitChanged()
		}
		return nil
	}
	var start, end time.Time
	err = tx.QueryRow(ctx, `SELECT starts_at,ends_at FROM artisan_return_visits WHERE booking_id=$1 AND prior_slot=$2 AND version=$3 AND digest=$4 AND state='PENDING' FOR UPDATE`, id, old, in.Version, in.Digest).Scan(&start, &end)
	if errors.Is(err, pgx.ErrNoRows) {
		return visitChanged()
	}
	if err != nil {
		return err
	}
	if action == "decline-return" {
		_, err = tx.Exec(ctx, "UPDATE artisan_return_visits SET state='DECLINED' WHERE digest=$1", in.Digest)
		return err
	}
	if !end.Before(until) {
		return visitChanged()
	}
	next := ids.New()
	tag, err := tx.Exec(ctx, `INSERT INTO artisan_service_slots(id,service_id,service_version,worker_id,region,zone,starts_at,ends_at)
 SELECT $1,service_id,service_version,worker_id,region,zone,$2,$3 FROM artisan_service_slots WHERE id=$4 AND $2::timestamptz>clock_timestamp()
 AND NOT EXISTS(SELECT FROM artisan_worker_shifts sh JOIN artisan_worker_checks wc ON wc.id=sh.qualification_id JOIN provider_staff ps ON ps.id=wc.membership_id
 WHERE ps.account_id=$5 AND ps.state='ACTIVE' AND sh.withdrawn_at IS NULL AND sh.starts_at<$3 AND sh.ends_at>$2)
 AND NOT EXISTS(SELECT FROM artisan_service_slots WHERE worker_id=$5 AND closed_at IS NULL AND starts_at<$3 AND ends_at>$2)`, next, start, end, old, worker)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return visitChanged()
	}
	if _, err = tx.Exec(ctx, "UPDATE artisan_return_visits SET state='ACCEPTED',replacement_slot=$1 WHERE digest=$2", next, in.Digest); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, "UPDATE artisan_service_bookings SET slot_id=$1 WHERE id=$2", next, id)
	return err
}
