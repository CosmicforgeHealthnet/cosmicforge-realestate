package usecases

import (
	"context"
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

// The original accepted quote is immutable. A later spending limit is
// independent of both evidence-backed change approval and Payment consent.
const emergencyLimit = `coalesce((SELECT cap_minor FROM artisan_emergency_caps c WHERE c.booking_id=b.id ORDER BY c.version DESC LIMIT 1),
 (b.snapshot->'quote'->'demand'->>'budget_minor')::bigint,0)`

func raiseEmergencyLimit(ctx context.Context, tx pgx.Tx, id ids.ID, in domainkit.BuyerVisit) error {
	if !in.AuthorizeCap || in.PreviousCap < 1 || in.Cap <= in.PreviousCap || in.Cap > 9000000000000000 || len(in.Digest) != 64 || in.Amount != 0 || in.Code != "" || in.Start != nil || !signedBuyer(ctx, in.Buyer) {
		return visitChanged()
	}
	tag, err := tx.Exec(ctx, `INSERT INTO artisan_emergency_caps(booking_id,version,buyer_ref,booking_digest,previous_minor,cap_minor,reason)
 SELECT b.id,b.version+1,b.buyer_ref,b.digest,$4,$5,$6 FROM artisan_service_bookings b
 WHERE b.id=$1 AND b.buyer_ref=$2 AND b.digest=$3 AND b.state='CONFIRMED' AND b.visit_state='PAUSED'
 AND b.snapshot->'quote'->'demand' ? 'urgent' AND `+emergencyLimit+`=$4
 AND NOT EXISTS(SELECT FROM artisan_job_changes c WHERE c.booking_id=b.id AND c.state='PENDING')
 AND NOT EXISTS(SELECT FROM provider_mixed_checkouts x WHERE x.booking_id=b.id)`, id, in.Buyer, in.Digest, in.PreviousCap, in.Cap, strings.TrimSpace(in.Detail))
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return visitChanged()
	}
	return nil
}
