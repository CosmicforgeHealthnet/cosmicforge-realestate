package usecases

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

const receiptView = `jsonb_build_object('id',r.id,'shift_id',r.shift_id,'register_id',r.register_id,'number',r.number,'local_id',r.local_id,
 'occurred_at',r.occurred_at,'synced_at',r.synced_at,'mode',r.mode,'currency',r.currency,'amount_minor',r.amount_minor,'lines',r.lines,
 'discount_minor',r.discount_minor,'included_tax_minor',coalesce(pc.tax_minor,r.tax_minor),'tax_basis',CASE WHEN pc.id IS NOT NULL THEN 'PAYMENT' ELSE r.tax_basis END,
 'payment_id',pc.id,'payment_state',pc.state,'refund_review',pc.review_outcome,'refunded_minor',pc.refunded_minor,'state',coalesce(adj.action,CASE WHEN r.conflict IS NULL THEN 'RECORDED' ELSE 'REVIEW' END),'conflict',r.conflict,'reason',adj.reason,'adjusted_at',adj.created_at,'adjustment_shift_id',adj.shift_id)`
const receiptFrom = ` FROM vendor_pos_receipts r LEFT JOIN vendor_pos_adjustments adj ON adj.receipt_id=r.id LEFT JOIN vendor_pos_charges pc ON pc.id=r.id `

func posResult(ctx context.Context, db querier, id ids.ID, status int) (domainkit.Change, error) {
	var body json.RawMessage
	e := db.QueryRow(ctx, "SELECT "+receiptView+receiptFrom+" WHERE r.id=$1", id).Scan(&body)
	return domainkit.Change{Status: status, Body: body}, posError(e)
}

func (s *svc) readPOS(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var raw json.RawMessage
	ctx := r.Context()
	e = s.rt.Pool.QueryRow(ctx, "SELECT "+receiptView+receiptFrom+`
 JOIN vendor_pos_shifts st ON st.id=r.shift_id JOIN vendor_pos_registers pr ON pr.id=r.register_id
 JOIN vendor_warehouses wh ON wh.id=pr.warehouse_id JOIN provider_workspaces w ON w.id=wh.workspace_id
 WHERE r.id=$1 AND (w.created_by=$2 OR st.cashier=$2 AND EXISTS(SELECT FROM provider_staff g
 WHERE g.id=st.membership_id AND g.account_id=$2 AND g.state='ACTIVE' AND 'VENDOR_CASHIER'=ANY(g.permissions)))`, id, domainkit.ActorID(ctx)).Scan(&raw)
	if e != nil {
		domainkit.Fail(w, r, posError(e))
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, 200, raw)
}

func (s *svc) tillReceipts(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	s.privatePage(w, r, "SELECT r.id,"+receiptView+receiptFrom+`
 JOIN vendor_pos_shifts st ON st.id=r.shift_id JOIN vendor_pos_registers pr ON pr.id=r.register_id
 JOIN vendor_warehouses wh ON wh.id=pr.warehouse_id JOIN provider_workspaces w ON w.id=wh.workspace_id
 WHERE (r.shift_id=$3 OR adj.shift_id=$3 AND w.created_by=$1) AND ($2::uuid IS NULL OR r.id<$2) AND (w.created_by=$1 OR st.cashier=$1 AND EXISTS(
 SELECT FROM provider_staff g WHERE g.id=st.membership_id AND g.account_id=$1 AND g.state='ACTIVE' AND 'VENDOR_CASHIER'=ANY(g.permissions)))
 ORDER BY r.id DESC LIMIT 51`, id)
}

