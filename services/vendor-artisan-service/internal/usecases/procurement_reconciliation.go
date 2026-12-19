package usecases

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

// A payable requires the immutable net receipt quantity, the original
// approved purchase amount and a unique supplier invoice reference.
func matchPurchase(ctx context.Context, tx pgx.Tx, id, workspace, actor ids.ID, ref, qty string, amount int64, request *ids.ID) error {
	tag, e := tx.Exec(ctx, `INSERT INTO vendor_invoice_matches(order_id,workspace_id,reference,qty,amount_minor,matched_by)
 SELECT o.id,$2,$3,o.qty,o.amount_minor,$4 FROM vendor_purchase_orders o WHERE o.id=$1 AND o.state='RECEIVED'
 AND o.qty=$5::text::numeric AND o.accepted=o.qty AND o.amount_minor=$6 AND o.qty=(
 SELECT sum(CASE WHEN action='RETURN' THEN -accepted ELSE accepted END) FROM vendor_goods_receipts WHERE order_id=o.id)
 AND NOT EXISTS(SELECT FROM vendor_invoice_requests r WHERE r.workspace_id=$2 AND (r.order_id=o.id OR r.reference=$3)
 AND r.state='PENDING' AND r.id IS DISTINCT FROM $7::uuid)
 AND ($7::uuid IS NULL OR EXISTS(SELECT FROM vendor_invoice_requests WHERE id=$7 AND state='PENDING' AND valid_until>clock_timestamp()))
 ON CONFLICT DO NOTHING`, id, workspace, ref, actor, qty, amount, request)
	if e != nil {
		return e
	}
	if tag.RowsAffected() != 1 {
		return pgx.ErrNoRows
	}
	return nil
}

// An explicit owner instruction allows a later match, never a bank debit.
// The staff member recording receipt cannot amend the authorized terms.
func (s *svc) purchaseInvoice(cancel bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, e := pathID(r)
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		var in struct {
			Version   int64     `json:"version"`
			Reference string    `json:"reference"`
			Quantity  string    `json:"quantity"`
			Amount    int64     `json:"amount_minor"`
			Until     time.Time `json:"valid_until"`
			Request   *ids.ID   `json:"request_id"`
		}
		s.rt.Command(w, r, "purchase-invoice."+id.String(), &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			var workspace ids.ID
			var version int64
			var state, unit string
			actor := domainkit.ActorID(ctx)
			e := tx.QueryRow(ctx, `SELECT rf.workspace_id,o.version,o.state,l.unit FROM vendor_purchase_orders o
 JOIN vendor_supplier_bids b ON o.bid_id=b.id JOIN vendor_rfq_lines l ON l.id=b.line_id JOIN vendor_rfqs rf ON rf.id=l.rfq_id
 WHERE o.id=$1 AND o.approved_by=$2 AND rf.created_by=$2 FOR UPDATE OF o`, id, actor).Scan(&workspace, &version, &state, &unit)
			if e == pgx.ErrNoRows {
				return domainkit.Change{}, procurementMissing()
			}
			if e != nil {
				return domainkit.Change{}, e
			}
			if e = procurementOwner(ctx, tx, workspace); e != nil {
				return domainkit.Change{}, e
			}
			if version != in.Version || state == "MATCHED" || state == "CANCELLED" {
				return domainkit.Change{}, procurementStale()
			}
			request := ids.New()
			action, status := "invoice_requested", 201
			if cancel {
				if in.Request == nil || in.Quantity != "" || in.Amount != 0 || in.Reference != "" || !in.Until.IsZero() {
					return domainkit.Change{}, procurementInput()
				}
				request = *in.Request
				action, status = "invoice_cancelled", 200
				tag, err := tx.Exec(ctx, "UPDATE vendor_invoice_requests SET state='CANCELLED',completed_at=clock_timestamp() WHERE order_id=$1 AND id=$2 AND state='PENDING'", id, request)
				if err != nil {
					return domainkit.Change{}, err
				}
				if tag.RowsAffected() != 1 {
					return domainkit.Change{}, procurementStale()
				}
			} else {
				ref := strings.ToUpper(strings.TrimSpace(in.Reference))
				if len(ref) < 2 || len(ref) > 120 || in.Request != nil || !validStockQuantity(in.Quantity, unit) || in.Amount < 1 || !in.Until.After(s.rt.Now()) || in.Until.After(s.rt.Now().AddDate(0, 0, 30)) {
					return domainkit.Change{}, procurementInput()
				}
				tag, err := tx.Exec(ctx, `INSERT INTO vendor_invoice_requests(id,order_id,order_version,workspace_id,approved_by,reference,qty,amount_minor,valid_until)
 SELECT $1,id,version,$3,$4,$5,qty,amount_minor,$8 FROM vendor_purchase_orders o
 WHERE o.id=$2 AND qty=$6::text::numeric AND amount_minor=$7 AND $8::timestamptz>clock_timestamp()
 AND NOT EXISTS(SELECT FROM vendor_invoice_matches WHERE workspace_id=$3 AND reference=$5)
 AND NOT EXISTS(SELECT FROM vendor_supplier_disputes WHERE order_id=o.id AND resolved_at IS NULL)
 ON CONFLICT DO NOTHING`, request, id, workspace, actor, ref, in.Quantity, in.Amount, in.Until)
				if err != nil {
					return domainkit.Change{}, err
				}
				if tag.RowsAffected() != 1 {
					return domainkit.Change{}, procurementStale()
				}
			}
			if _, e = tx.Exec(ctx, "UPDATE vendor_purchase_orders SET version=version+1 WHERE id=$1", id); e != nil {
				return domainkit.Change{}, e
			}
			return procurementChange(action, "purchase_order", id, status, map[string]any{"version": version + 1, "request_id": request}), s.purchaseEvent(ctx, tx, id, state, version+1)
		})
	}
}

