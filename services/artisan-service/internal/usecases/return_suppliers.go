package usecases

import (
	"context"
	"errors"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

// A supplier claim is independent of the customer refund. It is an owner
// attestation of the exact source receipt, never an accounting adjustment.
func (s *svc) supplierReturnClaim(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in struct {
		Receipt ids.ID `json:"receipt_id"`
		Lot     ids.ID `json:"lot_id"`
		Version int64  `json:"version"`
	}
	s.rt.Command(w, r, "goods_return.supplier", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if e := requireStaffStepUp(ctx, tx); e != nil {
			return domainkit.Change{}, e
		}
		actor := domainkit.ActorID(ctx)
		var qty string
		var reason string
		var order ids.ID
		// No mixed-source lots or inferred supplier from a category alone.
		e := tx.QueryRow(ctx, `SELECT trim_scale(r.qty)::text,r.reason,po.id
 FROM vendor_returns r JOIN vendor_stock_reservations res ON res.id=r.reservation_id
 JOIN vendor_stock_lots l ON l.id=res.lot_id AND l.owner_ref='VENDOR'
 JOIN vendor_product_skus sk ON sk.variant_id=l.sku_id
 JOIN vendor_products p ON p.id=sk.product_id
 JOIN vendor_goods_receipts g ON g.id=$3 AND g.action='RECEIVE'
 JOIN vendor_purchase_orders po ON po.id=g.order_id AND po.state='MATCHED'
 JOIN vendor_invoice_matches im ON im.order_id=po.id AND im.workspace_id=l.workspace_id
 JOIN vendor_supplier_bids b ON b.id=po.bid_id
 JOIN vendor_rfqs f ON f.id=b.rfq_id AND f.workspace_id=l.workspace_id AND f.warehouse_id=l.warehouse_id
 JOIN vendor_rfq_lines rl ON rl.id=b.line_id AND rl.unit=l.unit AND rl.type_id=p.category_type_id
 JOIN provider_workspaces w ON w.id=l.workspace_id AND w.closed_at IS NULL
 WHERE r.id=$1 AND w.created_by=$2 AND l.id=$4 AND r.version=$5
 AND r.state IN ('INSPECTED','PENDING_PAYMENT','FAILED','REFUNDED','REPLACED')
 AND r.reason<>'CHANGE_OF_MIND' AND r.disposition IN ('QUARANTINE','DISPOSE')
 AND g.accepted>0 AND NOT EXISTS(SELECT FROM vendor_goods_receipts x WHERE x.order_id=po.id AND x.action='RETURN')
 AND (SELECT count(*)=1 AND sum(m.qty)=g.accepted AND min(m.created_at)>=g.created_at
 FROM vendor_stock_movements m WHERE m.lot_id=l.id AND m.action='RECEIVE' AND m.return_id IS NULL)
 FOR UPDATE OF l,r,po`, id, actor, in.Receipt, in.Lot, in.Version).Scan(&qty, &reason, &order)
		if errors.Is(e, pgx.ErrNoRows) {
			return domainkit.Change{}, returnConflict()
		}
		if e != nil {
			return domainkit.Change{}, e
		}
		_, e = tx.Exec(ctx, "INSERT INTO vendor_return_sources(lot_id,receipt_id,matched_by) VALUES($1,$2,$3) ON CONFLICT DO NOTHING", in.Lot, in.Receipt, actor)
		if e != nil {
			return domainkit.Change{}, e
		}
		claim := ids.New()
		tag, e := tx.Exec(ctx, `INSERT INTO vendor_return_supplier_claims(id,return_id,lot_id,reason,qty,requested_by)
 SELECT $1,$2,s.lot_id,$3,$4::text::numeric,$5 FROM vendor_return_sources s JOIN vendor_goods_receipts g ON g.id=s.receipt_id
 WHERE s.receipt_id=$6 AND s.lot_id=$7
 AND g.accepted>= $4::text::numeric+(SELECT coalesce(sum(c.qty),0) FROM vendor_return_supplier_claims c WHERE c.lot_id=s.lot_id)
 ON CONFLICT DO NOTHING`, claim, id, reason, qty, actor, in.Receipt, in.Lot)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, returnConflict()
		}
		return domainkit.Change{Status: 201, Body: map[string]any{"id": claim, "order_id": order, "state": "OPEN"}, Audit: &audit.Event{Action: "goods_return.supplier", TargetType: "supplier_claim", TargetID: claim}}, nil
	})
}

const supplierClaimFrom = ` FROM vendor_return_supplier_claims c JOIN vendor_return_sources s ON s.lot_id=c.lot_id
 JOIN vendor_goods_receipts g ON g.id=s.receipt_id JOIN vendor_purchase_orders po ON po.id=g.order_id
 JOIN vendor_supplier_bids b ON b.id=po.bid_id JOIN vendor_rfqs f ON f.id=b.rfq_id
 JOIN provider_workspaces buyer ON buyer.id=f.workspace_id
 LEFT JOIN provider_workspaces seller ON seller.id=b.seller_id `

func (s *svc) supplierReturnClaims(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	s.privatePage(w, r, `SELECT c.id,jsonb_build_object('id',c.id,'order_id',po.id,'reason',c.reason,'quantity',trim_scale(c.qty)::text,
 'receipt_id',g.id,'submitted_at',c.created_at,'outcome',coalesce(a.outcome,'OPEN'),'responded_at',a.created_at)`+
		supplierClaimFrom+` LEFT JOIN vendor_return_supplier_responses a ON a.claim_id=c.id
 WHERE po.id=$3 AND (buyer.created_by=$1 OR seller.created_by=$1) AND ($2::uuid IS NULL OR c.id<$2)
 ORDER BY c.id DESC LIMIT 51`, id)
}

func (s *svc) respondSupplierClaim(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var in struct {
		Outcome  string `json:"outcome"`
		Evidence ids.ID `json:"evidence_ref"`
	}
	s.rt.Command(w, r, "goods_return.supplier_response", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if e := requireStaffStepUp(ctx, tx); e != nil {
			return domainkit.Change{}, e
		}
		if in.Evidence.ValidateV7() != nil {
			return domainkit.Change{}, returnConflict()
		}
		tag, e := tx.Exec(ctx, `INSERT INTO vendor_return_supplier_responses(claim_id,outcome,evidence_ref,decided_by)
 SELECT c.id,$3,$4,$2`+supplierClaimFrom+`WHERE c.id=$1 AND
 ((seller.created_by=$2 AND buyer.created_by<>$2 AND $3 IN ('ACCEPTED','REJECTED')) OR
 (b.supplier_id IS NOT NULL AND buyer.created_by=$2 AND $3='OFFLINE_RECORDED'))
 ON CONFLICT DO NOTHING`, id, domainkit.ActorID(ctx), in.Outcome, in.Evidence)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, returnConflict()
		}
		return domainkit.Change{Body: map[string]any{"id": id, "outcome": in.Outcome}, Audit: &audit.Event{Action: "goods_return.supplier_response", TargetType: "supplier_claim", TargetID: id}}, nil
	})
}
