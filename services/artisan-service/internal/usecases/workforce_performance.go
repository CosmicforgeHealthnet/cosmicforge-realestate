package usecases

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
)

// Aggregate before joining the two sources. One returned and one corrected
// timesheet are two reviews of one assignment, not two completed visits.
func (s *svc) fieldPerformance(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var out json.RawMessage
	err = s.rt.Pool.QueryRow(r.Context(), `WITH staff AS (
 SELECT g.id FROM provider_staff g
 JOIN provider_workspaces w ON w.id=g.workspace_id AND w.closed_at IS NULL AND w.legal_type='BUSINESS'
 JOIN domain_accounts a ON a.id=$2 AND a.status='ACTIVE' AND a.email_verified_at IS NOT NULL
 WHERE g.id=$1 AND g.state='ACTIVE' AND 'ARTISAN_FIELD'=ANY(g.permissions)
 AND (g.account_id=a.id OR w.created_by=a.id)
 ), assignments AS (
 SELECT ca.id,ca.lead_worker,ca.arrived_at,ca.departed_at,ca.released_at,t.starts_at,t.ends_at,b.state
 FROM staff g JOIN artisan_worker_checks q ON q.membership_id=g.id
 JOIN artisan_worker_shifts sh ON sh.qualification_id=q.id
 JOIN artisan_crew_assignments ca ON ca.shift_id=sh.id
 JOIN artisan_service_slots t ON t.id=ca.slot_id
 JOIN artisan_service_bookings b ON b.id=ca.booking_id
 WHERE t.starts_at>=now()-interval '720 hours' AND t.starts_at<=now()
 AND (ca.arrived_at IS NOT NULL OR (ca.released_at IS NULL AND b.slot_id=ca.slot_id AND b.state='CONFIRMED'))
 ), attendance AS (
 SELECT count(*) assignments,count(*) FILTER(WHERE lead_worker) lead_assignments,
 count(arrived_at) arrivals,count(departed_at) departures,
 count(*) FILTER(WHERE arrived_at IS NULL AND ends_at<=now()) ended_without_arrival
 FROM assignments
 ), reviews AS (
 SELECT count(*) FILTER(WHERE t.state='RETURNED') returned_submissions,
 count(*) FILTER(WHERE t.state='SUBMITTED') pending_submissions,
 count(*) FILTER(WHERE t.state='APPROVED') approved_timesheets,
 coalesce(sum(t.worked_seconds) FILTER(WHERE t.state='APPROVED'),0) approved_seconds
 FROM assignments x JOIN artisan_timesheets t ON t.assignment_id=x.id
 )
 SELECT jsonb_build_object('membership_id',g.id,'window_hours',720,'as_of',now(),
 'attendance',to_jsonb(a),'reviews',to_jsonb(v))
 FROM staff g CROSS JOIN attendance a CROSS JOIN reviews v`, id, domainkit.ActorID(r.Context())).Scan(&out)
	if errors.Is(err, pgx.ErrNoRows) {
		err = missingStaff()
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, http.StatusOK, out)
}
