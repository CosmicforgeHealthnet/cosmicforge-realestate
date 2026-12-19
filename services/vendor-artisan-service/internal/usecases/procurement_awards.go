package usecases

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

type supplyAward struct {
	Version    int64  `json:"version"`
	Bid        ids.ID `json:"bid_id"`
	BidVersion int64  `json:"bid_version"`
	Qty        string `json:"quantity"`
	Amount     int64  `json:"amount_minor"`
	Reason     string `json:"reason"`
}

type awardSource struct {
	Workspace, Line  ids.ID
	Seller, Supplier *ids.ID
	Due              time.Time
	Unit             string
	Offer            supplyTerms
}

func (a supplyAward) source(ctx context.Context, q querier, id ids.ID, lock bool) (awardSource, error) {
	var src awardSource
	sql := `SELECT r.workspace_id,l.id,b.seller_id,b.supplier_id,l.due_at,l.unit,v.terms FROM vendor_rfqs r
 JOIN vendor_rfq_lines l ON l.rfq_id=r.id JOIN vendor_supplier_bids b ON b.line_id=l.id
 JOIN vendor_bid_versions v ON v.bid_id=b.id AND v.version=b.version
 WHERE r.created_by=$1 AND r.id=$2 AND b.id=$3 AND b.submitted_by<>$1 AND b.state='SUBMITTED'
 AND r.version=$4 AND b.version=$5 AND v.expires_at>clock_timestamp() AND ` + activeRFQ + ` AND
 (b.seller_id IS NOT NULL OR EXISTS(SELECT FROM provider_staff g WHERE g.workspace_id=r.workspace_id AND g.warehouse_id=r.warehouse_id
 AND g.account_id=b.submitted_by AND g.state='ACTIVE' AND 'VENDOR_WAREHOUSE'=ANY(g.permissions) FOR SHARE OF g))`
	if lock {
		sql += " FOR UPDATE OF r,b,l"
	}
	err := q.QueryRow(ctx, sql, domainkit.ActorID(ctx), id, a.Bid, a.Version, a.BidVersion).Scan(&src.Workspace, &src.Line, &src.Seller, &src.Supplier, &src.Due, &src.Unit, &src.Offer)
	if errors.Is(err, pgx.ErrNoRows) {
		return src, procurementStale()
	}
	return src, err
}

