package usecases

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

// A stock bid asserts current availability without reserving for every
// competing tender. Recheck under the lot lock before committing an award.
func purchaseLot(ctx context.Context, tx pgx.Tx, seller, line ids.ID, offer supplyTerms, qty string) (ids.ID, error) {
	var lot ids.ID
	e := tx.QueryRow(ctx, `SELECT l.id FROM vendor_stock_lots l JOIN vendor_rfq_lines r ON r.id=$3 AND l.unit=r.unit
 WHERE l.workspace_id=$1 AND l.sku_id=$2 AND l.owner_ref='VENDOR' AND r.due_at>clock_timestamp() AND (l.expires_at IS NULL OR l.expires_at>r.due_at)
 AND l.on_hand>=$4::text::numeric+(SELECT coalesce(sum(qty),0) FROM vendor_stock_reservations WHERE lot_id=l.id AND state='HELD' AND expires_at>clock_timestamp())
 ORDER BY l.expires_at NULLS LAST,l.id LIMIT 1 FOR UPDATE OF l`, seller, offer.SKU, line, qty).Scan(&lot)
	return lot, procurementErr(e)
}

func reservePurchase(ctx context.Context, tx pgx.Tx, order, seller, line ids.ID, offer supplyTerms, qty string) (ids.ID, error) {
	lot, e := purchaseLot(ctx, tx, seller, line, offer, qty)
	if e != nil {
		return ids.Nil, e
	}
	hold := ids.New()
	tag, e := tx.Exec(ctx, `WITH held AS (INSERT INTO vendor_stock_reservations(id,lot_id,qty,created_by,expires_at,state)
 SELECT $1,l.id,$3::text::numeric,w.created_by,r.due_at,'HELD' FROM vendor_stock_lots l JOIN provider_workspaces w ON w.id=l.workspace_id
 JOIN vendor_rfq_lines r ON r.id=$4 WHERE l.id=$2 AND r.due_at>clock_timestamp()
 AND l.on_hand>=$3::text::numeric+(SELECT coalesce(sum(qty),0) FROM vendor_stock_reservations WHERE lot_id=l.id AND state='HELD' AND expires_at>clock_timestamp())
 RETURNING *) INSERT INTO vendor_stock_movements(id,lot_id,reservation_id,action,qty,actor_id)
 SELECT $5,lot_id,id,'HOLD',qty,created_by FROM held`, hold, lot, qty, line, ids.New())
	if e != nil {
		return ids.Nil, e
	}
	if tag.RowsAffected() != 1 {
		return ids.Nil, procurementStale()
	}
	_, e = tx.Exec(ctx, "INSERT INTO vendor_purchase_dispatches(id,order_id) VALUES($1,$2)", hold, order)
	return hold, e
}

func cancelPurchaseStock(ctx context.Context, tx pgx.Tx, order ids.ID) error {
	var sent bool
	if e := tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM vendor_purchase_dispatches WHERE order_id=$1 AND dispatched_at IS NOT NULL)", order).Scan(&sent); e != nil {
		return e
	}
	if sent {
		return procurementStale()
	}
	_, e := tx.Exec(ctx, `WITH released AS (UPDATE vendor_stock_reservations h SET state='RELEASED' FROM vendor_purchase_dispatches d
 WHERE h.id=d.id AND d.order_id=$1 AND h.state='HELD' RETURNING h.id,h.lot_id,h.qty)
 INSERT INTO vendor_stock_movements(id,lot_id,reservation_id,action,qty,actor_id)
 SELECT $2,lot_id,id,'RELEASE',qty,$3 FROM released`, order, ids.New(), domainkit.ActorID(ctx))
	return e
}

// Rejected and returned units must be physically replaced before they can
// count toward the payable. Never put returned goods into saleable stock here.
func receivePurchaseStock(ctx context.Context, tx pgx.Tx, order ids.ID, accepted, rejected string) error {
	var fits bool
	e := tx.QueryRow(ctx, `SELECT NOT EXISTS(SELECT FROM vendor_purchase_dispatches WHERE order_id=$1) OR
 (SELECT coalesce(sum(h.qty),0) FROM vendor_purchase_dispatches d JOIN vendor_stock_reservations h ON h.id=d.id WHERE d.order_id=$1 AND d.dispatched_at IS NOT NULL)
 >= $2::text::numeric+$3::text::numeric+(SELECT coalesce(sum(accepted+rejected),0) FROM vendor_goods_receipts WHERE order_id=$1 AND action='RECEIVE')`, order, accepted, rejected).Scan(&fits)
	if e != nil {
		return e
	}
	if !fits {
		return procurementStale()
	}
	return nil
}

