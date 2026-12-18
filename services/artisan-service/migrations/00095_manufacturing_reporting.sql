-- +goose Up
-- Payment is authoritative. NULL means a pre-upgrade charge or an unknown fee.
ALTER TABLE vendor_factory_advances
 ADD COLUMN fee_minor bigint CHECK(fee_minor>=0 AND fee_minor<deposit_minor),
 ADD COLUMN refunded_minor bigint CHECK(refunded_minor>=0 AND refunded_minor<=amount_minor),
 ADD COLUMN funding_confirmed boolean,
 ADD COLUMN protected boolean,
 ADD COLUMN reversed boolean,
 ADD COLUMN checked_at timestamptz;
UPDATE vendor_factory_advances SET next_check=now() WHERE retired_at IS NULL AND allocation_ref IS NOT NULL AND next_check IS NULL;

-- A restocked return restores physical units and reverses the original sale.
-- Include allocated advances before production finishes, without making
-- those orders eligible for an invoice before a final price is locked.
CREATE OR REPLACE VIEW provider_inventory_history AS
SELECT lot_id,created_at observed_at,CASE WHEN action='RECEIVE' THEN qty ELSE -qty END delta,
 CASE WHEN action='HANDOVER' THEN qty WHEN action='RECEIVE' AND return_id IS NOT NULL THEN -qty ELSE 0 END sold FROM vendor_stock_movements WHERE action IN ('RECEIVE','HANDOVER','CONSUME','REPLACE')
UNION ALL SELECT lot_id,recorded_at,CASE WHEN action='DISPATCH' THEN -qty ELSE qty END,0 FROM vendor_transfer_movements
UNION ALL SELECT m.lot_id,CASE WHEN m.action='SALE' THEN p.occurred_at ELSE a.created_at END,
 CASE WHEN m.action='SALE' THEN -m.qty ELSE m.qty END,CASE WHEN m.action='SALE' THEN m.qty ELSE -m.qty END
 FROM vendor_pos_movements m JOIN vendor_pos_receipts p ON p.id=m.receipt_id LEFT JOIN vendor_pos_adjustments a ON a.receipt_id=p.id
UNION ALL SELECT b.lot_id,o.dispatched_at,-b.qty,b.qty FROM project_supply_orders o JOIN project_supply_offers b ON o.offer_id=b.id WHERE o.dispatched_at IS NOT NULL;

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
SELECT 'MANUFACTURING',o.id,o.workspace_id,'VENDOR','RECEIVABLE',p.warehouse_id,
 CASE WHEN x.review THEN 'PAYMENT_REVIEW' ELSE o.state END,
 NOT x.review AND r.order_id IS NOT NULL AND (o.state IN ('BALANCE_PENDING','PAID','DISPATCHED','DELIVERED','WARRANTY_CLAIM','REMEDY_PROPOSED','REMEDY_DISPUTED') OR o.state='FINISHED' AND x.collected=(q.snapshot->>'total_minor')::bigint+x.tax),
 jsonb_build_array(jsonb_build_object('sku_id',o.sku_id,'batch',p.batch,'quantity',o.qty::text,'unit',o.unit,
 'price_minor',q.snapshot->'total_minor','advance_minor',q.snapshot->'deposit_minor')),
 (q.snapshot->>'total_minor')::bigint+x.tax,x.tax,0,0,x.fee,x.collected,0,x.refund,coalesce(r.total_cost_minor,0),NULL
