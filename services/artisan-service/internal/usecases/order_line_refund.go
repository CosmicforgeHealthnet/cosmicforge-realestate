package usecases

import (
	"context"
	"errors"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

// A refund review alone is insufficient release authority. At the point
// of releasing stock, re-read Payment's current intent and allocation as
// well as the independently authorized refund. This never initiates a debit.
func (s *svc) recordLineRefund(ctx context.Context, req refundRequest, seq int64, obs refundObservation) error {
	if !validRefundObservation(req, obs) || obs.Refunded > 0 && obs.Decision != "APPROVED" ||
		(obs.State == "DECLINED") != (obs.Decision == "DECLINED") ||
		(obs.Decision != "" && obs.Decision != "APPROVED" && obs.Decision != "DECLINED") {
		return returnConflict()
	}
	var payment struct{ Data domainkit.GoodsStatus }
	if obs.State == "REFUNDED" {
		if e := s.payment.Do(ctx, httpx.Request{Method: "GET", Path: "/internal/v1/goods-commitments/" + req.Quote.String()}, &payment); e != nil {
			return e
		}
	}
	return database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		var line, checkout, hold, intent ids.ID
		var prior, terms string
		var priorAmount, total int64
		var released, known bool
		err := tx.QueryRow(ctx, `SELECT l.id,q.checkout_ref,h.id,pay.intent_ref,c.state,c.refunded_minor,
  c.released_at IS NOT NULL,c.acknowledged_at IS NOT NULL,pay.amount_minor,pay.terms_digest`+paidLine+`
  JOIN vendor_line_cancellations c ON c.line_id=l.id AND c.buyer_ref=q.buyer_ref
  WHERE c.id=$1 AND c.observation=$2 AND pay.quote_ref=$3 AND pay.allocation_ref=$4 AND l.sku_id=$5 AND o.id=$6
  AND c.amount_minor=$7 AND c.request->>'digest'=$8 AND (l.snapshot->>'subtotal_minor')::bigint+l.tax_minor=c.amount_minor
  FOR UPDATE OF o,c FOR SHARE OF l,pay`, req.Return, seq, req.Quote, req.Allocation, req.Variant, req.Order, req.Amount, req.Digest).Scan(
			&line, &checkout, &hold, &intent, &prior, &priorAmount, &released, &known, &total, &terms)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		state := obs.State
		if state == "REFUNDED" {
			p := payment.Data
			if p.Quote != req.Quote || p.State != "VERIFIED_SUCCESS" || p.Business != "commerce:"+checkout.String() || p.Digest != terms || p.Currency != "NGN" || p.Amount != total ||
				p.Intent == nil || *p.Intent != intent || p.Hold == nil || *p.Hold != hold || p.Allocation == nil || *p.Allocation != req.Allocation {
				if !released {
					return lineChanged()
				}
				state = "REVIEW"
			}
		}
		// An external reversal creates a new financial blocker. Never reserve or
		// release physical stock a second time, even if the refund later recovers.
		if released && state != "REFUNDED" {
			state = "REVIEW"
		}
		release := !released && state == "REFUNDED"
		if release {
			if err = releaseUnpicked(ctx, tx, line); err != nil {
				return err
			}
		}
		changed := !known || state != prior || obs.Refunded != priorAmount
		_, err = tx.Exec(ctx, `UPDATE vendor_line_cancellations SET state=$2,refunded_minor=$3,
  acknowledged_at=coalesce(acknowledged_at,now()),released_at=CASE WHEN $4 THEN clock_timestamp() ELSE released_at END,
  reconcile_at=CASE WHEN $2='DECLINED' THEN NULL WHEN $2='PENDING_PAYMENT' THEN now()+interval '1 minute' ELSE now()+interval '1 hour' END,
  version=version+CASE WHEN $5 THEN 1 ELSE 0 END WHERE id=$1`, req.Return, state, obs.Refunded, release, changed)
		if err != nil || !changed {
			return err
		}
		change, err := s.lineCancellationChange(ctx, tx, req.Order, line, checkout, "reconciled", release)
		if err != nil {
			return err
		}
		return s.rt.Commit(ctx, tx, change)
	})
}

// Caller holds the order lock. Only the exact line's remaining allocations
// at its original seller and checkout are eligible. No inventory is received.
func releaseUnpicked(ctx context.Context, tx pgx.Tx, line ids.ID) error {
	rows, err := tx.Query(ctx, `SELECT r.id FROM vendor_order_lines l JOIN vendor_seller_orders o ON o.id=l.order_id
 JOIN vendor_stock_reservations r ON r.commerce_hold=o.hold_id AND r.state='HELD'
 JOIN vendor_stock_lots t ON t.id=r.lot_id AND t.sku_id=l.sku_id AND t.workspace_id=o.workspace_id
 WHERE l.id=$1 ORDER BY r.id FOR UPDATE OF r`, line)
	if err != nil {
		return err
	}
	held, err := pgx.CollectRows(rows, pgx.RowTo[ids.ID])
	if err != nil {
		return err
	}
	if len(held) == 0 {
		return lineChanged()
	}
	if err = unpickedLine(ctx, tx, line); err != nil {
		return err
	}
	for _, r := range held {
		tag, e := tx.Exec(ctx, `WITH released AS (UPDATE vendor_stock_reservations SET state='RELEASED' WHERE id=$1 AND state='HELD' RETURNING *)
  INSERT INTO vendor_stock_movements(id,lot_id,reservation_id,action,qty,commerce_hold)
  SELECT $2,lot_id,id,'RELEASE',qty,commerce_hold FROM released`, r, ids.New())
		if e != nil {
			return e
		}
		if tag.RowsAffected() != 1 {
			return lineChanged()
		}
	}
	return nil
}