func (s *svc) dispatchPurchase(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var input struct {
		Version int64  `json:"version"`
		Ref     string `json:"reference"`
	}
	var checks saleChecks
	var seller, line ids.ID
	var offer supplyTerms
	var due time.Time
	pre := func(ctx context.Context) error {
		input.Ref = strings.ToUpper(strings.TrimSpace(input.Ref))
		if len(input.Ref) < 2 || len(input.Ref) > 120 {
			return procurementInput()
		}
		e := s.rt.Pool.QueryRow(ctx, `SELECT b.seller_id,b.line_id,v.terms,o.due_at FROM vendor_purchase_orders o
 JOIN vendor_supplier_bids b ON b.id=o.bid_id JOIN vendor_bid_versions v ON v.bid_id=b.id AND v.version=o.bid_version
 WHERE o.id=$1 AND b.submitted_by=$2 AND b.seller_id IS NOT NULL AND v.terms->>'basis'='STOCK'`, id, domainkit.ActorID(ctx)).Scan(&seller, &line, &offer, &due)
		if errors.Is(e, pgx.ErrNoRows) {
			return procurementMissing()
		}
		if e != nil {
			return e
		}
		// The accepted PO locks the offer price. The delivery deadline bounds dispatch.
		offer.Expires = due
		checks, e = s.verifySale(ctx, offer.quote())
		return e
	}
	s.rt.CommandWithPre(w, r, "procurement.dispatch", &input, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if e := procurementOwner(ctx, tx, seller); e != nil {
			return domainkit.Change{}, e
		}
		if e := s.lockSupply(ctx, tx, offer, checks, seller, line); e != nil {
			return domainkit.Change{}, e
		}
		var state string
		e := tx.QueryRow(ctx, `UPDATE vendor_purchase_orders SET version=version+1 WHERE id=$1 AND version=$2 AND due_at>clock_timestamp()
 AND state IN ('APPROVED','PARTIALLY_RECEIVED') AND NOT EXISTS(SELECT FROM vendor_supplier_disputes WHERE order_id=$1 AND resolved_at IS NULL)
 RETURNING state`, id, input.Version).Scan(&state)
		if e != nil {
			return domainkit.Change{}, procurementErr(e)
		}
		var hold ids.ID
		e = tx.QueryRow(ctx, "SELECT id FROM vendor_purchase_dispatches WHERE order_id=$1 AND dispatched_at IS NULL", id).Scan(&hold)
		if errors.Is(e, pgx.ErrNoRows) {
			var missing string
			e = tx.QueryRow(ctx, `SELECT trim_scale(missing)::text FROM (SELECT o.qty+
 (SELECT coalesce(sum(CASE WHEN action='RETURN' THEN accepted ELSE rejected END),0) FROM vendor_goods_receipts WHERE order_id=o.id)
 -(SELECT sum(h.qty) FROM vendor_purchase_dispatches d JOIN vendor_stock_reservations h ON h.id=d.id WHERE d.order_id=o.id) AS missing
 FROM vendor_purchase_orders o WHERE o.id=$1) balance WHERE missing>0`, id).Scan(&missing)
			if e != nil {
				return domainkit.Change{}, procurementErr(e)
			}
			hold, e = reservePurchase(ctx, tx, id, seller, line, offer, missing)
		}
		if e != nil {
			return domainkit.Change{}, e
		}
		var qty string
		e = tx.QueryRow(ctx, `WITH sent AS (UPDATE vendor_purchase_dispatches SET reference=$2,dispatched_at=clock_timestamp()
 WHERE id=$1 AND dispatched_at IS NULL AND order_id=$3 AND NOT EXISTS(SELECT FROM vendor_purchase_dispatches WHERE order_id=$3 AND reference=$2) RETURNING id),
 handed AS (UPDATE vendor_stock_reservations h SET state='COLLECTED' FROM sent WHERE h.id=sent.id AND h.state='HELD' AND h.expires_at>clock_timestamp() RETURNING h.lot_id,h.qty),
 physical AS (UPDATE vendor_stock_lots l SET on_hand=l.on_hand-h.qty,version=l.version+1 FROM handed h
 WHERE l.id=h.lot_id AND l.on_hand>=h.qty AND (l.expires_at IS NULL OR l.expires_at>clock_timestamp()) RETURNING l.id,h.qty)
 INSERT INTO vendor_stock_movements(id,lot_id,reservation_id,action,qty,actor_id,purchase_dispatch_id)
 SELECT $4,id,$1,'HANDOVER',qty,$5,$1 FROM physical RETURNING trim_scale(qty)::text`, hold, input.Ref, id, ids.New(), domainkit.ActorID(ctx)).Scan(&qty)
		if e != nil {
			return domainkit.Change{}, procurementErr(e)
		}
		return procurementChange("dispatched", "purchase_order", id, 200, map[string]any{"version": input.Version + 1, "quantity": qty, "state": state}), s.purchaseEvent(ctx, tx, id, state, input.Version+1)
	})
}