FROM vendor_custom_orders o JOIN vendor_manufacturing_history q ON q.order_id=o.id AND q.version=o.quote_version
LEFT JOIN vendor_production_orders p ON p.order_id=o.id LEFT JOIN vendor_production_receipts r ON r.order_id=o.id
CROSS JOIN LATERAL (
 SELECT coalesce(sum(a.amount_minor-a.deposit_minor),0)::bigint tax,
 coalesce(sum(a.amount_minor) FILTER(WHERE allocation_ref IS NOT NULL AND NOT coalesce(reversed,false)),0)::bigint collected,
 coalesce(sum(a.refunded_minor),0)::bigint refund,
 CASE WHEN count(*)=count(a.fee_minor) THEN sum(a.fee_minor)::bigint END fee,
 coalesce(bool_or(a.allocation_ref IS NOT NULL AND (a.reversed OR NOT a.funding_confirmed OR NOT a.protected AND a.refunded_minor<>a.amount_minor)),false) review
 FROM vendor_factory_advances a WHERE a.order_id=o.id AND retired_at IS NULL
) x
UNION ALL
SELECT 'POS',p.id,w.workspace_id,'VENDOR','RECEIVABLE',w.id,coalesce(a.action,c.state,p.mode),
 a.action IS NULL AND p.number IS NOT NULL AND (p.mode<>'ELECTRONIC' OR c.state='SETTLED'),
 p.lines,p.amount_minor,coalesce(c.tax_minor,p.tax_minor),p.discount_minor,0,coalesce(c.fee_minor,0),
 CASE WHEN p.mode='ELECTRONIC' THEN p.amount_minor ELSE 0 END,
 CASE WHEN p.mode='ELECTRONIC' THEN 0 ELSE p.amount_minor END,
 coalesce(c.refunded_minor,CASE WHEN a.action IN ('VOID','RETURN') THEN p.amount_minor ELSE 0 END),0,c.id
FROM vendor_pos_receipts p JOIN vendor_pos_registers r ON r.id=p.register_id JOIN vendor_warehouses w ON w.id=r.warehouse_id
LEFT JOIN vendor_pos_adjustments a ON a.receipt_id=p.id
LEFT JOIN vendor_pos_charges c ON c.id=p.id AND p.mode='ELECTRONIC'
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
CREATE OR REPLACE VIEW provider_inventory_history AS
SELECT lot_id,created_at observed_at,CASE WHEN action='RECEIVE' THEN qty ELSE -qty END delta,
 CASE WHEN action='HANDOVER' THEN qty ELSE 0 END sold FROM vendor_stock_movements WHERE action IN ('RECEIVE','HANDOVER','CONSUME','REPLACE')
UNION ALL SELECT lot_id,recorded_at,CASE WHEN action='DISPATCH' THEN -qty ELSE qty END,0 FROM vendor_transfer_movements
UNION ALL SELECT m.lot_id,CASE WHEN m.action='SALE' THEN p.occurred_at ELSE a.created_at END,
 CASE WHEN m.action='SALE' THEN -m.qty ELSE m.qty END,CASE WHEN m.action='SALE' THEN m.qty ELSE -m.qty END
 FROM vendor_pos_movements m JOIN vendor_pos_receipts p ON p.id=m.receipt_id LEFT JOIN vendor_pos_adjustments a ON a.receipt_id=p.id
UNION ALL SELECT b.lot_id,o.dispatched_at,-b.qty,b.qty FROM project_supply_orders o JOIN project_supply_offers b ON o.offer_id=b.id WHERE o.dispatched_at IS NOT NULL;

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
SELECT 'POS',p.id,w.workspace_id,'VENDOR','RECEIVABLE',w.id,coalesce(a.action,c.state,p.mode),
 a.action IS NULL AND p.number IS NOT NULL AND (p.mode<>'ELECTRONIC' OR c.state='SETTLED'),
 p.lines,p.amount_minor,coalesce(c.tax_minor,p.tax_minor),p.discount_minor,0,coalesce(c.fee_minor,0),
 CASE WHEN p.mode='ELECTRONIC' THEN p.amount_minor ELSE 0 END,
 CASE WHEN p.mode='ELECTRONIC' THEN 0 ELSE p.amount_minor END,
 coalesce(c.refunded_minor,CASE WHEN a.action IN ('VOID','RETURN') THEN p.amount_minor ELSE 0 END),0,c.id
FROM vendor_pos_receipts p JOIN vendor_pos_registers r ON r.id=p.register_id JOIN vendor_warehouses w ON w.id=r.warehouse_id
LEFT JOIN vendor_pos_adjustments a ON a.receipt_id=p.id
LEFT JOIN vendor_pos_charges c ON c.id=p.id AND p.mode='ELECTRONIC'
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

-- Keep signed readbacks when reverting code on a populated environment.
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM vendor_factory_advances WHERE checked_at IS NOT NULL) THEN
  RAISE EXCEPTION 'retain manufacturing payment readbacks';
 END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE vendor_factory_advances
 DROP COLUMN checked_at, DROP COLUMN reversed, DROP COLUMN protected,
 DROP COLUMN funding_confirmed, DROP COLUMN refunded_minor, DROP COLUMN fee_minor;
