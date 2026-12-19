package usecases

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

// Availability is a calendar view, not permission to sell a slot. The hold
// still checks current publication, authority, stock-independent capacity
// and worker eligibility. No customer coordinates or entry details appear.
func (s *svc) serviceCalendar(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	ctx, q := r.Context(), r.URL.Query()
	workspace, err := ids.ParseV7(q.Get("workspace_id"))
	from, a := time.Parse(time.RFC3339, q.Get("from"))
	until, b := time.Parse(time.RFC3339, q.Get("until"))
	buffer := 0
	var c error
	if q.Has("transfer_minutes") {
		buffer, c = strconv.Atoi(q.Get("transfer_minutes"))
	}
	if err != nil || a != nil || b != nil || c != nil || buffer < 0 || buffer > 180 || !until.After(from) || until.Sub(from) > 32*24*time.Hour {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a workspace, an RFC3339 interval of at most 32 days and a transfer allowance of zero to 180 minutes."))
		return
	}
	actor := domainkit.ActorID(ctx)
	var member bool
	err = s.rt.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM provider_workspace_memberships m WHERE m.workspace_id=$1 AND m.account_id=$2 AND m.membership='OWNER')
 OR EXISTS(SELECT FROM provider_staff g WHERE g.workspace_id=$1 AND g.account_id=$2 AND g.state='ACTIVE' AND 'ARTISAN_FIELD'=ANY(g.permissions))`, workspace, actor).Scan(&member)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	if !member {
		domainkit.Fail(w, r, missingBooking())
		return
	}
	// The lead and staff grants are resolved in the same statement as the
	// slots. A staff account sees only current assignments, never open times.
	rows, err := s.rt.Pool.Query(ctx, `WITH agenda AS (
 SELECT t.id,t.service_id,t.starts_at,t.ends_at,t.region,t.zone,b.id AS booking_id,b.version,
 coalesce(b.state,'UNBOOKED') AS reservation,CASE WHEN b.state='CONFIRMED' THEN b.visit_state END AS visit,
 CASE WHEN b.state='CONFIRMED' THEN `+delayProjection+` END AS delay
 FROM artisan_service_slots t JOIN artisan_services s ON s.id=t.service_id
 LEFT JOIN artisan_service_bookings b ON b.slot_id=t.id AND (b.state='CONFIRMED' OR b.state='HELD' AND b.expires_at>now())
 WHERE s.workspace_id=$1 AND t.closed_at IS NULL AND t.starts_at<$4 AND t.ends_at>$3
 AND (EXISTS(SELECT FROM provider_workspace_memberships m WHERE m.workspace_id=s.workspace_id AND m.account_id=$2 AND m.membership='OWNER')
 OR b.state='CONFIRMED' AND EXISTS(SELECT 1 `+crewFrom+`
 WHERE ca.booking_id=b.id AND ca.slot_id=t.id AND g.workspace_id=s.workspace_id AND g.account_id=$2 AND ca.departed_at IS NULL AND sh.ends_at>now()))
 ORDER BY t.starts_at,t.id LIMIT 201
 ), path AS (
 SELECT id,lag(ends_at) OVER itinerary AS prior_end,lag(region) OVER itinerary AS prior_region
 FROM agenda WHERE reservation='CONFIRMED' WINDOW itinerary AS (ORDER BY starts_at,id)
 )
 SELECT jsonb_strip_nulls(jsonb_build_object('slot_id',a.id,'service_id',service_id,'starts_at',starts_at,'ends_at',ends_at,'time_zone',zone,
 'region',region,'reservation',reservation,'booking_id',booking_id,'version',version,'visit_state',visit,'delay',delay,
 'gap_minutes',floor(extract(epoch FROM starts_at-prior_end)/60)::integer,
 'transfer',CASE WHEN prior_end IS NULL THEN NULL WHEN starts_at<prior_end+make_interval(mins=>$5) THEN 'INSUFFICIENT_BUFFER'
 WHEN prior_region<>region THEN 'CHECK_TRAVEL' ELSE 'SAME_REGION' END))
 FROM agenda a LEFT JOIN path p ON p.id=a.id ORDER BY starts_at,a.id`, workspace, actor, from, until, buffer)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	items, err := pgx.CollectRows(rows, pgx.RowTo[json.RawMessage])
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	limited := len(items) > 200
	if limited {
		items = items[:200]
	}
	if items == nil {
		items = []json.RawMessage{}
	}
	domainkit.Data(w, 200, map[string]any{"items": items, "truncated": limited, "transfer_minutes": buffer})
}
