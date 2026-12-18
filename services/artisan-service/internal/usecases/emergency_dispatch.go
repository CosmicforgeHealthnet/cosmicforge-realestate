package usecases

import (
	"context"
	"errors"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

// A dispatch estimate never asserts that someone is already travelling.
// Reconstruct current authorization from the accepted booking and approved
// changes, leaving draft estimates and declined changes out of that total.
const dispatchColumn = `, CASE WHEN j.demand ? 'urgent' THEN jsonb_build_object(
 'cap_minor',(SELECT cap_minor FROM artisan_emergency_caps c WHERE c.booking_id=j.booking_id ORDER BY version DESC LIMIT 1),
 'respond_by',least(j.created_at+interval '15 minutes',(j.demand->>'deadline')::timestamptz),
 'visit_state',(SELECT CASE WHEN b.state='CANCELLED' THEN 'CANCELLED' ELSE b.visit_state END FROM artisan_service_bookings b WHERE b.id=j.booking_id),
 'report_digest',(SELECT b.report_digest FROM artisan_service_bookings b WHERE b.id=j.booking_id),
 'safety_stop',EXISTS(SELECT FROM artisan_work_stops s WHERE s.booking_id=j.booking_id AND s.cleared_at IS NULL),
 'approved_minor',(SELECT (b.snapshot->'quote'->>'total_minor')::bigint+coalesce(
 (SELECT sum(c.addition_minor) FROM artisan_job_changes c WHERE c.booking_id=b.id AND c.state='APPROVED'),0)
 FROM artisan_service_bookings b WHERE b.id=j.booking_id AND b.state='CONFIRMED'),
 'payment_state',(SELECT p.state FROM artisan_booking_payments p WHERE p.booking_id=j.booking_id ORDER BY created_at DESC LIMIT 1),
 'follow_up_request_id',(SELECT n.id FROM artisan_job_requests n WHERE n.buyer_ref=j.buyer_ref AND n.demand->>'follow_up_booking_id'=j.booking_id::text ORDER BY n.id DESC LIMIT 1)
 ) END `

const publicEmergencyGuidance = "If anyone is in immediate danger, contact local public emergency services now. Do not wait for a trade appointment."

func describeDispatch(j *domainkit.JobRequest, now time.Time) {
	d := j.Dispatch
	if d == nil || j.Demand.Urgent == nil {
		return
	}
	d.Guidance = publicEmergencyGuidance
	if d.Cap == 0 {
		d.Cap = j.Demand.Budget
	}
	d.Callout = j.Demand.Urgent.Callout
	switch {
	case d.Stopped:
		d.Escalation = "SAFETY_STOP"
	case d.Visit == "NO_SHOW" || d.Visit == "ACCESS_DENIED" || d.Visit == "CANCELLED":
		d.Escalation = d.Visit
	case j.State == "DECLINED" || j.State == "WITHDRAWN":
		d.Escalation = j.State
	case j.State == "EXPIRED" || j.State == "OPEN" && !now.Before(d.RespondBy):
		d.Escalation = "RESPONSE_TIMEOUT"
		if len(j.Quotes) > 0 {
			d.Escalation = "QUOTE_EXPIRED"
		}
	case len(j.Quotes) > 0 && (j.State == "QUOTED" || j.State == "ACCEPTED" && d.Visit == "SCHEDULED"):
		q := j.Quotes[0]
		if j.State == "QUOTED" && !now.Before(q.Until) {
			d.Escalation = "QUOTE_EXPIRED"
		} else if !now.Before(q.Start) {
			d.Escalation = "CHECK_ARRIVAL"
		} else {
			d.ETA = &q.Start
			d.Source = "PROVIDER_ESTIMATE"
		}
	}
}

// The original spend cap is exhausted when the intervention is accepted.
// A new quote must belong to this buyer and the same provider trade.
func lockEmergencyFollowUp(ctx context.Context, tx pgx.Tx, in domainkit.BuyerDemand) error {
	if in.FollowUp == nil {
		return nil
	}
	if in.FollowUp.ValidateV7() != nil || in.Urgent != nil {
		return jobChanged()
	}
	var parent ids.ID
	e := tx.QueryRow(ctx, `SELECT b.id FROM artisan_service_bookings b
 JOIN artisan_job_requests j ON j.booking_id=b.id AND j.buyer_ref=b.buyer_ref AND j.state='ACCEPTED'
 JOIN artisan_services old ON old.id=j.service_id JOIN artisan_services offered ON offered.id=$3 AND offered.workspace_id=old.workspace_id AND offered.service_type_id=old.service_type_id
 WHERE b.id=$1 AND b.buyer_ref=$2 AND b.state='CONFIRMED' AND b.visit_state='COMPLETED' AND b.report_digest IS NOT NULL
 AND j.demand ? 'urgent' AND j.demand->>'region'=$4 AND j.demand->>'property_type'=$5 FOR UPDATE OF b`, *in.FollowUp, in.Buyer, in.Service, in.Region, in.Property).Scan(&parent)
	if errors.Is(e, pgx.ErrNoRows) {
		return missingJob()
	}
	if e != nil {
		return e
	}
	var busy bool
	e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM artisan_job_requests WHERE buyer_ref=$1 AND demand->>'follow_up_booking_id'=$2
 AND state IN ('OPEN','ASSESSED','QUOTED','ACCEPTED'))`, in.Buyer, parent.String()).Scan(&busy)
	if e == nil && busy {
		return jobChanged()
	}
	return e
}
