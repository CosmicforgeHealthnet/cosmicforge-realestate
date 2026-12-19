package usecases

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/jackc/pgx/v5"
)

const factorySummary = `jsonb_build_object('id',o.id,'product_id',o.product_id,'product_version',o.product_version,
 'sku_id',o.sku_id,'state',o.state,'version',o.version,'unit',o.unit,'quantity',o.qty::text,
 'custom',o.buyer_ref IS NOT NULL,'updated_at',o.updated_at,'due_at',p.due_at,'delayed_at',p.overdue_at,
 'specification_digest',spec.digest,'finish',spec.snapshot->>'finish','sample_reference',spec.snapshot->>'sample_reference',
 'pending_variation',CASE WHEN pending.version IS NOT NULL THEN jsonb_build_object('version',pending.version,'digest',pending.digest,'proposal',pending.snapshot) END,
 'steps_done',p.steps_done,'steps_total',cardinality(p.route))`
const factoryFrom = ` FROM vendor_custom_orders o JOIN provider_workspaces w ON w.id=o.workspace_id
 LEFT JOIN vendor_production_orders p ON p.order_id=o.id
 LEFT JOIN vendor_manufacturing_history spec ON spec.order_id=o.id AND spec.version=coalesce(p.approved_variation,o.design_version)
 LEFT JOIN vendor_manufacturing_history pending ON pending.order_id=o.id AND pending.version=p.pending_variation `

func (s *svc) factoryOrders(buyer bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		where := "w.created_by=$1"
		if buyer {
			if !signedBuyer(r.Context(), domainkit.ActorID(r.Context())) {
				domainkit.Fail(w, r, missingFactoryOrder())
				return
			}
			where = "o.buyer_ref=$1"
		}
		s.privatePage(w, r, "SELECT o.id,"+factorySummary+factoryFrom+" WHERE "+where+" AND ($2::uuid IS NULL OR o.id<$2) ORDER BY o.id DESC LIMIT 51")
	}
}
func (s *svc) factoryDetail(buyer bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := pathID(r)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		ctx := r.Context()
		where := "w.created_by=$2"
		fields := ` || jsonb_build_object('workspace_id',w.id,'receipt',(SELECT to_jsonb(g)||jsonb_build_object('batch',l.batch,'serial',l.serial,'unit_cost_minor',l.unit_cost_minor,'cost_currency',l.cost_currency)
 FROM vendor_production_receipts g JOIN vendor_stock_lots l ON l.id=g.lot_id WHERE g.order_id=o.id),
 'allocations',(SELECT jsonb_agg(to_jsonb(m) ORDER BY m.lot_id) FROM vendor_production_materials m WHERE m.order_id=o.id))`
		history := ""
		if buyer {
			if !signedBuyer(ctx, domainkit.ActorID(ctx)) {
				domainkit.Fail(w, r, missingFactoryOrder())
				return
			}
			where = "o.buyer_ref=$2"
			fields = ""
			history = "AND h.audience='PARTIES'"
		}
		sql := "SELECT " + factorySummary + fields + ` || jsonb_build_object(
 'history',(SELECT jsonb_agg(jsonb_build_object('version',h.version,'state',h.state,'digest',h.digest,'action',h.action,'snapshot',h.snapshot,
 'recorded_at',h.recorded_at) ORDER BY h.version) FROM vendor_manufacturing_history h WHERE h.order_id=o.id ` + history + `),
 'digest',(SELECT h.digest FROM vendor_manufacturing_history h WHERE h.order_id=o.id AND h.version=o.version),
 'payment_id',CASE WHEN EXISTS(SELECT FROM vendor_factory_advances a WHERE a.order_id=o.id AND a.phase='BALANCE' AND a.retired_at IS NULL) THEN o.balance_id ELSE o.id END,
 'delivery',(SELECT jsonb_build_object('batch',p.batch,'serial',(SELECT l.serial FROM vendor_production_receipts g JOIN vendor_stock_lots l ON l.id=g.lot_id WHERE g.order_id=d.order_id),'tracking_reference',d.tracking_reference,'proof_until',d.proof_until,'received_at',v.received_at,
 'warranty_until',v.warranty_until,'return_until',v.return_until) FROM vendor_factory_dispatches d LEFT JOIN vendor_factory_deliveries v ON v.order_id=d.order_id WHERE d.order_id=o.id),
 'advance',(SELECT jsonb_build_object('deposit_minor',deposit_minor,'agreement_digest',quote_digest,'valid_until',valid_until,
 'terms_digest',terms_digest,'amount_minor',amount_minor,'funded',allocation_ref IS NOT NULL AND coalesce(funding_confirmed,true) AND NOT coalesce(reversed,false),
 'refund_review',(SELECT d.outcome FROM vendor_factory_refund_decisions d WHERE d.payment_id=vendor_factory_advances.payment_id),
 'fee_minor',fee_minor,'refunded_minor',refunded_minor,'reserved',protected,'reversed',reversed,'checked_at',checked_at) FROM vendor_factory_advances WHERE order_id=o.id AND retired_at IS NULL ORDER BY (phase='BALANCE') DESC LIMIT 1),
 'return_refund',(SELECT jsonb_build_object('amount_minor',r.amount_minor,'currency','NGN','received_at',r.received_at,
 'installments',(SELECT jsonb_agg(jsonb_build_object('phase',a.phase,'amount_minor',a.amount_minor,'decision',d.outcome,'refunded_minor',a.return_refunded_minor,'reversed',a.reversed,'checked_at',a.checked_at) ORDER BY a.phase DESC)
 FROM vendor_factory_advances a LEFT JOIN vendor_factory_refund_decisions d USING(payment_id)
 WHERE a.order_id=o.id AND a.retired_at IS NULL)) FROM vendor_factory_returns r WHERE r.order_id=o.id),
 'terms',(SELECT jsonb_build_object('warranty',v.payload->>'warranty_terms','warranty_days',v.payload->'warranty_days',
 'returns',v.payload->>'return_terms','delivery',v.payload->>'delivery_terms') FROM vendor_product_versions v WHERE v.product_id=o.product_id AND v.version=o.product_version))
 ` + factoryFrom + " WHERE o.id=$1 AND " + where
		var result json.RawMessage
		err = s.rt.Pool.QueryRow(ctx, sql, id, domainkit.ActorID(ctx)).Scan(&result)
		if errors.Is(err, pgx.ErrNoRows) {
			err = missingFactoryOrder()
		}
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		domainkit.Data(w, 200, result)
	}
}
