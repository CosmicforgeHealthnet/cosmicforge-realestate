-- +goose Up
ALTER TABLE provider_service_payment_refs
 ADD COLUMN refunded_minor bigint NOT NULL DEFAULT 0 CHECK(refunded_minor>=0 AND refunded_minor<=amount_minor+tax_minor),
 ADD COLUMN review_required boolean NOT NULL DEFAULT false;
-- Preserve the existing source contract and dependent invoices. Only the
-- SERVICE branch changes to account for refunds and financial review.
CREATE OR REPLACE VIEW provider_commercial_sources AS
SELECT 'GOODS'::text AS source,o.id AS source_id,o.workspace_id,'VENDOR'::text AS role,'RECEIVABLE'::text AS direction,
 NULL::uuid AS warehouse_id,o.state AS source_state,
 o.state IN ('AWAITING_PAYMENT','PAYMENT_PENDING','PAID','PARTIAL','COLLECTED','EXCEPTION') AS eligible,
 x.lines,x.gross AS amount_minor,x.tax AS tax_minor,x.discount AS discount_minor,0::bigint AS deposit_minor,x.fee AS fee_minor,
 CASE WHEN p.payment_state='VERIFIED_SUCCESS' AND p.allocation_ref IS NOT NULL THEN x.gross ELSE 0 END AS verified_minor,
 0::bigint AS cash_minor,x.refund AS refunded_minor,0::bigint AS inventory_cost_minor,p.quote_ref AS payment_ref
FROM vendor_seller_orders o LEFT JOIN vendor_payment_operations p ON p.hold_id=o.hold_id
CROSS JOIN LATERAL (
 SELECT jsonb_agg(jsonb_build_object('sku_id',l.sku_id,'item',l.snapshot,'tax_minor',l.tax_minor,'fee_minor',l.fee_minor) ORDER BY l.id) lines,
 sum((l.snapshot->>'subtotal_minor')::bigint+l.tax_minor)::bigint gross,sum(l.tax_minor)::bigint tax,
 coalesce(sum((l.snapshot->>'discount_minor')::bigint),0)::bigint discount,sum(l.fee_minor)::bigint fee,
 sum(coalesce((SELECT sum(req.refunded_minor) FROM vendor_returns r JOIN vendor_refund_requests req ON req.return_id=r.id WHERE r.line_id=l.id),0))::bigint refund
 FROM vendor_order_lines l WHERE l.order_id=o.id
) x
UNION ALL
SELECT 'MANUFACTURING',o.id,o.workspace_id,'VENDOR','RECEIVABLE',p.warehouse_id,o.state,
 o.state IN ('BALANCE_PENDING','PAID','DISPATCHED','DELIVERED','WARRANTY_CLAIM','REMEDY_PROPOSED','REMEDY_DISPUTED') OR o.state='FINISHED' AND x.collected=(q.snapshot->>'total_minor')::bigint+x.tax,
 jsonb_build_array(jsonb_build_object('sku_id',o.sku_id,'batch',p.batch,'quantity',o.qty::text,'unit',o.unit,
 'price_minor',q.snapshot->'total_minor','advance_minor',q.snapshot->'deposit_minor')),
 (q.snapshot->>'total_minor')::bigint+x.tax,x.tax,0,0,NULL,x.collected,0,0,r.total_cost_minor,NULL
FROM vendor_custom_orders o JOIN vendor_manufacturing_history q ON q.order_id=o.id AND q.version=o.quote_version
JOIN vendor_production_orders p ON p.order_id=o.id JOIN vendor_production_receipts r ON r.order_id=o.id
CROSS JOIN LATERAL (
 SELECT coalesce(sum(a.amount_minor-a.deposit_minor),0)::bigint tax,coalesce(sum(a.amount_minor) FILTER(WHERE allocation_ref IS NOT NULL),0)::bigint collected
 FROM vendor_factory_advances a WHERE a.order_id=o.id AND retired_at IS NULL
) x
UNION ALL
SELECT 'POS',p.id,w.workspace_id,'VENDOR','RECEIVABLE',w.id,coalesce(a.action,p.mode),a.action IS NULL AND p.number IS NOT NULL,
 p.lines,p.amount_minor,p.tax_minor,p.discount_minor,0,0,0,p.amount_minor,CASE WHEN a.action IN ('VOID','RETURN') THEN p.amount_minor ELSE 0 END,0,NULL
