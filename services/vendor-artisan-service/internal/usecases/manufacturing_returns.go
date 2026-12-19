package usecases

import (
	"context"
	"errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/jackc/pgx/v5"
)

type factoryRefundReceipt struct {
	Version  int64  `json:"version"`
	Digest   string `json:"digest"`
	Quantity string `json:"quantity"`
	Batch    string `json:"batch"`
	Serial   string `json:"serial,omitempty"`
	Reason   string `json:"reason"`
}

// Only the workspace owner can accept the exact buyer filing. Keep the
// custom goods in separate quarantine, without reversing the original BOM,
// restocking them as vendor property or granting any payment authority.
func (s *svc) acceptCustomReturn(ctx context.Context, tx pgx.Tx, o factoryOrder, in *factoryRefundReceipt) (domainkit.Change, error) {
	if e := requireStaffStepUp(ctx, tx); e != nil {
		return domainkit.Change{}, e
	}
	if !validStockQuantity(in.Quantity, o.Unit) || !jobText(in.Reason) || len(in.Digest) != 64 {
		return domainkit.Change{}, apperrors.InvalidRequest("Supply the inspected quantity, reason and buyer return digest.")
	}
	var gross int64
	var count int
	e := tx.QueryRow(ctx, `WITH paid AS (
 UPDATE vendor_factory_advances SET next_check=now(),attempts=attempts+1
 WHERE order_id=$1 AND retired_at IS NULL
 RETURNING *)
 INSERT INTO vendor_factory_returns(order_id,lot_id,buyer_version,pending_version,received_by,amount_minor,installments)
 SELECT o.id,d.lot_id,o.version,o.version+1,$2,sum(a.amount_minor),count(*)
 FROM vendor_custom_orders o
 JOIN vendor_manufacturing_history f ON f.order_id=o.id AND f.version=o.version AND f.action='return' AND f.actor_ref=o.buyer_ref
 JOIN vendor_manufacturing_history q ON q.order_id=o.id AND q.version=o.quote_version
 JOIN vendor_factory_deliveries d ON d.order_id=o.id JOIN vendor_stock_lots l ON l.id=d.lot_id
 CROSS JOIN paid a
 WHERE o.id=$1 AND f.digest=$3 AND l.batch=$4 AND coalesce(l.serial,'')=$5
 AND d.qty=$6::text::numeric AND d.qty=o.qty AND l.owner_ref='CUSTOMER'
 GROUP BY o.id,d.lot_id,q.snapshot
 HAVING bool_and(a.allocation_ref IS NOT NULL AND a.refund_case IS NULL AND a.quote_digest=q.digest
 AND CASE a.phase WHEN 'DEPOSIT' THEN a.payment_id=o.id AND a.deposit_minor=(q.snapshot->>'deposit_minor')::bigint
 ELSE a.payment_id=o.balance_id AND a.deposit_minor=(q.snapshot->>'total_minor')::bigint-(q.snapshot->>'deposit_minor')::bigint END)
 AND sum(a.deposit_minor)=(q.snapshot->>'total_minor')::bigint
 RETURNING amount_minor,installments`, o.ID, domainkit.ActorID(ctx), in.Digest, in.Batch, in.Serial, in.Quantity).Scan(&gross, &count)
	if errors.Is(e, pgx.ErrNoRows) {
		return domainkit.Change{}, factoryConflict()
	}
	if e != nil {
		return domainkit.Change{}, e
	}
	return s.commitFactory(ctx, tx, o, "REFUND_PENDING", "return-refund", map[string]any{"receipt": in, "currency": "NGN", "amount_minor": gross, "installments": count, "custody": "QUARANTINED"}, false)
}

// Admin records a distinct maker/checker decision for each installment.
// Payment also has to report the same case, allocation and receipt digest.
// An unrelated dispute payment remains visible in invoices but cannot settle
// the return. Keep observing both installments after a successful refund.
func (s *svc) syncFactoryReturn(ctx context.Context, a factoryAdvance, d domainkit.ManufacturingBacking) error {
	if a.Allocation == nil || d.ReturnRefunded < 0 || d.ReturnRefunded > d.Refunded {
		return nil
	}
	if a.State == "REFUND_PENDING" {
		if a.RefundCase == nil {
			_ = s.requestFactoryRemedy(ctx, a)
			return nil
		}
		s.factoryRefundApproved(ctx, a)
	}
	var matched *int64
	if a.RefundCase != nil && d.ReturnCase != nil && *d.ReturnCase == *a.RefundCase && d.ReturnDigest == a.ReturnDigest && d.ReturnOutcome == "APPROVED" && d.State == "VERIFIED_SUCCESS" && d.Funded && !d.Reversed {
		matched = &d.ReturnRefunded
	}
	return database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		var o factoryOrder
		e := tx.QueryRow(ctx, `SELECT id,version,state FROM vendor_custom_orders WHERE id=$1
 AND state IN ('REFUND_PENDING','RETURNED','RETURN_REVIEW') FOR UPDATE`, a.Order).Scan(&o.ID, &o.Version, &o.State)
		if errors.Is(e, pgx.ErrNoRows) {
			return nil
		}
		if e != nil {
			return e
		}
		tag, e := tx.Exec(ctx, `UPDATE vendor_factory_advances SET fee_minor=coalesce($3,fee_minor),
 refunded_minor=$4, funding_confirmed=$5,protected=$6,reversed=$7,return_refunded_minor=$8,
 checked_at=clock_timestamp(), next_check=now()+CASE WHEN $9 THEN interval '10 minutes' ELSE interval '15 seconds' END
 WHERE payment_id=$1 AND attempts=$2 AND retired_at IS NULL AND allocation_ref=$10
 AND (fee_minor IS NULL OR fee_minor=$3 OR $3 IS NULL)`, a.Payment, a.Attempt, d.Fee, d.Refunded, d.Funded, d.Protected, d.Reversed, matched, o.State == "RETURNED", a.Allocation)
		if e != nil || tag.RowsAffected() != 1 {
			return e
		}
		var full bool
		var gross int64
		e = tx.QueryRow(ctx, `SELECT r.amount_minor, count(*)=r.installments
 AND sum(a.amount_minor)=r.amount_minor AND coalesce(bool_and(coalesce(
 a.return_refunded_minor=a.amount_minor AND d.case_id=a.refund_case AND d.outcome='APPROVED'
 AND d.cancellation_digest=$2 AND d.amount_minor=a.amount_minor AND d.allocation_id=a.allocation_ref
 AND a.funding_confirmed AND NOT a.reversed AND NOT a.protected,false)),false)
 FROM vendor_factory_returns r JOIN vendor_factory_advances a ON a.order_id=r.order_id AND a.retired_at IS NULL
 LEFT JOIN vendor_factory_refund_decisions d USING(payment_id)
 WHERE r.order_id=$1 GROUP BY r.order_id`, a.Order, a.ReturnDigest).Scan(&gross, &full)
		if e != nil {
			return e
		}
		state, action := "RETURNED", "return-refunded"
		if !full {
			if o.State != "RETURNED" {
				return nil
			}
			state, action = "RETURN_REVIEW", "return-review"
		} else if o.State == "RETURNED" {
			return nil
		}
		_, e = s.commitFactory(ctx, tx, o, state, action, map[string]any{"currency": "NGN", "amount_minor": gross}, false)
		return e
	})
}
