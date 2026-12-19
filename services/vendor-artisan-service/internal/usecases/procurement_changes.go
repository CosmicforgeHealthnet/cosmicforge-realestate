package usecases

import (
	"context"
	"net/http"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

type directSource struct {
	RFQ, Line, Warehouse, Workspace, Supplier, Proposer ids.ID
	Quantity, Unit, State                               string
	Version, Amount                                     int64
	Terms                                               supplyTerms
}

func lockDirect(ctx context.Context, tx pgx.Tx, id ids.ID, version int64, staff bool) (directSource, error) {
	var o directSource
	actor := domainkit.ActorID(ctx)
	e := tx.QueryRow(ctx, `SELECT r.id,l.id,r.warehouse_id,r.workspace_id,b.supplier_id,b.submitted_by,trim_scale(o.qty)::text,l.unit,o.state,o.version,o.amount_minor,v.terms
 FROM vendor_purchase_orders o JOIN vendor_supplier_bids b ON o.bid_id=b.id
 JOIN vendor_bid_versions v ON v.bid_id=b.id AND v.version=o.bid_version
 JOIN vendor_rfq_lines l ON l.id=b.line_id JOIN vendor_rfqs r ON r.id=l.rfq_id
 JOIN vendor_warehouses w ON w.id=r.warehouse_id AND w.workspace_id=r.workspace_id AND w.closed_at IS NULL
 WHERE o.id=$2 AND r.access='DIRECT' AND b.supplier_id IS NOT NULL AND (
   ($3 AND b.submitted_by=$1 AND `+directStaff+`) OR (NOT $3 AND r.created_by=$1 AND o.approved_by=$1))
 FOR UPDATE OF r,b,l,o FOR SHARE OF w`, actor, id, staff).Scan(&o.RFQ, &o.Line, &o.Warehouse, &o.Workspace, &o.Supplier, &o.Proposer, &o.Quantity, &o.Unit, &o.State, &o.Version, &o.Amount, &o.Terms)
	if e == pgx.ErrNoRows {
		return o, procurementMissing()
	}
	if e != nil {
		return o, e
	}
	if version != o.Version {
		return o, procurementStale()
	}
	if staff {
		return o, staffRole(ctx, tx, o.Workspace, vendorRole)
	}
	return o, procurementOwner(ctx, tx, o.Workspace)
}

// A reduction is a fresh, independent decision at the original unit rate.
// An increase or a different supplier requires a new tender and approval.
func (s *svc) changePurchase(decide bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, e := pathID(r)
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		var in struct {
			Version  int64   `json:"version"`
			Change   *ids.ID `json:"change_id"`
			Quantity string  `json:"quantity"`
			Amount   int64   `json:"amount_minor"`
			Reason   string  `json:"reason"`
			Approve  *bool   `json:"approve"`
		}
		s.rt.Command(w, r, "purchase-change."+id.String(), &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			if !jobText(in.Reason) || decide != (in.Approve != nil) || decide != (in.Change != nil) {
				return domainkit.Change{}, procurementInput()
			}
			o, e := lockDirect(ctx, tx, id, in.Version, !decide)
			if e != nil {
				return domainkit.Change{}, e
			}
			if o.State != "APPROVED" || !validStockQuantity(in.Quantity, o.Unit) || in.Amount <= 0 || in.Amount >= o.Amount {
				return domainkit.Change{}, procurementStale()
			}
			amount, e := o.Terms.amount(o.Unit, in.Quantity)
			if e != nil || amount != in.Amount {
				return domainkit.Change{}, procurementStale()
			}
			var valid bool
			e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM provider_staff g JOIN domain_accounts a ON a.id=g.account_id AND a.status='ACTIVE'
 WHERE g.workspace_id=$1 AND g.warehouse_id=$2 AND g.account_id=$3 AND g.state='ACTIVE' AND 'VENDOR_WAREHOUSE'=ANY(g.permissions) FOR SHARE OF g,a)
 AND NOT EXISTS(SELECT FROM vendor_invoice_requests WHERE order_id=$4 AND state='PENDING')
 AND NOT EXISTS(SELECT FROM vendor_goods_receipts WHERE order_id=$4)
 AND NOT EXISTS(SELECT FROM vendor_supply_agreements WHERE order_id=$4 AND state IN ('AGREED','PROPOSED'))
 AND NOT EXISTS(SELECT FROM vendor_supplier_disputes WHERE order_id=$4 AND resolved_at IS NULL)`, o.Workspace, o.Warehouse, o.Proposer, id).Scan(&valid)
			if e != nil {
				return domainkit.Change{}, e
			}
			if !valid {
				return domainkit.Change{}, procurementStale()
			}
			if !decide || *in.Approve {
				if e = lockSupplierPrice(ctx, tx, o.Supplier, o.Line, o.Terms); e != nil {
					return domainkit.Change{}, e
				}
			}
			if !decide {
				change := ids.New()
				tag, err := tx.Exec(ctx, `INSERT INTO vendor_purchase_changes(id,order_id,order_version,previous_qty,previous_minor,quantity,amount_minor,reason,proposed_by)
 VALUES($1,$2,$3,$4::text::numeric,$5,$6::text::numeric,$7,$8,$9) ON CONFLICT DO NOTHING`, change, id, o.Version, o.Quantity, o.Amount, in.Quantity, in.Amount, in.Reason, o.Proposer)
				if err != nil {
					return domainkit.Change{}, err
				}
				if tag.RowsAffected() != 1 {
					return domainkit.Change{}, procurementStale()
				}
				return procurementChange("change_proposed", "purchase_order", id, 201, map[string]any{"change_id": change, "version": o.Version}), nil
			}
			tag, err := tx.Exec(ctx, `INSERT INTO vendor_purchase_change_decisions(change_id,proposed_by,decided_by,approved,reason)
 SELECT id,proposed_by,$5,$6,$7 FROM vendor_purchase_changes WHERE id=$1 AND order_id=$2 AND order_version=$3 AND proposed_by=$4
 AND quantity=$8::text::numeric AND amount_minor=$9 AND previous_qty=$10::text::numeric AND previous_minor=$11 AND proposed_by<>$5 ON CONFLICT DO NOTHING`,
				*in.Change, id, o.Version, o.Proposer, domainkit.ActorID(ctx), *in.Approve, in.Reason, in.Quantity, in.Amount, o.Quantity, o.Amount)
			if err != nil {
				return domainkit.Change{}, err
			}
			if tag.RowsAffected() != 1 {
				return domainkit.Change{}, procurementStale()
			}
			if *in.Approve {
				if _, e = tx.Exec(ctx, "UPDATE vendor_rfq_lines SET awarded=awarded-$2::text::numeric+$3::text::numeric WHERE id=$1", o.Line, o.Quantity, in.Quantity); e != nil {
					return domainkit.Change{}, e
				}
				var state string
				var version int64
				e = tx.QueryRow(ctx, `UPDATE vendor_rfqs SET committed=committed-$2+$3,version=version+1,
 state=CASE WHEN state='CANCELLED' THEN state WHEN deadline<=clock_timestamp() THEN 'EXPIRED' ELSE 'PARTIALLY_AWARDED' END
 WHERE id=$1 RETURNING state,version`, o.RFQ, o.Amount, in.Amount).Scan(&state, &version)
				if e != nil {
					return domainkit.Change{}, e
				}
				if e = s.rfqEvent(ctx, tx, o.RFQ, state, version); e != nil {
					return domainkit.Change{}, e
				}
				o.Quantity, o.Amount = in.Quantity, in.Amount
			}
			if _, e = tx.Exec(ctx, "UPDATE vendor_purchase_orders SET version=version+1,qty=$2::text::numeric,amount_minor=$3 WHERE id=$1", id, o.Quantity, o.Amount); e != nil {
				return domainkit.Change{}, e
			}
			result := map[string]any{"change_id": *in.Change, "approved": *in.Approve, "version": o.Version + 1, "amount_minor": o.Amount, "quantity": o.Quantity}
			return procurementChange("change_decided", "purchase_order", id, 200, result), s.purchaseEvent(ctx, tx, id, o.State, o.Version+1)
		})
	}
}

func (s *svc) reorderPurchase(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var in struct {
		Version  int64     `json:"version"`
		Quantity string    `json:"quantity"`
		Deadline time.Time `json:"deadline"`
		Due      time.Time `json:"due_at"`
		Budget   int64     `json:"budget_minor"`
	}
	s.rt.Command(w, r, "purchase-reorder."+id.String(), &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		o, e := lockDirect(ctx, tx, id, in.Version, false)
		if e != nil {
			return domainkit.Change{}, e
		}
		if o.State != "MATCHED" || !validStockQuantity(in.Quantity, o.Unit) || in.Budget < 1 || in.Budget > 9000000000000000 || !in.Deadline.After(s.rt.Now()) || in.Deadline.After(s.rt.Now().AddDate(1, 0, 0)) || !in.Due.After(in.Deadline) || in.Due.After(in.Deadline.AddDate(5, 0, 0)) {
			return domainkit.Change{}, procurementStale()
		}
		rfq, line := ids.New(), ids.New()
		tag, e := tx.Exec(ctx, `INSERT INTO vendor_rfqs(id,workspace_id,warehouse_id,created_by,access,deadline,currency,budget)
 SELECT $1,$2,$3,$4,'DIRECT',$5,'NGN',$6 FROM vendor_supplier_profiles
 WHERE id=$7 AND workspace_id=$2 AND erased_at IS NULL AND (retain_until IS NULL OR retain_until>$5) AND $5::timestamptz>clock_timestamp() FOR SHARE`,
			rfq, o.Workspace, o.Warehouse, domainkit.ActorID(ctx), in.Deadline, in.Budget, o.Supplier)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, procurementStale()
		}
		tag, e = tx.Exec(ctx, `INSERT INTO vendor_rfq_lines(id,rfq_id,type_id,specification,allowed_brands,allowed_grades,qty,unit,due_at,replenishment_id,replenishment_version)
 SELECT $1,$2,l.type_id,l.specification,l.allowed_brands,l.allowed_grades,$3::text::numeric,l.unit,$4,l.replenishment_id,rr.version
 FROM vendor_rfq_lines l LEFT JOIN vendor_replenishment_rules rr ON rr.id=l.replenishment_id WHERE l.id=$5 AND
 (l.replenishment_id IS NULL OR (rr.workspace_id=$6 AND rr.warehouse_id=$7 AND rr.unit=l.unit AND rr.target>=$3::text::numeric))`, line, rfq, in.Quantity, in.Due, o.Line, o.Workspace, o.Warehouse)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, procurementStale()
		}
		tag, e = tx.Exec(ctx, "INSERT INTO vendor_purchase_reorders(order_id,order_version,rfq_id,supplier_id) VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING", id, o.Version, rfq, o.Supplier)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, procurementStale()
		}
		return procurementChange("reordered", "rfq", rfq, 201, map[string]any{"version": 1, "state": "OPEN", "line_ids": []ids.ID{line}, "order_id": id}), s.rfqEvent(ctx, tx, rfq, "OPEN", 1)
	})
}