FROM vendor_pos_receipts p JOIN vendor_pos_registers r ON r.id=p.register_id JOIN vendor_warehouses w ON w.id=r.warehouse_id
LEFT JOIN vendor_pos_adjustments a ON a.receipt_id=p.id
UNION ALL
SELECT 'RENTAL',r.id,e.workspace_id,'VENDOR','RECEIVABLE',e.warehouse_id,r.state,r.confirmed_at IS NOT NULL AND r.state NOT IN ('CANCELLED','EXPIRED'),
 jsonb_build_array(r.agreement->'terms'),x.rent+x.deposit,NULL,0,x.deposit,NULL,
 CASE WHEN r.confirmed_at IS NOT NULL THEN x.rent+x.deposit ELSE 0 END,0,coalesce((r.agreement->>'refunded_minor')::bigint,0),0,r.payment_quote
FROM vendor_rentals r JOIN vendor_equipment e ON e.id=r.equipment_id
CROSS JOIN LATERAL (SELECT (r.agreement->'terms'->>'rent_minor')::bigint rent,(r.agreement->'terms'->>'deposit_minor')::bigint deposit) x
UNION ALL
SELECT 'SUPPLY',o.id,b.seller_id,'VENDOR','RECEIVABLE',NULL,o.state,o.state<>'CANCELLED',
 jsonb_build_array(jsonb_build_object('quantity',o.qty::text,'terms',v.terms)),o.amount_minor,NULL,0,0,NULL,0,0,0,0,NULL
FROM vendor_purchase_orders o JOIN vendor_supplier_bids b ON b.id=o.bid_id JOIN vendor_bid_versions v ON v.bid_id=o.bid_id AND v.version=o.bid_version
WHERE b.seller_id IS NOT NULL
UNION ALL
SELECT 'PURCHASE',m.order_id,m.workspace_id,'VENDOR','PAYABLE',NULL,'MATCHED',true,
 jsonb_build_array(jsonb_build_object('quantity',m.qty::text,'reference',m.reference,'amount_minor',m.amount_minor)),m.amount_minor,NULL,0,0,NULL,0,0,0,0,NULL
FROM vendor_invoice_matches m
UNION ALL
SELECT 'SERVICE',b.id,s.workspace_id,'ARTISAN','RECEIVABLE',NULL,b.visit_state,b.state='CONFIRMED' AND b.visit_state='COMPLETED' AND NOT coalesce(pay.review_required,false),
 jsonb_build_array(jsonb_build_object('service_id',s.id,'contract_id',b.contract_id,'quote_lines',b.snapshot->'quote'->'lines',
 'visit_id',b.id,'amount_minor',x.total)),x.total+coalesce(pay.tax_minor,0),pay.tax_minor,0,0,pay.fee_minor,coalesce(pay.amount_minor+pay.tax_minor,0),0,coalesce(pay.refunded_minor,0),0,pay.quote_ref
FROM artisan_service_bookings b JOIN artisan_service_slots t ON t.id=b.slot_id JOIN artisan_services s ON s.id=t.service_id
LEFT JOIN provider_service_payment_refs pay ON pay.booking_id=b.id
CROSS JOIN LATERAL (SELECT coalesce((SELECT max(revised_minor) FROM artisan_job_changes WHERE booking_id=b.id AND state='APPROVED'),
 (b.snapshot->'quote'->>'total_minor')::bigint,(b.snapshot->'service'->>'rate_minor')::bigint) total) x
UNION ALL
SELECT 'CREW',l.timesheet_id,g.workspace_id,'ARTISAN','PAYABLE',NULL,'APPROVED',true,
 jsonb_build_array(jsonb_build_object('assignment_id',l.assignment_id,'booking_id',ca.booking_id,'worked_seconds',ts.worked_seconds,'labour_minor',ts.amount_minor)),
 ts.amount_minor,NULL,0,0,NULL,0,0,0,0,NULL
