package usecases

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// These are source observations for a human investigation. A refund may be
// legitimate and a legacy visit may lack arrival records. Neither a warning
// nor a missing observation changes eligibility, payment or the verdict.
func recordInvestigationFacts(ctx context.Context, tx pgx.Tx, scope *feedbackScope) error {
	var facts string
	switch scope.Source {
	case "BOOKING":
		facts = `SELECT jsonb_build_object('signals',jsonb_strip_nulls(jsonb_build_object(
 'progress_without_arrival',CASE WHEN b.visit_state IN ('WORKING','SUBMITTED','COMPLETED','REWORK') AND NOT EXISTS
 (SELECT FROM artisan_visit_history h WHERE h.booking_id=b.id AND h.action='check-in') THEN true END,
 'withdrawn_visit_evidence',CASE WHEN EXISTS (SELECT FROM artisan_visit_evidence e JOIN provider_evidence_signals sig
 ON sig.source_kind='media' AND sig.source_id=e.media_id AND sig.precedence>=3 WHERE e.booking_id=b.id) THEN true END,
 'loss_reported_on_assignment',CASE WHEN EXISTS (SELECT FROM artisan_field_device_blocks d JOIN artisan_field_grants g ON g.id=d.grant_id
 WHERE d.workspace_id=$2 AND g.booking_id=b.id AND d.reason IN ('LOST','STOLEN')) THEN true END)))
 FROM artisan_service_bookings b WHERE b.id=$3`
	case "ORDER_LINE":
		// Only independently matched lot receipts identify an upstream supplier.
		// A matching SKU or a free-text supplier label is insufficient.
		facts = `SELECT jsonb_build_object('signals',jsonb_strip_nulls(jsonb_build_object(
 'refund_already_recorded',CASE WHEN EXISTS(SELECT FROM vendor_returns r JOIN vendor_refund_requests p ON p.return_id=r.id
 WHERE r.line_id=l.id AND p.refunded_minor>0) THEN true END,
 'manifest_sku_mismatch',CASE WHEN delivered.mismatch THEN true END,
 'related_supplier_approval',CASE WHEN delivered.related THEN true END,
 'unverified_collection',CASE WHEN NOT EXISTS(SELECT FROM vendor_payment_operations pay WHERE pay.hold_id=o.hold_id
 AND pay.payment_state='VERIFIED_SUCCESS' AND pay.allocation_ref IS NOT NULL) THEN true END)),
 'delivery_provenance',coalesce(delivered.links,'[]'::jsonb))
 FROM vendor_order_lines l JOIN vendor_seller_orders o ON o.id=l.order_id
 LEFT JOIN LATERAL (
 SELECT jsonb_agg(jsonb_strip_nulls(jsonb_build_object('shipment_id',sh.id,'lot_id',stock.id,
 'serial_digest',encode(sha256(convert_to(stock.serial,'UTF8')),'hex'),'receipt_id',g.id,'purchase_id',po.id,
 'supplier_workspace',b.seller_id,'supplier_profile',b.supplier_id,'manufacturing_order',made.order_id)) ORDER BY sh.id,stock.id) links,
 bool_or(stock.sku_id<>l.sku_id) mismatch,
 bool_or(EXISTS(SELECT FROM provider_workspace_memberships rel WHERE rel.workspace_id=b.seller_id AND rel.account_id=po.approved_by)
 OR EXISTS(SELECT FROM provider_staff rel WHERE rel.workspace_id=b.seller_id AND rel.account_id=po.approved_by)) related
 FROM vendor_shipments sh JOIN vendor_manifest_lots ml ON ml.shipment_id=sh.id
 JOIN vendor_stock_reservations res ON res.id=ml.reservation_id
 JOIN vendor_stock_lots stock ON stock.id=res.lot_id AND stock.workspace_id=o.workspace_id
 LEFT JOIN vendor_production_receipts made ON made.lot_id=stock.id
 LEFT JOIN vendor_return_sources s ON s.lot_id=stock.id
 LEFT JOIN vendor_goods_receipts g ON g.id=s.receipt_id AND g.action='RECEIVE' AND g.accepted>0
 LEFT JOIN vendor_purchase_orders po ON po.id=g.order_id
 LEFT JOIN vendor_supplier_bids b ON b.id=po.bid_id
 WHERE sh.line_id=l.id AND sh.state IN ('ACCEPTED','SHORTAGE','DAMAGED')
 ) delivered ON true WHERE l.id=$3 AND o.workspace_id=$2`
	case "CUSTOM_ORDER":
		facts = `SELECT jsonb_build_object('signals',jsonb_strip_nulls(jsonb_build_object(
 'refund_already_recorded',CASE WHEN EXISTS(SELECT FROM vendor_factory_advances a WHERE a.order_id=x.id AND a.refunded_minor>0) THEN true END,
 'production_steps_incomplete',CASE WHEN prod.steps_done<cardinality(prod.route) AND receipt.order_id IS NOT NULL THEN true END)),
 'manufacturing_provenance',jsonb_strip_nulls(jsonb_build_object('workspace_id',x.workspace_id,'batch',prod.batch,'lot_id',receipt.lot_id,'movement_id',receipt.movement_id)))
 FROM vendor_custom_orders x LEFT JOIN vendor_production_orders prod ON prod.order_id=x.id
 LEFT JOIN vendor_production_receipts receipt ON receipt.order_id=x.id WHERE x.id=$3 AND x.workspace_id=$2`
	default:
		facts = `SELECT '{}'::jsonb WHERE $3::uuid IS NOT NULL`
	}
	return tx.QueryRow(ctx, `WITH source(snapshot) AS (`+facts+`)
 SELECT $1::jsonb || snapshot || jsonb_build_object('signals',coalesce($1::jsonb->'signals','{}')||coalesce(snapshot->'signals','{}')||
 CASE WHEN EXISTS(SELECT FROM provider_workspace_memberships m JOIN auth_sessions a ON a.account_id=m.account_id
 WHERE m.workspace_id=$2 AND m.membership='OWNER' AND a.revoke_reason='TOKEN_REUSE' AND a.revoked_at BETWEEN now()-interval '24 hours' AND now())
 THEN '{"owner_token_reuse_last_day":true}'::jsonb ELSE '{}'::jsonb END)
 FROM source`, scope.Proof, scope.Workspace, scope.SourceID).Scan(&scope.Proof)
}
