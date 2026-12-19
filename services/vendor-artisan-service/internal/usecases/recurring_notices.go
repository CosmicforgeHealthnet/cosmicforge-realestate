package usecases

import (
	"context"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

// The outbox trigger queues the supervising owner. Bind that receipt and
// each active crew member to this slot so reassignment and rescheduling
// remain enforceable even during retries.
func (s *svc) notifyOccurrence(ctx context.Context, tx pgx.Tx, booking, slot ids.ID, kind string) error {
	ev, e := s.rt.Event(ctx, "artisan.occurrence.alert.v1", "service_booking", booking, map[string]any{"id": booking, "slot_id": slot, "kind": kind})
	if e != nil {
		return e
	}
	if e = s.rt.Outbox.Add(ctx, tx, ev); e != nil {
		return e
	}
	if _, e = tx.Exec(ctx, `UPDATE provider_activity_notices SET occurrence_booking=$2,occurrence_slot=$3,occurrence_kind=$4
 WHERE event_id=$1 AND template_key='artisan.provider_recurring'`, ev.EventID, booking, slot, kind); e != nil {
		return e
	}
	return syncOccurrenceCrew(ctx, tx, booking, kind)
}

// Reuse the slot's owner receipt when the supervisor assigns a crew after
// scheduling. Preserve all final receipts. Only an unsent notice can be
// rebound to the same worker's new assignment for the exact same slot.
func syncOccurrenceCrew(ctx context.Context, tx pgx.Tx, booking ids.ID, kind string) error {
	_, e := tx.Exec(ctx, `INSERT INTO provider_activity_notices(event_id,recipient_id,workspace_id,template_key,category,expires_at,
 occurrence_booking,occurrence_slot,occurrence_kind,crew_assignment_id)
 SELECT n.event_id,g.account_id,g.workspace_id,n.template_key,n.category,n.expires_at,b.id,b.slot_id,n.occurrence_kind,ca.id`+crewFrom+`
 JOIN artisan_service_bookings b ON b.id=ca.booking_id AND b.slot_id=ca.slot_id
 JOIN artisan_service_slots t ON t.id=b.slot_id
 JOIN artisan_services s ON s.id=t.service_id AND s.workspace_id=g.workspace_id
 JOIN provider_activity_notices n ON n.occurrence_booking=b.id AND n.occurrence_slot=b.slot_id AND n.workspace_id=s.workspace_id
 WHERE n.occurrence_booking=$1 AND n.occurrence_kind=$2 AND n.crew_assignment_id IS NULL AND n.expires_at>clock_timestamp()
 AND ca.departed_at IS NULL AND sh.ends_at>clock_timestamp()
 ORDER BY g.account_id,ca.id ON CONFLICT(event_id,recipient_id) DO UPDATE SET crew_assignment_id=excluded.crew_assignment_id
 WHERE provider_activity_notices.state='PENDING' AND provider_activity_notices.crew_assignment_id IS NOT NULL
 AND provider_activity_notices.occurrence_booking=excluded.occurrence_booking AND provider_activity_notices.occurrence_slot=excluded.occurrence_slot`, booking, kind)
	return e
}

// Recheck before attempting delivery. A crew assignment never authorizes
// general workspace notices, and a stale task cannot follow a new slot.
const noticeAuthority = ` AND (
 (n.crew_assignment_id IS NULL AND (n.workspace_id IS NULL OR n.renewal_kind='INSURANCE' OR EXISTS(
   SELECT FROM provider_workspace_memberships m WHERE m.workspace_id=n.workspace_id AND m.account_id=a.id AND m.membership='OWNER')))
 OR (n.crew_assignment_id IS NOT NULL AND EXISTS(
   SELECT 1 ` + crewFrom + ` WHERE ca.id=n.crew_assignment_id AND ca.departed_at IS NULL AND sh.ends_at>clock_timestamp()
   AND ca.booking_id=n.occurrence_booking AND ca.slot_id=n.occurrence_slot
   AND g.account_id=n.recipient_id AND g.workspace_id=n.workspace_id))
 )
 AND (n.occurrence_booking IS NULL OR EXISTS(
  SELECT FROM artisan_service_bookings b JOIN artisan_service_slots t ON t.id=b.slot_id
  JOIN artisan_services s ON s.id=t.service_id
  JOIN artisan_service_contracts c ON c.id=b.contract_id
  WHERE b.id=n.occurrence_booking AND t.id=n.occurrence_slot AND s.workspace_id=n.workspace_id
  AND b.state='CONFIRMED' AND t.closed_at IS NULL AND (n.occurrence_kind<>'DUE' OR
       (c.state='ACTIVE' AND b.visit_state='SCHEDULED' AND t.ends_at>clock_timestamp()))))`
