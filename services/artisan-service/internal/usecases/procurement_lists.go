package usecases

import (
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
)

func (s *svc) supplierList(w http.ResponseWriter, r *http.Request) {
	s.privatePage(w, r, `SELECT p.id,jsonb_build_object('id',p.id,'label',p.label,'reference',p.reference,'workspace_id',p.workspace_id,'version',p.version,'retain_until',p.retain_until,'kind','DIRECT')
 FROM vendor_supplier_profiles p JOIN provider_workspaces w ON w.id=p.workspace_id
 WHERE p.erased_at IS NULL AND (p.retain_until IS NULL OR p.retain_until>clock_timestamp()) AND ($2::uuid IS NULL OR p.id<$2) AND (w.created_by=$1 OR EXISTS(SELECT FROM provider_staff g WHERE g.workspace_id=w.id
 AND g.account_id=$1 AND g.state='ACTIVE' AND 'VENDOR_WAREHOUSE'=ANY(g.permissions))) ORDER BY p.id DESC LIMIT 51`)
}

func (s *svc) rfqList(w http.ResponseWriter, r *http.Request) {
	// Sellers see neither the competing field, the budget nor the buyer's stock references.
	s.privatePage(w, r, `SELECT r.id,jsonb_build_object('id',r.id,'access',r.access,'deadline',r.deadline,'currency',r.currency,'region',coalesce(w.region,r.source_region),
 'state',CASE WHEN r.deadline<=clock_timestamp() AND r.state IN ('OPEN','PARTIALLY_AWARDED') THEN 'EXPIRED' ELSE r.state END,
 'lines',(SELECT jsonb_agg(jsonb_build_object('id',l.id,'type_id',l.type_id,'specification',l.specification,
 'quantity',trim_scale(l.qty)::text,'unit',l.unit,'due_at',l.due_at,'allowed_brands',l.allowed_brands,'allowed_grades',l.allowed_grades)
 ||CASE WHEN r.created_by=$1 THEN jsonb_build_object('awarded',trim_scale(l.awarded)::text,'replenishment_id',l.replenishment_id,
 'replenishment_version',l.replenishment_version) ELSE '{}'::jsonb END ORDER BY l.id) FROM vendor_rfq_lines l WHERE l.rfq_id=r.id))
 ||CASE WHEN r.marketplace_buyer_id IS NOT NULL THEN jsonb_build_object('invited_products',
 (SELECT jsonb_agg(jsonb_build_object('product_id',inv.product_id,'product_version',inv.product_version) ORDER BY inv.product_id)
 FROM vendor_rfq_invitations inv JOIN provider_workspaces w2 ON w2.id=inv.seller_id
 WHERE inv.rfq_id=r.id AND w2.created_by=$1)) ELSE '{}'::jsonb END
 ||CASE WHEN r.created_by=$1 THEN jsonb_build_object('workspace_id',r.workspace_id,'warehouse_id',r.warehouse_id,'budget_minor',r.budget,
 'committed_minor',r.committed,'version',r.version,'invite',coalesce((SELECT jsonb_agg(i.seller_id) FROM vendor_rfq_invitations i WHERE i.rfq_id=r.id),'[]'::jsonb)) ELSE '{}'::jsonb END
 FROM vendor_rfqs r LEFT JOIN vendor_warehouses w ON w.id=r.warehouse_id
 WHERE ($2::uuid IS NULL OR r.id<$2) AND (r.created_by=$1 OR (`+activeRFQ+` AND
 ((r.access='DIRECT' AND `+directStaff+`) OR `+bidderAccess+`))) ORDER BY r.id DESC LIMIT 51`)
}

func (s *svc) bidList(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	s.privatePage(w, r, `SELECT b.id,jsonb_build_object('id',b.id,'rfq_id',r.id,'line_id',b.line_id,'seller_id',b.seller_id,
 'supplier_id',b.supplier_id,'state',CASE WHEN b.state='SUBMITTED' AND (v.expires_at<=clock_timestamp() OR r.deadline<=clock_timestamp())
 THEN 'EXPIRED' ELSE b.state END,'version',b.version,'offer',v.terms,
 'clarifications',coalesce((SELECT jsonb_agg(jsonb_build_object('id',c.id,'version',c.bid_version,'from_buyer',c.from_buyer,
 'detail',c.detail,'created_at',c.created_at) ORDER BY c.id) FROM vendor_bid_clarifications c WHERE c.bid_id=b.id),'[]'::jsonb))
 FROM vendor_supplier_bids b JOIN vendor_rfqs r ON r.id=b.rfq_id JOIN vendor_bid_versions v ON v.bid_id=b.id AND v.version=b.version
 WHERE r.id=$3 AND ($2::uuid IS NULL OR b.id<$2) AND (r.created_by=$1 OR
 (b.submitted_by=$1 AND (b.seller_id IS NOT NULL OR `+directStaff+`))) ORDER BY b.id DESC LIMIT 51`, id)
}

