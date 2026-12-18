-- +goose Up
-- Documents are commercial statements. Source values come from the original
-- obligation. Nothing in this schema is a debit, wallet or settlement.
CREATE TABLE provider_commercial_invoices (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL,
 issuer uuid NOT NULL,
 role text NOT NULL CHECK(role IN ('VENDOR','ARTISAN')),
 direction text NOT NULL CHECK(direction IN ('RECEIVABLE','PAYABLE')),
 source text NOT NULL CHECK(source IN ('GOODS','MANUFACTURING','RENTAL','POS','SUPPLY','PURCHASE','SERVICE','CREW')),
 source_id uuid NOT NULL,
 warehouse_id uuid,
 currency text NOT NULL CHECK(currency='NGN'),
 lines jsonb NOT NULL CHECK(jsonb_typeof(lines)='array' AND jsonb_array_length(lines)>0),
 amount_minor bigint NOT NULL CHECK(amount_minor>0),
 tax_minor bigint CHECK(tax_minor>=0 AND tax_minor<=amount_minor),
 discount_minor bigint NOT NULL CHECK(discount_minor>=0),
 deposit_minor bigint NOT NULL CHECK(deposit_minor>=0 AND deposit_minor<amount_minor),
 due_at timestamptz NOT NULL,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 issued_at timestamptz,
 overdue_reported_at timestamptz,
 version bigint NOT NULL DEFAULT 1,
 UNIQUE(workspace_id,source,source_id),
 UNIQUE(workspace_id,id),
 FOREIGN KEY(workspace_id,issuer) REFERENCES provider_workspace_memberships(workspace_id,account_id),
 FOREIGN KEY(workspace_id,warehouse_id) REFERENCES vendor_warehouses(workspace_id,id)
);
CREATE INDEX provider_invoice_due ON provider_commercial_invoices(due_at) WHERE issued_at IS NOT NULL AND overdue_reported_at IS NULL;
CREATE INDEX provider_invoice_list ON provider_commercial_invoices(workspace_id,id DESC);
CREATE TABLE provider_credit_notes(
 id uuid PRIMARY KEY,
 invoice_id uuid NOT NULL REFERENCES provider_commercial_invoices(id),
 reference text NOT NULL,
 amount_minor bigint NOT NULL CHECK(amount_minor>0),
 tax_minor bigint NOT NULL CHECK(tax_minor BETWEEN 0 AND amount_minor),
 reason text NOT NULL,
 created_by uuid NOT NULL REFERENCES domain_accounts(id),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 UNIQUE(invoice_id,reference)
);
CREATE TRIGGER fixed_credit_note BEFORE UPDATE OR DELETE ON provider_credit_notes FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
CREATE TABLE provider_expenses(
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL,
 role text NOT NULL CHECK(role IN ('VENDOR','ARTISAN')),
 warehouse_id uuid,
 invoice_id uuid,
 reference text NOT NULL,
 category text NOT NULL CHECK(category IN ('MATERIALS','LABOUR','DELIVERY','EQUIPMENT','OVERHEAD')),
 detail text NOT NULL,
 amount_minor bigint NOT NULL CHECK(amount_minor>0),
 currency text NOT NULL CHECK(currency='NGN'),
 occurred_at timestamptz NOT NULL,
 created_by uuid NOT NULL,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 UNIQUE(workspace_id,reference),
 FOREIGN KEY(workspace_id,invoice_id) REFERENCES provider_commercial_invoices(workspace_id,id),
 FOREIGN KEY(workspace_id,warehouse_id) REFERENCES vendor_warehouses(workspace_id,id),
 FOREIGN KEY(workspace_id,created_by) REFERENCES provider_workspace_memberships(workspace_id,account_id)
);
CREATE INDEX provider_expense_invoice ON provider_expenses(invoice_id);
CREATE TRIGGER fixed_expense BEFORE UPDATE OR DELETE ON provider_expenses FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();

CREATE TABLE provider_statement_exports(
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL,
 role text NOT NULL CHECK(role IN ('VENDOR','ARTISAN')),
 requested_by uuid NOT NULL,
 session_id uuid NOT NULL,
 starts_at timestamptz NOT NULL,
 ends_at timestamptz NOT NULL CHECK(ends_at>starts_at),
 valid_until timestamptz NOT NULL DEFAULT (now()+interval '20 minutes'),
 snapshot jsonb,
 FOREIGN KEY(workspace_id,requested_by) REFERENCES provider_workspace_memberships(workspace_id,account_id)
);
CREATE INDEX provider_statement_expiry ON provider_statement_exports(valid_until);
CREATE INDEX provider_statement_pending ON provider_statement_exports(id) WHERE snapshot IS NULL;

-- Confirmed original allocations for labour. Never include a mixed
-- checkout's goods, payer's wallet, a destination or provider credentials.
CREATE TABLE provider_service_payment_refs(
 booking_id uuid PRIMARY KEY REFERENCES artisan_service_bookings(id),
 quote_ref uuid NOT NULL UNIQUE,
 intent_ref uuid NOT NULL UNIQUE,
 allocation_ref uuid NOT NULL UNIQUE,
 amount_minor bigint NOT NULL CHECK(amount_minor>0),
 fee_minor bigint NOT NULL CHECK(fee_minor>=0 AND fee_minor<amount_minor),
 tax_minor bigint NOT NULL CHECK(tax_minor>=0 AND tax_minor<=amount_minor),
 currency text NOT NULL CHECK(currency='NGN'),
 observed_at timestamptz NOT NULL DEFAULT now()
);

CREATE VIEW provider_commercial_sources AS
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

CREATE VIEW provider_invoice_balances AS
SELECT i.*,s.source_state,s.payment_ref,s.fee_minor,s.verified_minor,s.cash_minor,s.refunded_minor,s.inventory_cost_minor,
 c.credit_minor,c.tax_credit_minor,x.expenses_minor,
 greatest(0,i.amount_minor-c.credit_minor-s.verified_minor-s.cash_minor+greatest(0,s.refunded_minor-i.deposit_minor)) AS outstanding_minor,
 (s.source IS NULL OR NOT s.eligible OR s.amount_minor IS DISTINCT FROM i.amount_minor OR i.lines IS DISTINCT FROM s.lines
 OR s.verified_minor+s.cash_minor-s.refunded_minor>i.amount_minor-c.credit_minor OR s.refunded_minor>c.credit_minor+i.deposit_minor) AS exception
FROM provider_commercial_invoices i LEFT JOIN provider_commercial_sources s ON s.source=i.source AND s.source_id=i.source_id AND s.workspace_id=i.workspace_id
CROSS JOIN LATERAL(SELECT coalesce(sum(amount_minor),0)::bigint credit_minor,coalesce(sum(tax_minor),0)::bigint tax_credit_minor FROM provider_credit_notes n WHERE n.invoice_id=i.id)c
CROSS JOIN LATERAL(SELECT coalesce(sum(amount_minor),0)::bigint expenses_minor FROM provider_expenses e WHERE e.invoice_id=i.id)x;

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM provider_commercial_invoices) OR EXISTS(SELECT FROM provider_expenses) OR EXISTS(SELECT FROM provider_service_payment_refs) THEN RAISE EXCEPTION 'retain commercial documents'; END IF;
END
$$;
-- +goose StatementEnd
DROP VIEW provider_invoice_balances,provider_commercial_sources;
DROP TABLE provider_service_payment_refs,provider_statement_exports,provider_expenses,provider_credit_notes,provider_commercial_invoices;
