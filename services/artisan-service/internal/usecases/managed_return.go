package usecases

import (
	"context"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

func bindReturnAllocation(ctx context.Context, tx pgx.Tx, claim, delivery ids.ID, g domainkit.ManagedGrant) error {
	proof := g.Origin
	if proof == nil || proof.ProtectedAllocation == nil {
		return nil
	}
	if g.Terms.Claim != "RETURN" || proof.ProtectedAllocation.ValidateV7() != nil || g.Terms.Original == nil {
		return staleManaged()
	}
	var i domainkit.SupplyInvoice
	var variant ids.ID
	e := tx.QueryRow(ctx, `SELECT i.invoice,(s.snapshot->>'variant_id')::uuid FROM managed_supply_invoices i
 JOIN managed_supply_requests s ON s.id=i.request_id
 WHERE i.request_id=$1 AND i.delivery_id=$2`, proof.Order, delivery).Scan(&i, &variant)
	if e != nil {
		return managedError(e)
	}
	if i.ComputeDigest() != i.Digest || i.Amount <= 0 || i.Currency != "NGN" || i.Order != proof.Order || i.Command != *g.Terms.Original ||
		i.SourceDigest != proof.Digest || i.Delivery != g.Terms.Delivery || variant.ValidateV7() != nil {
		return staleManaged()
	}
	req := refundRequest{Return: claim, Quote: i.Command, Allocation: *proof.ProtectedAllocation, Order: i.Order, Variant: variant, Amount: i.Amount}
	req.Digest = domainkit.SupplyReturnDigest(req.Return, req.Quote, req.Allocation, req.Order, variant, req.Amount, i.Digest, i.Delivery)
	_, e = tx.Exec(ctx, "INSERT INTO managed_supply_returns(return_id,original_id,request) VALUES($1,$2,$3)", claim, i.Order, req)
	return e
}

// Reconcile independently of the physical claim. Neither a closed claim nor
// an admin decision records cash movement without a signed Payment outcome.
func (s *svc) recordSupplyRefund(ctx context.Context, req refundRequest, seq int64, obs refundObservation) error {
	if !validRefundObservation(req, obs) || (obs.Refunded > 0 && obs.Decision != "APPROVED") ||
		(obs.State == "DECLINED") != (obs.Decision == "DECLINED") {
		return returnConflict()
	}
	_, e := s.rt.Pool.Exec(ctx, `WITH updated AS(
 UPDATE managed_supply_returns SET acknowledged_at=coalesce(acknowledged_at,now()),refunded_minor=$3,state=$4,
 reconcile_at=now()+CASE WHEN $4='PENDING_PAYMENT' THEN interval '1 minute' ELSE interval '1 hour' END
 WHERE return_id=$1 AND observation=$2 AND request=$5::jsonb RETURNING return_id,observation)
 INSERT INTO managed_supply_return_history(return_id,observation,result)
 SELECT return_id,observation,$6::jsonb FROM updated u WHERE
 (SELECT h.result FROM managed_supply_return_history h WHERE h.return_id=u.return_id ORDER BY observation DESC LIMIT 1) IS DISTINCT FROM $6::jsonb
 ON CONFLICT DO NOTHING`, req.Return, seq, obs.Refunded, obs.State, req, obs)
	return e
}