func (s *svc) purchaseList(w http.ResponseWriter, r *http.Request) {
	s.privatePage(w, r, `SELECT o.id,jsonb_build_object('id',o.id,'rfq_id',r.id,'line_id',b.line_id,'bid_id',o.bid_id,'bid_version',o.bid_version,
 'seller_id',b.seller_id,'supplier_id',b.supplier_id,'version',o.version,'state',o.state,'currency',r.currency,'amount_minor',o.amount_minor,
 'quantity',trim_scale(o.qty)::text,'unit',l.unit,'accepted',trim_scale(o.accepted)::text,'terms',v.terms,'due_at',o.due_at,
 'changes',coalesce((SELECT jsonb_agg(jsonb_build_object('id',p.id,'version',p.order_version,'quantity',trim_scale(p.quantity)::text,'amount_minor',p.amount_minor,
 'previous_quantity',trim_scale(p.previous_qty)::text,'previous_minor',p.previous_minor,'reason',p.reason,'approved',d.approved,'decision_reason',d.reason,
 'state',CASE WHEN d.approved THEN 'APPROVED' WHEN NOT d.approved THEN 'DECLINED' WHEN p.order_version=o.version THEN 'PROPOSED' ELSE 'STALE' END) ORDER BY p.order_version)
 FROM vendor_purchase_changes p LEFT JOIN vendor_purchase_change_decisions d ON d.change_id=p.id WHERE p.order_id=o.id),'[]'::jsonb),
 'reorder_rfq_id',(SELECT rfq_id FROM vendor_purchase_reorders WHERE order_id=o.id),
 'dispatches',coalesce((SELECT jsonb_agg(jsonb_build_object('quantity',trim_scale(h.qty)::text,'reference',d.reference,'dispatched_at',d.dispatched_at,
 'state',CASE WHEN h.state='HELD' AND h.expires_at<=clock_timestamp() THEN 'EXPIRED' ELSE h.state END) ORDER BY d.id)
 FROM vendor_purchase_dispatches d JOIN vendor_stock_reservations h ON h.id=d.id WHERE d.order_id=o.id),'[]'::jsonb),
 'overdue_at',o.overdue_at,'approved_at',o.approved_at,'region',w.region,
 'receipts',coalesce((SELECT jsonb_agg(jsonb_build_object('id',g.id,'action',g.action,'accepted',trim_scale(g.accepted)::text,
 'rejected',trim_scale(g.rejected)::text,'created_at',g.created_at) ORDER BY g.id) FROM vendor_goods_receipts g WHERE g.order_id=o.id),'[]'::jsonb))
 ||CASE WHEN r.created_by=$1 THEN jsonb_build_object('warehouse_id',r.warehouse_id,'reason',o.reason,'cancellation_reason',o.cancellation_reason,
 'invoice_requests',coalesce((SELECT jsonb_agg(jsonb_build_object('id',i.id,'state',i.state,'reference',i.reference,'valid_until',i.valid_until,'amount_minor',i.amount_minor,'quantity',trim_scale(i.qty)::text) ORDER BY i.order_version) FROM vendor_invoice_requests i WHERE i.order_id=o.id),'[]'::jsonb),
 'invoice_reference',(SELECT reference FROM vendor_invoice_matches WHERE order_id=o.id)) ELSE '{}'::jsonb END
 FROM vendor_purchase_orders o JOIN vendor_supplier_bids b ON b.id=o.bid_id JOIN vendor_bid_versions v ON v.bid_id=o.bid_id AND v.version=o.bid_version
 JOIN vendor_rfq_lines l ON l.id=b.line_id JOIN vendor_rfqs r ON r.id=b.rfq_id JOIN vendor_warehouses w ON w.id=r.warehouse_id
 WHERE ($2::uuid IS NULL OR o.id<$2) AND (r.created_by=$1 OR (b.seller_id IS NOT NULL AND b.submitted_by=$1) OR `+directStaff+`)
 ORDER BY o.id DESC LIMIT 51`)
}
