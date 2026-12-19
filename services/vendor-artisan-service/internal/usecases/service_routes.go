package usecases

import (
	"net/http"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/artisan/scheduling"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

type routeVisit struct {
	ID      ids.ID     `json:"booking_id"`
	Version int64      `json:"version"`
	From    *time.Time `json:"earliest_start,omitempty"`
	Until   *time.Time `json:"latest_end,omitempty"`
}

// Read the owner's eligible stops and unavailable periods in one snapshot.
// Unselected slots, shifts and leave block planning without disclosing details.
const dayPlanQuery = `WITH calendar AS (
 SELECT CASE WHEN b.id IS NOT NULL AND s.workspace_id=$2 AND b.state='CONFIRMED' AND b.visit_state='SCHEDULED'
 AND b.accepted_at IS NOT NULL AND t.starts_at>now() AND t.starts_at>=$3 AND t.ends_at<=$4
 AND EXISTS(SELECT FROM provider_workspace_memberships m JOIN provider_role_grants g ON g.workspace_id=m.workspace_id
 JOIN provider_category_grants cg ON cg.role_id=g.id AND cg.state='ACTIVE'
 JOIN artisan_service_reviews v ON v.category_case_id=cg.category_case_id AND v.service_id=t.service_id AND v.version=t.service_version
 JOIN provider_eligibility_reviews e ON e.category_case_id=cg.category_case_id AND e.state='APPROVED' AND e.expires_at>t.ends_at
 WHERE m.account_id=t.worker_id AND m.workspace_id=s.workspace_id AND m.membership='OWNER' AND g.role='ARTISAN' AND g.state='ACTIVE')
 THEN b.id END AS booking_id,b.version,t.starts_at,t.ends_at,t.region,
 (EXISTS(SELECT FROM artisan_job_requests j WHERE j.booking_id=b.id AND j.demand ? 'urgent')
 OR EXISTS(SELECT FROM artisan_crew_assignments ca WHERE ca.booking_id=b.id AND ca.released_at IS NULL)) locked
 FROM artisan_service_slots t JOIN artisan_services s ON s.id=t.service_id
 LEFT JOIN artisan_service_bookings b ON b.slot_id=t.id AND b.id=ANY($5::uuid[])
 WHERE t.worker_id=$1 AND t.closed_at IS NULL AND t.starts_at<$4 AND t.ends_at>$3
 UNION ALL SELECT NULL,NULL,l.starts_at,l.ends_at,NULL,true FROM artisan_worker_leave l
 WHERE l.worker_id=$1 AND l.cancelled_at IS NULL AND l.starts_at<$4 AND l.ends_at>$3
 UNION ALL SELECT NULL,NULL,sh.starts_at,sh.ends_at,NULL,true FROM artisan_worker_shifts sh
 JOIN artisan_worker_checks q ON q.id=sh.qualification_id JOIN provider_staff g ON g.id=q.membership_id
 WHERE g.account_id=$1 AND g.state='ACTIVE' AND sh.withdrawn_at IS NULL AND sh.starts_at<$4 AND sh.ends_at>$3
 )
 SELECT booking_id,coalesce(version,0),starts_at,ends_at,coalesce(region,''),locked FROM calendar
 ORDER BY starts_at,booking_id LIMIT 65`

func (s *svc) suggestServiceRoute(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	var in struct {
		Workspace ids.ID       `json:"workspace_id"`
		Day       string       `json:"day"`
		Zone      string       `json:"time_zone"`
		Minutes   int          `json:"transfer_minutes"`
		Visits    []routeVisit `json:"visits"`
	}
	fail := func(e error) { domainkit.Fail(w, r, e) }
	if err := httpx.DecodeJSON(w, r, &in, 8192); err != nil {
		fail(err)
		return
	}
	bad := apperrors.InvalidRequest("Choose a local day, a regional transfer allowance and two to eight distinct accepted visits. Optional planning windows must include the original slot.")
	if in.Workspace.ValidateV7() != nil || len(in.Visits) < 2 || len(in.Visits) > 8 || in.Minutes < 0 || in.Minutes > 180 || in.Zone == "" || in.Zone == "Local" || len(in.Zone) > 64 {
		fail(bad)
		return
	}
	loc, err := time.LoadLocation(in.Zone)
	if err != nil {
		fail(bad)
		return
	}
	start, err := time.ParseInLocation(time.DateOnly, in.Day, loc)
	if err != nil {
		fail(bad)
		return
	}
	end := start.AddDate(0, 0, 1)
	requested := map[ids.ID]routeVisit{}
	var selected []ids.ID
	for _, v := range in.Visits {
		if _, ok := requested[v.ID]; ok || v.ID.ValidateV7() != nil || v.Version < 1 || (v.From == nil) != (v.Until == nil) ||
			v.From != nil && (v.From.Before(start) || v.Until.After(end) || !v.Until.After(*v.From) || !v.From.After(s.rt.Now())) {
			fail(bad)
			return
		}
		requested[v.ID] = v
		selected = append(selected, v.ID)
	}
	ctx := r.Context()
	rows, err := s.rt.Pool.Query(ctx, dayPlanQuery, domainkit.ActorID(ctx), in.Workspace, start, end, selected)
	if err != nil {
		fail(err)
		return
	}
	type block struct {
		ID         *ids.ID
		Version    int64
		Start, End time.Time
		Region     string
		Locked     bool
	}
	blocks, err := pgx.CollectRows(rows, pgx.RowToStructByPos[block])
	if err != nil {
		fail(err)
		return
	}
	if len(blocks) > 64 {
		fail(slotChanged())
		return
	}
	var visits []scheduling.Visit
	var booked []routeVisit
	var busy []scheduling.Interval
	for _, b := range blocks {
		span := scheduling.Interval{Start: b.Start, End: b.End}
		if b.ID == nil {
			busy = append(busy, span)
			continue
		}
		v := requested[*b.ID]
		if b.Version != v.Version || b.Locked && v.From != nil {
			fail(slotChanged())
			return
		}
		option := scheduling.Visit{Interval: span, Region: b.Region, Earliest: b.Start, Latest: b.End}
		if v.From != nil {
			if v.From.After(b.Start) || v.Until.Before(b.End) {
				fail(bad)
				return
			}
			option.Earliest = *v.From
			option.Latest = *v.Until
		}
		visits = append(visits, option)
		booked = append(booked, v)
	}
	if len(booked) != len(requested) {
		fail(missingBooking())
		return
	}
	plan, ok := scheduling.Suggest(visits, busy, time.Duration(in.Minutes)*time.Minute)
	if !ok {
		fail(apperrors.Conflict("ROUTE_UNAVAILABLE", "No sequence fits those planning windows and transfer times."))
		return
	}
	original := 0
	for i := 1; i < len(visits); i++ {
		if visits[i-1].Region != visits[i].Region {
			original++
		}
	}
	var stops []map[string]any
	for _, point := range plan.Stops {
		v, b := visits[point.Index], booked[point.Index]
		stops = append(stops, map[string]any{"booking_id": b.ID, "version": b.Version, "region": v.Region, "booked_start": v.Start.UTC(),
			"suggested_start": point.Start.UTC(), "suggested_end": point.Start.Add(v.End.Sub(v.Start)).UTC(), "requires_reschedule": !point.Start.Equal(v.Start)})
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"advisory_only": true, "day": in.Day, "time_zone": in.Zone, "transfer_minutes": in.Minutes,
		"booked_region_changes": original, "suggested_region_changes": plan.Transfers, "stops": stops})
}
