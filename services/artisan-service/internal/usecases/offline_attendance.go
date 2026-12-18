package usecases

import (
	"context"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

func attendanceNote(kind string) bool { return kind == "CHECK_IN" || kind == "CHECK_OUT" }

// Observations cannot become check-ins, code uses or billable time. A live
// action later links a single matching observation to its own server time.
func allowObservation(ctx context.Context, tx pgx.Tx, f siteAccess, kind string, at time.Time) error {
	var ok bool
	err := tx.QueryRow(ctx, `SELECT $2::timestamptz>=t.starts_at AND $2<t.ends_at AND
  CASE WHEN $3='CHECK_IN' THEN
   CASE WHEN $4::boolean THEN $5='SCHEDULED'
    ELSE $5 IN ('CHECKED_IN','WORKING','PAUSED') AND ca.id IS NOT NULL AND ca.arrived_at IS NULL END
  ELSE $5 IN ('CHECKED_IN','WORKING','PAUSED','REWORK') AND
   (($4 AND $6::uuid IS NULL) OR (ca.arrived_at IS NOT NULL AND $2>=ca.arrived_at AND ca.departed_at IS NULL)) END
 FROM artisan_service_slots t LEFT JOIN artisan_crew_assignments ca ON ca.id=$6 AND ca.slot_id=t.id AND ca.released_at IS NULL
 WHERE t.id=$1`, f.Slot, at, kind, f.Lead, f.State, f.Assignment).Scan(&ok)
	if err != nil {
		return err
	}
	if !ok {
		return visitChanged()
	}
	return nil
}

func (s *svc) attendanceEvents(ctx context.Context, tx pgx.Tx, action, query string, args ...any) error {
	rows, err := tx.Query(ctx, query, args...)
	if err != nil {
		return err
	}
	reports, err := pgx.CollectRows(rows, pgx.RowTo[ids.ID])
	if err != nil {
		return err
	}
	for _, report := range reports {
		if err = s.fieldEvent(ctx, tx, report, action); err != nil {
			return err
		}
	}
	return nil
}

// Run only inside the successful live attendance transaction. For a lead
// visit the booking is already locked and currentLead has been checked.
// A crew member's transaction supplies its exact assignment instead.
func (s *svc) matchAttendance(ctx context.Context, tx pgx.Tx, booking ids.ID, assignment *ids.ID, kind string) error {
	actor := domainkit.ActorID(ctx)
	if assignment == nil {
		if err := tx.QueryRow(ctx, `SELECT (SELECT ca.id FROM artisan_crew_assignments ca WHERE ca.booking_id=b.id AND ca.slot_id=b.slot_id AND ca.lead_worker AND ca.released_at IS NULL) FROM artisan_service_bookings b WHERE b.id=$1`, booking).Scan(&assignment); err != nil {
			return err
		}
		if kind == "CHECK_IN" {
			if err := s.attendanceEvents(ctx, tx, "MATCHED", `INSERT INTO artisan_arrival_decisions(report_id,status)
 SELECT r.report_id,'MATCHED' FROM artisan_arrival_reports r JOIN artisan_service_bookings b ON b.id=r.booking_id AND b.slot_id=r.slot_id
 WHERE r.booking_id=$1 AND r.worker_id=$2 AND r.assignment_id IS NOT DISTINCT FROM $3::uuid AND r.report_id IS NOT NULL
 ON CONFLICT DO NOTHING RETURNING report_id`, booking, actor, assignment); err != nil {
				return err
			}
		}
	}
	return s.attendanceEvents(ctx, tx, "MATCHED", `WITH current_device AS (SELECT g.id FROM artisan_field_grants g JOIN artisan_service_bookings b ON b.id=g.booking_id AND b.slot_id=g.slot_id
 WHERE g.booking_id=$1 AND g.actor_id=$2 AND g.assignment_id IS NOT DISTINCT FROM $3::uuid AND g.revoked_at IS NULL AND g.expires_at>clock_timestamp() FOR SHARE OF g)
 UPDATE artisan_field_records r SET status='MATCHED',decided_at=clock_timestamp() FROM current_device g WHERE r.grant_id=g.id AND r.status='PENDING' AND r.kind=$4 RETURNING r.id`, booking, actor, assignment, kind)
}

func (s *svc) dismissAttendance(ctx context.Context) error {
	return database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.attendanceEvents(ctx, tx, "DISMISSED", `INSERT INTO artisan_arrival_decisions(report_id,status)
 SELECT r.report_id,'DISMISSED' FROM artisan_arrival_reports r JOIN artisan_service_bookings b ON b.id=r.booking_id
 JOIN artisan_service_slots t ON t.id=r.slot_id
 WHERE r.report_id IS NOT NULL AND NOT EXISTS(SELECT FROM artisan_arrival_decisions d WHERE d.report_id=r.report_id)
 AND (b.slot_id<>r.slot_id OR b.state<>'CONFIRMED' OR b.visit_state<>'SCHEDULED' OR t.ends_at<=clock_timestamp()
 OR r.worker_id IS DISTINCT FROM `+currentLead+` OR r.assignment_id IS DISTINCT FROM (SELECT ca.id FROM artisan_crew_assignments ca WHERE ca.booking_id=b.id AND ca.slot_id=r.slot_id AND ca.lead_worker AND ca.released_at IS NULL))
 ORDER BY r.report_id LIMIT 100 ON CONFLICT DO NOTHING RETURNING report_id`); err != nil {
			return err
		}
		return s.attendanceEvents(ctx, tx, "DISMISSED", `UPDATE artisan_field_records SET status='DISMISSED',decided_at=clock_timestamp(),reason='The device grant ended before live confirmation.'
 WHERE id IN (SELECT r.id FROM artisan_field_records r JOIN artisan_field_grants g ON g.id=r.grant_id
 WHERE r.status='PENDING' AND g.revoked_at IS NOT NULL ORDER BY r.id LIMIT 100 FOR UPDATE OF r SKIP LOCKED)
 RETURNING id`)
	})
}