FROM artisan_labour_obligations l JOIN artisan_timesheets ts ON ts.id=l.timesheet_id AND ts.state='APPROVED'
JOIN artisan_crew_assignments ca ON ca.id=l.assignment_id JOIN artisan_worker_shifts sh ON sh.id=ca.shift_id
JOIN artisan_worker_checks q ON q.id=sh.qualification_id JOIN provider_staff g ON g.id=q.membership_id;

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
 IF EXISTS(SELECT FROM provider_service_payment_refs WHERE refunded_minor>0 OR review_required) THEN RAISE EXCEPTION 'retain refund or review observations'; END IF;
END $$;
-- +goose StatementEnd
CREATE OR REPLACE VIEW provider_commercial_sources AS
SELECT 'GOODS'::text AS source,o.id AS source_id,o.workspace_id,'VENDOR'::text AS role,'RECEIVABLE'::text AS direction,
 NULL::uuid AS warehouse_id,o.state AS source_state,
 o.state IN ('AWAITING_PAYMENT','PAYMENT_PENDING','PAID','PARTIAL','COLLECTED','EXCEPTION') AS eligible,
 x.lines,x.gross AS amount_minor,x.tax AS tax_minor,x.discount AS discount_minor,0::bigint AS deposit_minor,x.fee AS fee_minor,
 CASE WHEN p.payment_state='VERIFIED_SUCCESS' AND p.allocation_ref IS NOT NULL THEN x.gross ELSE 0 END AS verified_minor,
 0::bigint AS cash_minor,x.refund AS refunded_minor,0::bigint AS inventory_cost_minor,p.quote_ref AS payment_ref
FROM vendor_seller_orders o LEFT JOIN vendor_payment_operations p ON p.hold_id=o.hold_id
CROSS JOIN LATERAL (
 SELECT jsonb_agg(jsonb_build_object('sku_id',l.sku_id,'item',l.snapshot,'tax_minor',l.tax_minor,'fee_minor',l.fee_minor) ORDER BY l.id) lines,
 sum((l.snapshot->>'subtotal_minor')::bigint+l.tax_minor)::bigint gross,sum(l.tax_minor)::bigint tax,
 coalesce(sum((l.snapshot->>'discount_minor')::bigint),0)::bigint discount,sum(l.fee_minor)::bigint fee,
 sum(coalesce((SELECT sum(req.refunded_minor) FROM vendor_returns r JOIN vendor_refund_requests req ON req.return_id=r.id WHERE r.line_id=l.id),0))::bigint refund
 FROM vendor_order_lines l WHERE l.order_id=o.id
) x
UNION ALL
SELECT 'MANUFACTURING',o.id,o.workspace_id,'VENDOR','RECEIVABLE',p.warehouse_id,o.state,
 o.state IN ('BALANCE_PENDING','PAID','DISPATCHED','DELIVERED','WARRANTY_CLAIM','REMEDY_PROPOSED','REMEDY_DISPUTED') OR o.state='FINISHED' AND x.collected=(q.snapshot->>'total_minor')::bigint+x.tax,
 jsonb_build_array(jsonb_build_object('sku_id',o.sku_id,'batch',p.batch,'quantity',o.qty::text,'unit',o.unit,
 'price_minor',q.snapshot->'total_minor','advance_minor',q.snapshot->'deposit_minor')),
 (q.snapshot->>'total_minor')::bigint+x.tax,x.tax,0,0,NULL,x.collected,0,0,r.total_cost_minor,NULL
FROM vendor_custom_orders o JOIN vendor_manufacturing_history q ON q.order_id=o.id AND q.version=o.quote_version
JOIN vendor_production_orders p ON p.order_id=o.id JOIN vendor_production_receipts r ON r.order_id=o.id
CROSS JOIN LATERAL (
 SELECT coalesce(sum(a.amount_minor-a.deposit_minor),0)::bigint tax,coalesce(sum(a.amount_minor) FILTER(WHERE allocation_ref IS NOT NULL),0)::bigint collected
 FROM vendor_factory_advances a WHERE a.order_id=o.id AND retired_at IS NULL
) x
UNION ALL
SELECT 'POS',p.id,w.workspace_id,'VENDOR','RECEIVABLE',w.id,coalesce(a.action,p.mode),a.action IS NULL AND p.number IS NOT NULL,
 p.lines,p.amount_minor,p.tax_minor,p.discount_minor,0,0,0,p.amount_minor,CASE WHEN a.action IN ('VOID','RETURN') THEN p.amount_minor ELSE 0 END,0,NULL
