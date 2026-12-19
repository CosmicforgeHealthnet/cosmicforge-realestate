package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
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
	reschedule := strings.HasSuffix(action, "-reschedule")
	if action == "propose-return" || action == "propose-reschedule" {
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
		tag, err := tx.Exec(ctx, `INSERT INTO artisan_return_visits(booking_id,version,prior_slot,starts_at,ends_at,digest,state,reschedule)
 SELECT $1,$2,$3,$4,$5,$6,'PENDING',$8 WHERE $4::timestamptz>clock_timestamp() AND NOT EXISTS(SELECT FROM artisan_worker_leave WHERE worker_id=$7 AND cancelled_at IS NULL AND starts_at<$5 AND ends_at>$4)
 AND NOT EXISTS(SELECT FROM artisan_service_slots WHERE worker_id=$7 AND closed_at IS NULL AND starts_at<$5 AND ends_at>$4)`, id, in.Version+1, old, start, end, security.SHA256Hex(raw), worker, reschedule)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return visitChanged()
		}
		return nil
	}
	var start, end time.Time
	err = tx.QueryRow(ctx, `SELECT starts_at,ends_at FROM artisan_return_visits WHERE booking_id=$1 AND prior_slot=$2 AND version=$3 AND digest=$4 AND state='PENDING' AND reschedule=$5 FOR UPDATE`, id, old, in.Version, in.Digest, reschedule).Scan(&start, &end)
	if errors.Is(err, pgx.ErrNoRows) {
		return visitChanged()
	}
	if err != nil {
		return err
	}
	if action == "decline-return" || action == "decline-reschedule" {
		_, err = tx.Exec(ctx, "UPDATE artisan_return_visits SET state='DECLINED' WHERE digest=$1", in.Digest)
		return err
	}
	if !end.Before(until) {
		return visitChanged()
	}
	// Serialise with the same account calendar used by shifts and leave.
	if _, err = tx.Exec(ctx, "SELECT id FROM domain_accounts WHERE id=$1 FOR UPDATE", worker); err != nil {
		return err
	}
	next := ids.New()
	tag, err := tx.Exec(ctx, `INSERT INTO artisan_service_slots(id,service_id,service_version,worker_id,region,zone,starts_at,ends_at)
 SELECT $1,service_id,service_version,worker_id,region,zone,$2,$3 FROM artisan_service_slots WHERE id=$4 AND $2::timestamptz>clock_timestamp()
 AND NOT EXISTS(SELECT FROM artisan_worker_shifts sh JOIN artisan_worker_checks wc ON wc.id=sh.qualification_id JOIN provider_staff ps ON ps.id=wc.membership_id
 WHERE ps.account_id=$5 AND ps.state='ACTIVE' AND sh.withdrawn_at IS NULL AND sh.starts_at<$3 AND sh.ends_at>$2)
 AND NOT EXISTS(SELECT FROM artisan_worker_leave WHERE worker_id=$5 AND cancelled_at IS NULL AND starts_at<$3 AND ends_at>$2)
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

// A new date requires approval by the original buyer. Keep the booking
// identity, signed price, original schedule and duration. Calendar release
// and invalidation of the old field access happen in the same transaction.
func (s *svc) moveOccurrence(ctx context.Context, tx pgx.Tx, id ids.ID, in domainkit.VisitInput, action string, until time.Time) error {
	var old, service ids.ID
	e := tx.QueryRow(ctx, `SELECT t.id,t.service_id FROM artisan_service_bookings b
 JOIN artisan_service_slots t ON t.id=b.slot_id JOIN artisan_service_contracts c ON c.id=b.contract_id AND c.state='ACTIVE'
 WHERE b.id=$1 AND b.state='CONFIRMED' AND t.starts_at>clock_timestamp() AND t.closed_at IS NULL
 AND coalesce((b.snapshot->'service'->>'crew_size')::int,0) BETWEEN 0 AND 1 AND NOT EXISTS(SELECT FROM artisan_crew_assignments ca WHERE ca.booking_id=b.id)
 AND NOT EXISTS(SELECT FROM provider_package_maintenance m WHERE m.contract_id=c.id)
 AND NOT EXISTS(SELECT FROM artisan_job_requests j WHERE j.booking_id=b.id)
 AND NOT EXISTS(SELECT FROM artisan_return_visits rv WHERE rv.replacement_slot=t.id AND NOT rv.reschedule)
 FOR SHARE OF c`, id).Scan(&old, &service)
	if errors.Is(e, pgx.ErrNoRows) {
		return visitChanged()
	}
	if e != nil {
		return e
	}
	if (action == "propose-reschedule") != (in.Start != nil) || action == "propose-reschedule" && in.Digest != "" || action != "propose-reschedule" && len(in.Digest) != 64 || in.Code != "" || in.Amount != 0 {
		return visitChanged()
	}
	if action != "decline-reschedule" {
		if e = checkOperatorAvailability(ctx, tx, id, nil, nil); e != nil {
			return e
		}
	}
	if e = returnVisit(ctx, tx, id, in, action, until); e != nil || action != "accept-reschedule" {
		return e
	}
	tag, e := tx.Exec(ctx, "UPDATE artisan_service_slots SET closed_at=clock_timestamp() WHERE id=$1 AND closed_at IS NULL AND starts_at>clock_timestamp()", old)
	if e != nil {
		return e
	}
	if tag.RowsAffected() != 1 {
		return visitChanged()
	}
	if e = releaseCrew(ctx, tx, id, "RESCHEDULED"); e != nil {
		return e
	}
	return s.slotEvent(ctx, tx, old, service, "CLOSED")
}
