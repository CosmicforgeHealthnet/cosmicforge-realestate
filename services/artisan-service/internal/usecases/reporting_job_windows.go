package usecases

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5"
)

// A quote is not a slot reservation. Test the next seven days at hourly
// starts against the service's published duration and existing staff grants.
// Only the company owner can see a request ID. Never store staff identity,
// credentials, property details, access instructions or a dispatch decision.
func suggestCrewWindows(ctx context.Context, tx pgx.Tx, f reportFilters, result json.RawMessage) (json.RawMessage, error) {
	var updated json.RawMessage
	err := tx.QueryRow(ctx, `WITH offers AS (
 SELECT s.id,s.version,cg.category_key,w.created_by,
 (v.payload#>>'{attributes,duration_minutes}')::integer minutes,
 greatest(1,(v.payload#>>'{attributes,crew_size}')::integer) required
 `+publishedServiceAccess+` AND w.id=$1 AND w.legal_type='BUSINESS' AND ($2='' OR cg.category_key=$2)
 AND v.payload->>'mode'='QUOTE'
 ), jobs AS (
 SELECT j.id,j.demand->>'region' region,(j.demand->>'deadline')::timestamptz deadline,
 o.created_by,o.required,o.minutes,o.category_key
 FROM artisan_job_requests j JOIN offers o ON o.id=j.service_id AND o.version=j.service_version
 WHERE j.created_at>=$3 AND j.created_at<$4 AND j.state IN ('OPEN','ASSESSED') AND j.booking_id IS NULL
 AND NOT (j.demand ? 'urgent') AND (j.demand->>'deadline')::timestamptz>now()
 AND o.minutes BETWEEN 1 AND 1440 AND o.required BETWEEN 1 AND 20
 ORDER BY (j.demand->>'deadline')::timestamptz,j.id LIMIT 25
 ), candidates AS MATERIALIZED (
 SELECT sh.id,sh.starts_at,sh.ends_at,sh.region,q.category_key,g.account_id,v.expires_at
 `+shiftFrom+` WHERE g.workspace_id=$1 AND ($2='' OR q.category_key=$2)
 AND sh.ends_at>now() AND sh.starts_at<now()+interval '7 days'
 ), matches AS (
 SELECT j.id,j.required,j.minutes,slot.start_at,slot.available
 FROM jobs j CROSS JOIN LATERAL (
 SELECT timepoint.start_at,eligible.available
 FROM generate_series(date_trunc('hour',now())+interval '1 hour',
 least(j.deadline,now()+interval '7 days')-make_interval(mins=>j.minutes),interval '1 hour') timepoint(start_at)
 CROSS JOIN LATERAL (SELECT count(DISTINCT c.account_id) available FROM candidates c
 WHERE c.category_key=j.category_key AND c.region=j.region AND c.starts_at<=timepoint.start_at
 AND c.ends_at>=timepoint.start_at+make_interval(mins=>j.minutes)
 AND c.expires_at>timepoint.start_at+make_interval(mins=>j.minutes)
 AND NOT EXISTS(SELECT FROM artisan_crew_assignments ca JOIN artisan_service_bookings b ON b.id=ca.booking_id AND b.slot_id=ca.slot_id AND b.state='CONFIRMED'
 JOIN artisan_service_slots t ON t.id=b.slot_id WHERE ca.shift_id=c.id AND ca.released_at IS NULL
 AND t.starts_at<timepoint.start_at+make_interval(mins=>j.minutes) AND t.ends_at>timepoint.start_at)) eligible
 WHERE eligible.available>=j.required
 AND NOT EXISTS(SELECT FROM artisan_service_slots t WHERE t.worker_id=j.created_by AND t.closed_at IS NULL
 AND t.starts_at<timepoint.start_at+make_interval(mins=>j.minutes) AND t.ends_at>timepoint.start_at)
 ORDER BY timepoint.start_at LIMIT 1
 ) slot
 )
 SELECT jsonb_set($5::jsonb,'{items}',($5::jsonb->'items')||coalesce(jsonb_agg(jsonb_build_object(
 'action','REVIEW_CREW_WINDOW','evidence',jsonb_build_object('request_id',id,'starts_at',start_at,'duration_minutes',minutes,
 'required_workers',required,'available_workers',available,'recheck_required',true)) ORDER BY start_at,id),'[]'::jsonb)) FROM matches`, f.Workspace, f.Category, f.From, f.Until, result).Scan(&updated)
	return updated, err
}
