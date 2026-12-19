package customer

import (
	"context"
	"errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
	"slices"
)

func queueClaim(ctx context.Context, tx pgx.Tx, e events.Envelope) error {
	var in struct {
		ID      ids.ID
		State   string
		Version int64
	}
	if e.AggregateType != "insurance_claim" || e.AggregateID.ValidateV7() != nil || e.EventID.ValidateV7() != nil || e.OccurredAt.IsZero() || e.DecodePayload(&in) != nil || in.ID != e.AggregateID || in.Version < 1 || !slices.Contains([]string{"OPEN", "EXTERNAL_ACTIVATION_PENDING", "REFERRED", "INSPECTION", "REPAIR", "REPLACEMENT", "DECLINED", "AWAITING_PAYMENT_CONFIRMATION", "SETTLED", "AWAITING_CONFIRMATION", "DISPUTED", "FULFILLED"}, in.State) {
		return events.Permanent(errors.New("invalid claim hint"))
	}
	_, err := tx.Exec(ctx, `INSERT INTO customer_provider_alerts(event_id,resource_id,event_type,kind,claim_version,claim_state,expires_at)
 SELECT $1,$2,$3,'CLAIM',$4,$5,least(now(),$6::timestamptz)+interval '24 hours'
 WHERE $6::timestamptz>now()-interval '24 hours' AND $6::timestamptz<now()+interval '1 minute'
 ON CONFLICT(event_id) DO NOTHING`, e.EventID, in.ID, e.EventType, in.Version, in.State, e.OccurredAt)
	return err
}

// Resolve the current claimant on every attempted send. Provider-only cases
// and superseded updates must never create a Marketplace notification.
func (s *svc) deliverClaim(ctx context.Context, t appointmentTask) error {
	var out struct {
		Data struct {
			ID      ids.ID
			Event   ids.ID `json:"event_id"`
			State   string
			Version int64
			Buyer   *ids.ID `json:"buyer_ref"`
		}
	}
	if err := s.deps.Artisans.Do(ctx, httpx.Request{Method: "GET", Path: "/internal/v1/vendor-artisan/insurance/claims/" + t.Resource.String() + "/notice"}, &out); err != nil {
		return nil
	}
	d := out.Data
	if d.ID != t.Resource || t.ClaimVersion == nil || t.ClaimState == nil || d.Version < *t.ClaimVersion {
		return nil
	}
	if d.Version > *t.ClaimVersion {
		return s.appointmentDecision(ctx, t, "INACTIVE", nil)
	}
	if d.Event != t.Event || d.State != *t.ClaimState {
		return nil
	}
	if d.Buyer == nil || d.Buyer.ValidateV7() != nil {
		return s.appointmentDecision(ctx, t, "INACTIVE", nil)
	}
	tag, err := s.rt.Pool.Exec(ctx, `UPDATE customer_provider_alerts SET buyer_id=$3
 WHERE event_id=$1 AND attempts=$2 AND state='PENDING' AND expires_at>clock_timestamp()
 AND (buyer_id IS NULL OR buyer_id=$3) AND EXISTS(SELECT FROM domain_accounts WHERE id=$3 AND status='ACTIVE')`, t.Event, t.Attempts, *d.Buyer)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return s.appointmentDecision(ctx, t, "INACTIVE", nil)
	}
	if s.deps.Notifications == nil {
		return nil
	}
	t.Buyer = d.Buyer
	return s.sendAppointment(ctx, t)
}