func (s *svc) reconcilePurchases(ctx context.Context, tx pgx.Tx) error {
	rows, e := tx.Query(ctx, `INSERT INTO vendor_schedule_alerts(agreement_id,due_at,expected_qty,observed_qty)
 SELECT a.id,d.due_at,x.expected,o.accepted FROM vendor_scheduled_deliveries d
 JOIN vendor_supply_agreements a ON a.id=d.agreement_id JOIN vendor_purchase_orders o ON o.id=a.order_id
 CROSS JOIN LATERAL (SELECT sum(qty) expected FROM vendor_scheduled_deliveries WHERE agreement_id=a.id AND due_at<=d.due_at)x
 WHERE a.state='AGREED' AND o.state IN ('APPROVED','PARTIALLY_RECEIVED') AND d.due_at<=$1 AND x.expected>o.accepted
 AND NOT EXISTS(SELECT FROM vendor_schedule_alerts z WHERE z.agreement_id=a.id AND z.due_at=d.due_at)
 ORDER BY d.due_at,a.id LIMIT 100 FOR UPDATE OF o,a SKIP LOCKED ON CONFLICT DO NOTHING
 RETURNING agreement_id,due_at`, s.rt.Now())
	if e != nil {
		return e
	}
	type phase struct {
		ID  ids.ID
		Due time.Time
	}
	alerts, e := pgx.CollectRows(rows, pgx.RowToStructByPos[phase])
	if e != nil {
		return e
	}
	for _, a := range alerts {
		if e = s.emit(ctx, tx, "artisan.supply_phase.overdue.v1", "supply_agreement", a.ID, map[string]any{"id": a.ID, "due_at": a.Due}); e != nil {
			return e
		}
	}
	rows, e = tx.Query(ctx, `SELECT i.id,i.order_id,i.workspace_id,i.approved_by,i.reference,i.qty::text,i.amount_minor,o.version,o.state,i.valid_until<=clock_timestamp()
 FROM vendor_invoice_requests i JOIN vendor_purchase_orders o ON o.id=i.order_id WHERE i.state='PENDING'
 AND (i.valid_until<=clock_timestamp() OR o.state IN ('RECEIVED','MATCHED','CANCELLED'))
 ORDER BY i.valid_until,i.id LIMIT 100 FOR UPDATE OF o,i SKIP LOCKED`)
	if e != nil {
		return e
	}
	type pending struct {
		ID, Order, Workspace, Owner ids.ID
		Reference, Qty              string
		Amount, Version             int64
		State                       string
		Expired                     bool
	}
	items, e := pgx.CollectRows(rows, pgx.RowToStructByPos[pending])
	if e != nil {
		return e
	}
	for _, i := range items {
		result := "BLOCKED"
		if i.Expired {
			result = "EXPIRED"
		} else if i.State == "RECEIVED" {
			var eligible bool
			e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM provider_workspace_memberships m JOIN domain_accounts a ON a.id=m.account_id
 JOIN provider_role_grants r ON r.workspace_id=m.workspace_id AND r.role='VENDOR' AND r.state='ACTIVE'
 JOIN provider_category_grants c ON c.role_id=r.id AND c.state='ACTIVE'
 JOIN provider_eligibility_reviews v ON v.category_case_id=c.category_case_id AND v.state='APPROVED' AND v.expires_at>clock_timestamp()
 WHERE m.workspace_id=$1 AND m.account_id=$2 AND m.membership='OWNER' AND a.status='ACTIVE' AND a.email_verified_at IS NOT NULL FOR SHARE OF m,a,r,c,v)
 AND NOT EXISTS(SELECT FROM vendor_supplier_disputes WHERE order_id=$3 AND resolved_at IS NULL)`, i.Workspace, i.Owner, i.Order).Scan(&eligible)
			if e != nil {
				return e
			}
			if eligible {
				e = matchPurchase(ctx, tx, i.Order, i.Workspace, i.Owner, i.Reference, i.Qty, i.Amount, &i.ID)
				if e != nil && e != pgx.ErrNoRows {
					return e
				}
				eligible = e == nil
			}
			if eligible {
				result = "MATCHED"
				if _, e = tx.Exec(ctx, "UPDATE vendor_purchase_orders SET state='MATCHED',version=version+1 WHERE id=$1", i.Order); e != nil {
					return e
				}
				if e = s.purchaseEvent(ctx, tx, i.Order, "MATCHED", i.Version+1); e != nil {
					return e
				}
			}
		}
		if _, e = tx.Exec(ctx, "UPDATE vendor_invoice_requests SET state=$2,completed_at=clock_timestamp() WHERE id=$1", i.ID, result); e != nil {
			return e
		}
		change := procurementChange("invoice_"+strings.ToLower(result), "purchase_order", i.Order, 200, map[string]any{"request_id": i.ID})
		if e = s.rt.Commit(ctx, tx, change); e != nil {
			return e
		}
	}
	return nil
}
