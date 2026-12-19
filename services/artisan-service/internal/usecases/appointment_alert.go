package usecases

import (
	"errors"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

// A broker message is a wakeup, never delivery authority. Resolve only
// actual outbox events and the current direct Marketplace booking.
func (s *svc) appointmentAlert(w http.ResponseWriter, r *http.Request) {
	caller, e := domainkit.RequireCaller(r.Context(), platform.MarketplaceService)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	scope := caller.Delegation
	if scope.ActorDomain != "" || scope.ActorID != ids.Nil || scope.OrganizationID != ids.Nil || scope.ActorSessionID != ids.Nil {
		domainkit.Fail(w, r, missingBooking())
		return
	}
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var v domainkit.AppointmentAlert
	e = s.rt.Pool.QueryRow(r.Context(), `WITH source AS (
 SELECT ev.*,d.booking_id AS delayed_booking,d.estimated_arrival,d.revision,d.booking_version,d.slot_id AS delay_slot
 FROM outbox_events ev LEFT JOIN artisan_visit_delays d ON ev.event_type='artisan.field.changed.v1' AND d.id=ev.aggregate_id
 WHERE ev.event_id=$1 AND ev.producer='artisan-service' AND ev.payload->>'id'=ev.aggregate_id::text AND ev.occurred_at>now()-interval '24 hours'
 )
 SELECT x.event_id,x.aggregate_id,x.event_type,CASE x.event_type
 WHEN 'artisan.crew.changed.v1' THEN x.payload->>'action'
 WHEN 'artisan.field.changed.v1' THEN 'DELAYED'
 WHEN 'artisan.visit.changed.v1' THEN b.visit_state
 ELSE x.payload->>'kind' END,
 b.id,b.buyer_ref,t.id,least(x.occurred_at+interval '24 hours',CASE
 WHEN x.delayed_booking IS NOT NULL THEN x.estimated_arrival
 WHEN x.event_type='artisan.crew.changed.v1' OR x.payload->>'kind'='DUE' THEN t.ends_at END)
 FROM source x JOIN artisan_service_bookings b ON b.id=coalesce(x.delayed_booking,x.aggregate_id)
 JOIN artisan_service_slots t ON t.id=b.slot_id AND t.closed_at IS NULL
 WHERE b.state='CONFIRMED' AND b.buyer_ref<>b.id `+marketplaceBooking+`
 AND NOT EXISTS(SELECT FROM artisan_job_requests j WHERE j.booking_id=b.id AND
 (EXISTS(SELECT FROM managed_supply_requests WHERE job_id=j.id) OR EXISTS(SELECT FROM project_supply_requests WHERE job_id=j.id)))
 AND CASE x.event_type
 WHEN 'artisan.crew.changed.v1' THEN x.aggregate_type='service_booking' AND x.payload->>'version'=b.version::text AND
  x.payload->>'action' IN ('ASSIGNED','REPLACED','RELEASED') AND b.visit_state='SCHEDULED' AND t.ends_at>now()
 WHEN 'artisan.field.changed.v1' THEN x.aggregate_type='field_record' AND x.payload->>'action'='DELAYED'
  AND x.delay_slot=t.id AND x.booking_version=b.version AND x.estimated_arrival>now() AND (`+delayProjection+`)->>'revision'=x.revision::text
 WHEN 'artisan.visit.changed.v1' THEN x.aggregate_type='service_visit' AND x.payload->>'version'=b.version::text AND
  x.payload->>'state'=b.visit_state AND b.visit_state IN ('CHECKED_IN','NO_SHOW','ACCESS_DENIED','SUBMITTED')
 WHEN 'artisan.occurrence.alert.v1' THEN x.aggregate_type='service_booking' AND x.payload->>'slot_id'=t.id::text
  AND b.visit_state='SCHEDULED' AND EXISTS(SELECT FROM artisan_occurrence_alerts oa
   JOIN artisan_service_contracts c ON c.id=b.contract_id
   WHERE oa.booking_id=b.id AND oa.slot_id=t.id AND oa.kind=x.payload->>'kind' AND
   ((oa.kind='DUE' AND c.state='ACTIVE' AND t.ends_at>now()) OR (oa.kind IN ('MISSED','SUSPENDED') AND t.ends_at<=now())))
 ELSE false END`, id).Scan(&v.Event, &v.Resource, &v.Topic, &v.Kind, &v.Booking, &v.Buyer, &v.Slot, &v.Until)
	if errors.Is(e, pgx.ErrNoRows) {
		e = missingBooking()
	}
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, http.StatusOK, v)
}