FROM vendor_pos_receipts p JOIN vendor_pos_registers r ON r.id=p.register_id JOIN vendor_warehouses w ON w.id=r.warehouse_id
LEFT JOIN vendor_pos_adjustments a ON a.receipt_id=p.id
UNION ALL
SELECT 'RENTAL',r.id,e.workspace_id,'VENDOR','RECEIVABLE',e.warehouse_id,r.state,r.confirmed_at IS NOT NULL AND r.state NOT IN ('CANCELLED','EXPIRED'),
 jsonb_build_array(r.agreement->'terms'),x.rent+x.deposit,NULL,0,x.deposit,NULL,
 CASE WHEN r.confirmed_at IS NOT NULL THEN x.rent+x.deposit ELSE 0 END,0,coalesce((r.agreement->>'refunded_minor')::bigint,0),0,r.payment_quote
FROM vendor_rentals r JOIN vendor_equipment e ON e.id=r.equipment_id
CROSS JOIN LATERAL (SELECT (r.agreement->'terms'->>'rent_minor')::bigint rent,(r.agreement->'terms'->>'deposit_minor')::bigint deposit) x
UNION ALL
SELECT 'SUPPLY',o.id,b.seller_id,'VENDOR','RECEIVABLE',NULL,o.state,o.state<>'CANCELLED',
 jsonb_build_array(jsonb_build_object('quantity',o.qty::text,'terms',v.terms)),o.amount_minor,NULL,0,0,NULL,0,0,0,0,NULL
FROM vendor_purchase_orders o JOIN vendor_supplier_bids b ON b.id=o.bid_id JOIN vendor_bid_versions v ON v.bid_id=o.bid_id AND v.version=o.bid_version
WHERE b.seller_id IS NOT NULL
UNION ALL
SELECT 'PURCHASE',m.order_id,m.workspace_id,'VENDOR','PAYABLE',NULL,'MATCHED',true,
 jsonb_build_array(jsonb_build_object('quantity',m.qty::text,'reference',m.reference,'amount_minor',m.amount_minor)),m.amount_minor,NULL,0,0,NULL,0,0,0,0,NULL
FROM vendor_invoice_matches m
UNION ALL
SELECT 'SERVICE',b.id,s.workspace_id,'ARTISAN','RECEIVABLE',NULL,b.visit_state,b.state='CONFIRMED' AND b.visit_state='COMPLETED',
 jsonb_build_array(jsonb_build_object('service_id',s.id,'contract_id',b.contract_id,'quote_lines',b.snapshot->'quote'->'lines',
 'visit_id',b.id,'amount_minor',x.total)),x.total+coalesce(pay.tax_minor,0),pay.tax_minor,0,0,pay.fee_minor,coalesce(pay.amount_minor+pay.tax_minor,0),0,0,0,pay.quote_ref
FROM artisan_service_bookings b JOIN artisan_service_slots t ON t.id=b.slot_id JOIN artisan_services s ON s.id=t.service_id
LEFT JOIN provider_service_payment_refs pay ON pay.booking_id=b.id
CROSS JOIN LATERAL (SELECT coalesce((SELECT max(revised_minor) FROM artisan_job_changes WHERE booking_id=b.id AND state='APPROVED'),
 (b.snapshot->'quote'->>'total_minor')::bigint,(b.snapshot->'service'->>'rate_minor')::bigint) total) x
UNION ALL
SELECT 'CREW',l.timesheet_id,g.workspace_id,'ARTISAN','PAYABLE',NULL,'APPROVED',true,
 jsonb_build_array(jsonb_build_object('assignment_id',l.assignment_id,'booking_id',ca.booking_id,'worked_seconds',ts.worked_seconds,'labour_minor',ts.amount_minor)),
 ts.amount_minor,NULL,0,0,NULL,0,0,0,0,NULL
FROM artisan_labour_obligations l JOIN artisan_timesheets ts ON ts.id=l.timesheet_id AND ts.state='APPROVED'
JOIN artisan_crew_assignments ca ON ca.id=l.assignment_id JOIN artisan_worker_shifts sh ON sh.id=ca.shift_id
JOIN artisan_worker_checks q ON q.id=sh.qualification_id JOIN provider_staff g ON g.id=q.membership_id;

ALTER TABLE provider_service_payment_refs DROP COLUMN refunded_minor,DROP COLUMN review_required;