// One decision awards one immutable line offer. A request may have many
// decisions and sellers. The parent version serializes spending across lines.
func (s *svc) awardSupply(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var input supplyAward
	var src awardSource
	var checks saleChecks
	pre := func(ctx context.Context) error {
		if !jobText(input.Reason) || input.Amount <= 0 || input.Amount > 9000000000000000 {
			return procurementInput()
		}
		if e := requireStaffStepUp(ctx, s.rt.Pool); e != nil {
			return e
		}
		var e error
		src, e = input.source(ctx, s.rt.Pool, id, false)
		if e != nil {
			return e
		}
		amount, e := src.Offer.amount(src.Unit, input.Qty)
		if e != nil || amount != input.Amount {
			return procurementStale()
		}
		if src.Seller != nil {
			checks, e = s.verifySale(ctx, src.Offer.quote())
		}
		return e
	}
	s.rt.CommandWithPre(w, r, "procurement.award", &input, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		current, e := input.source(ctx, tx, id, true)
		if e != nil {
			return domainkit.Change{}, e
		}
		if !reflect.DeepEqual(current, src) {
			return domainkit.Change{}, procurementStale()
		}
		if e = requireIndependentAward(ctx, tx, "PURCHASE_BID", input.Bid, nil); e != nil {
			return domainkit.Change{}, e
		}
		if src.Seller != nil {
			var related bool
			e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM provider_workspace_memberships m WHERE m.workspace_id=$1 AND m.account_id=$2)
   OR EXISTS(SELECT FROM provider_staff a WHERE a.workspace_id=$1 AND a.account_id=$2 AND a.state='ACTIVE')`, *src.Seller, domainkit.ActorID(ctx)).Scan(&related)
			if e != nil {
				return domainkit.Change{}, e
			}
			if related {
				return domainkit.Change{}, procurementStale()
			}
		}
		if e = procurementOwner(ctx, tx, src.Workspace); e != nil {
			return domainkit.Change{}, e
		}
		if err := requireIntake(ctx, tx, vendorRole, src.Workspace); err != nil {
			return domainkit.Change{}, err
		}

		if src.Seller != nil {
			if e = s.lockSupply(ctx, tx, src.Offer, checks, *src.Seller, src.Line); e != nil {
				return domainkit.Change{}, e
			}
		}
		if src.Supplier != nil {
			if e = lockSupplierPrice(ctx, tx, *src.Supplier, src.Line, src.Offer); e != nil {
				return domainkit.Change{}, e
			}
		}
		// Serialize outstanding purchases of a replenishment rule, including
		// those on other requests. Re-evaluate the open quantity after waiting.
		var rule ids.ID
		e = tx.QueryRow(ctx, `SELECT rr.id FROM vendor_replenishment_rules rr JOIN vendor_rfq_lines l ON l.replenishment_id=rr.id WHERE l.id=$1 FOR UPDATE OF rr`, src.Line).Scan(&rule)
		if e != nil && !errors.Is(e, pgx.ErrNoRows) {
			return domainkit.Change{}, e
		}
		if e == nil {
			var fits bool
			e = tx.QueryRow(ctx, `SELECT rr.target>=(SELECT coalesce(sum(o.qty-o.accepted),0) FROM vendor_purchase_orders o
 JOIN vendor_supplier_bids b ON o.bid_id=b.id JOIN vendor_rfq_lines l ON b.line_id=l.id
 WHERE l.replenishment_id=rr.id AND o.state IN ('APPROVED','PARTIALLY_RECEIVED'))+$2::text::numeric
 FROM vendor_replenishment_rules rr WHERE rr.id=$1`, rule, input.Qty).Scan(&fits)
			if e != nil {
				return domainkit.Change{}, e
			}
			if !fits {
				return domainkit.Change{}, procurementStale()
			}
		}
		tag, e := tx.Exec(ctx, `UPDATE vendor_rfq_lines l SET awarded=awarded+$2::text::numeric
 WHERE l.id=$1 AND l.qty-l.awarded>=$2::text::numeric AND $3::text::numeric>=$2::text::numeric
 AND l.due_at>=clock_timestamp()+$4::int*interval '1 day' AND (l.replenishment_id IS NULL OR EXISTS(
 SELECT FROM vendor_replenishment_rules rr JOIN vendor_product_skus k ON k.workspace_id=rr.workspace_id AND k.variant_id=rr.sku_id
 JOIN vendor_products p ON p.id=k.product_id AND p.state<>'ARCHIVED' AND p.category_type_id=l.type_id
 WHERE rr.id=l.replenishment_id AND rr.version=l.replenishment_version AND rr.target>=l.qty AND rr.unit=l.unit FOR SHARE OF rr,p))`, src.Line, input.Qty, src.Offer.Quantity, src.Offer.Lead)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, procurementStale()
		}
		var state string
		e = tx.QueryRow(ctx, `UPDATE vendor_rfqs r SET committed=committed+$2,version=version+1,
 state=CASE WHEN EXISTS(SELECT FROM vendor_rfq_lines WHERE rfq_id=r.id AND awarded<qty) THEN 'PARTIALLY_AWARDED' ELSE 'AWARDED' END
 WHERE r.id=$1 AND r.budget-r.committed>=$2 AND `+activeRFQ+` AND clock_timestamp()<$3::timestamptz RETURNING state`, id, input.Amount, src.Offer.Expires).Scan(&state)
		if e != nil {
			return domainkit.Change{}, procurementErr(e)
		}
		if _, e = tx.Exec(ctx, "UPDATE vendor_supplier_bids SET state='AWARDED' WHERE id=$1", input.Bid); e != nil {
			return domainkit.Change{}, e
		}
		po := ids.New()
		_, e = tx.Exec(ctx, `INSERT INTO vendor_purchase_orders(id,bid_id,bid_version,approved_by,qty,amount_minor,due_at,reason) VALUES($1,$2,$3,$4,$5::text::numeric,$6,$7,$8)`,
			po, input.Bid, input.BidVersion, domainkit.ActorID(ctx), input.Qty, input.Amount, src.Due, input.Reason)
		if e != nil {
			return domainkit.Change{}, e
		}
		if src.Offer.Basis == "STOCK" {
			if _, e = reservePurchase(ctx, tx, po, *src.Seller, src.Line, src.Offer, input.Qty); e != nil {
				return domainkit.Change{}, e
			}
		}
		if e = s.rfqEvent(ctx, tx, id, state, input.Version+1); e != nil {
			return domainkit.Change{}, e
		}
		if e = s.bidEvent(ctx, tx, input.Bid, "AWARDED", input.BidVersion); e != nil {
			return domainkit.Change{}, e
		}
		if e = s.purchaseEvent(ctx, tx, po, "APPROVED", 1); e != nil {
			return domainkit.Change{}, e
		}
		return procurementChange("awarded", "purchase_order", po, 201, map[string]any{"version": 1, "rfq_version": input.Version + 1, "rfq_state": state, "amount_minor": input.Amount, "due_at": src.Due}), nil
	})
}

func (s *svc) purchaseEvent(ctx context.Context, tx pgx.Tx, id ids.ID, state string, version int64) error {
	return s.emit(ctx, tx, "artisan.purchase_order.changed.v1", "purchase_order", id, map[string]any{"id": id, "version": version, "state": state})
}