func (s *svc) posSKU(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	sku := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("sku")))
	gtin := strings.TrimSpace(r.URL.Query().Get("gtin"))
	if (sku == "") == (gtin == "") || len(sku) > 64 || gtin != "" && !validGTIN(gtin) {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Specify one exact SKU or a valid GTIN."))
		return
	}
	s.privatePage(w, r, `SELECT l.id,jsonb_build_object('lot_id',l.id,'batch',l.batch,'variant_id',l.sku_id,'product_id',p.id,
 'product_version',p.version,'sku',k.sku,'gtin',variant->'options'->>'gtin','unit',l.unit,
 'currency',v.payload->>'currency','price_book_id',b.id,'mode',coalesce(b.mode,'ALL_UNITS'),
 'minimum_qty',trim_scale(b.minimum_qty)::text,'starts_at',b.starts_at,'ends_at',b.ends_at,
 'tiers',coalesce(a.tiers,b.tiers,jsonb_build_array(jsonb_build_object('unit_price_minor',variant->'price_minor'))),
 'expires_at',l.expires_at,'available',(l.on_hand-coalesce((
 SELECT sum(qty) FROM vendor_stock_reservations WHERE lot_id=l.id AND state='HELD' AND expires_at>clock_timestamp()),0))::text)`+posFrom+`
 JOIN vendor_stock_lots l ON l.warehouse_id=wh.id JOIN vendor_product_skus k ON k.variant_id=l.sku_id
 JOIN vendor_products p ON p.id=k.product_id AND p.state='PUBLISHED' AND p.recall_state=''
 JOIN vendor_product_versions v ON v.product_id=p.id AND v.version=p.version
 CROSS JOIN LATERAL jsonb_array_elements(v.payload->'variants') AS variant
 LEFT JOIN LATERAL (SELECT id,mode,minimum_qty,starts_at,ends_at,tiers,wholesale FROM vendor_price_books
 WHERE sku_id=l.sku_id AND product_id=p.id AND product_version=p.version ORDER BY version DESC LIMIT 1) b ON true
 LEFT JOIN vendor_price_audiences a ON a.price_book_id=b.id AND a.warehouse_id=wh.id
 WHERE pr.id=$3 AND b.wholesale IS DISTINCT FROM true AND variant->>'id'=k.variant_id::text AND (($4<>'' AND k.sku=$4) OR ($5<>'' AND variant->'options'->>'gtin'=$5))
 AND k.workspace_id=wh.workspace_id AND l.owner_ref='VENDOR' AND (l.expires_at IS NULL OR l.expires_at>clock_timestamp())
 AND ($2::uuid IS NULL OR l.id<$2) AND (w.created_by=$1 OR EXISTS(SELECT FROM provider_staff st WHERE st.account_id=$1
 AND st.state='ACTIVE' AND st.warehouse_id=wh.id AND 'VENDOR_CASHIER'=ANY(st.permissions))) ORDER BY l.id DESC LIMIT 51`, id, sku, gtin)
}

func (s *svc) adjustReceipt(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, e := pathID(r)
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		var in struct {
			Reason string `json:"reason"`
			Amount int64  `json:"amount_minor"`
		}
		s.rt.Command(w, r, "pos."+strings.ToLower(action), &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			if !jobText(in.Reason) {
				return domainkit.Change{}, apperrors.InvalidRequest("Provide the reason for the receipt adjustment.")
			}
			if e := requireStaffStepUp(ctx, tx); e != nil {
				return domainkit.Change{}, e
			}
			var shift ids.ID
			var mode string
			e := tx.QueryRow(ctx, "SELECT shift_id,mode FROM vendor_pos_receipts WHERE id=$1", id).Scan(&shift, &mode)
			if e != nil {
				return domainkit.Change{}, posError(e)
			}
			a, e := shiftAccess(ctx, tx, shift, true)
			if e != nil {
				return domainkit.Change{}, e
			}
			if a.Owner != domainkit.ActorID(ctx) {
				return domainkit.Change{}, posMissing()
			}
			if mode == "ELECTRONIC" {
				return requestPOSRefund(ctx, tx, id, a.Owner, in.Amount, action, strings.TrimSpace(in.Reason))
			}
			tag, e := tx.Exec(ctx, `INSERT INTO vendor_pos_adjustments(receipt_id,action,reason,approved_by,shift_id)
 SELECT r.id,$2,$3,$4,st.id FROM vendor_pos_receipts r JOIN vendor_pos_shifts st ON st.register_id=r.register_id
 AND (st.id=r.shift_id OR $2='RETURN' AND NOT EXISTS(SELECT FROM jsonb_array_elements(r.lines) line
 WHERE r.occurred_at+coalesce((line->>'return_window_days')::int,0)*interval '1 day'<clock_timestamp()))
 WHERE r.id=$1 AND st.state='OPEN' AND r.amount_minor=$5 AND (r.conflict IS NOT NULL)=($2='DISMISS') ON CONFLICT DO NOTHING`, id, action, strings.TrimSpace(in.Reason), a.Owner, in.Amount)
			if e != nil {
				return domainkit.Change{}, e
			}
			if tag.RowsAffected() != 1 {
				return domainkit.Change{}, posChanged()
			}
			if action != "DISMISS" {
				// Only an owner who has checked the returned goods can restore the original batches.
				e = restockPOS(ctx, tx, id)
				if e != nil {
					return domainkit.Change{}, e
				}
			}
			if e = s.posEvent(ctx, tx, id, action); e != nil {
				return domainkit.Change{}, e
			}
			result, e := posResult(ctx, tx, id, 200)
			result.Audit = posAudit(strings.ToLower(action), "pos_receipt", id)
			return result, e
		})
	}
}

func restockPOS(ctx context.Context, tx pgx.Tx, id ids.ID) error {
	_, e := tx.Exec(ctx, `WITH locked AS MATERIALIZED(
 SELECT l.id,m.qty FROM vendor_pos_movements m JOIN vendor_stock_lots l ON l.id=m.lot_id
 WHERE m.receipt_id=$1 AND m.action='SALE' ORDER BY l.id FOR UPDATE OF l),restored AS (
 UPDATE vendor_stock_lots l SET on_hand=l.on_hand+x.qty,version=l.version+1 FROM locked x WHERE x.id=l.id RETURNING l.id,x.qty)
 INSERT INTO vendor_pos_movements(receipt_id,lot_id,action,qty) SELECT $1,id,'RESTOCK',qty FROM restored`, id)
	return e
}
