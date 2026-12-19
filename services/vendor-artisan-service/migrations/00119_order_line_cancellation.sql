-- +goose Up
-- A paid cancellation is a request for the entire still-unpicked line. Its
-- original terms, allocation and stock holds remain authoritative meanwhile.
CREATE TABLE vendor_line_cancellations (
 id uuid PRIMARY KEY,
 line_id uuid NOT NULL UNIQUE REFERENCES vendor_order_lines(id),
 reason text NOT NULL CHECK(reason IN ('ORDERED_IN_ERROR','NO_LONGER_NEEDED','DELIVERY_DELAY','SAFETY')),
 buyer_ref uuid NOT NULL,
 amount_minor bigint NOT NULL CHECK(amount_minor>0),
 state text NOT NULL CHECK(state IN ('REQUESTED','DECLINED','PENDING_PAYMENT','FAILED','REFUNDED','REVIEW')),
 version bigint NOT NULL DEFAULT 1,
 decided_by uuid REFERENCES domain_accounts(id),
 decision text,
 request jsonb,
 facts jsonb,
 observation bigint NOT NULL DEFAULT 0,
 refunded_minor bigint NOT NULL DEFAULT 0 CHECK(refunded_minor>=0 AND refunded_minor<=amount_minor),
 requested_at timestamptz NOT NULL DEFAULT now(),
 acknowledged_at timestamptz,
 released_at timestamptz,
 reconcile_at timestamptz,
 CHECK((state='REQUESTED')=(decided_by IS NULL)),
 CHECK(state<>'REFUNDED' OR refunded_minor=amount_minor),
 CHECK((released_at IS NOT NULL)=(state IN ('REFUNDED','REVIEW'))),
 CHECK((request IS NULL)=(facts IS NULL)),
 CHECK(state IN ('REQUESTED','DECLINED') OR request IS NOT NULL)
);
CREATE INDEX vendor_line_cancellation_due ON vendor_line_cancellations(reconcile_at) WHERE reconcile_at IS NOT NULL;

CREATE VIEW vendor_order_line_progress AS
 SELECT l.id,
 CASE WHEN c.released_at IS NOT NULL THEN 'CANCELLED'
 WHEN c.state IN ('REQUESTED','PENDING_PAYMENT','FAILED') THEN 'CANCELLATION_PENDING'
 WHEN active.state IS NOT NULL THEN active.state
 WHEN accepted.qty>0 AND accepted.qty<(l.snapshot->>'quantity')::numeric THEN 'PARTIAL'
 WHEN accepted.qty>0 THEN 'ACCEPTED'
 WHEN o.state IN ('CANCELLED','EXPIRED','PAYMENT_PENDING','AWAITING_PAYMENT','AWAITING_SELLER') THEN o.state
 ELSE 'PAID' END state,
 trim_scale(accepted.qty)::text accepted_qty,
 trim_scale(returned.qty)::text returned_qty,
 CASE WHEN c.id IS NOT NULL THEN jsonb_build_object('id',c.id,'order_id',o.id,'line_id',l.id,'version',c.version,'state',c.state,'reason',c.reason,
 'decision',c.decision,'amount_minor',c.amount_minor,'refunded_minor',c.refunded_minor,'released_at',c.released_at) END cancellation
 FROM vendor_order_lines l JOIN vendor_seller_orders o ON o.id=l.order_id
 LEFT JOIN vendor_line_cancellations c ON c.line_id=l.id
 LEFT JOIN LATERAL (SELECT s.state FROM vendor_shipments s WHERE s.line_id=l.id AND s.state NOT IN ('ACCEPTED','CANCELLED')
 ORDER BY s.id DESC LIMIT 1) active ON true
 CROSS JOIN LATERAL (SELECT coalesce(sum(s.qty),0) qty FROM vendor_shipments s WHERE s.line_id=l.id AND s.state='ACCEPTED') accepted
 CROSS JOIN LATERAL (SELECT coalesce(sum(r.qty),0) qty FROM vendor_returns r WHERE r.line_id=l.id AND r.state IN ('REPLACED','REFUNDED')) returned;

-- Preserve the existing source definition and its dependents, including
-- provider_invoice_balances. Only the goods refund column and review flags
-- change. Never copy or replace a previously issued document.
-- +goose StatementBegin
DO $$
BEGIN
 EXECUTE 'CREATE VIEW provider_before_line_cancellation_sources AS ' || pg_get_viewdef('provider_commercial_sources'::regclass);
END $$;
-- +goose StatementEnd
CREATE OR REPLACE VIEW provider_commercial_sources AS
 SELECT s.source,s.source_id,s.workspace_id,s.role,s.direction,s.warehouse_id,
 CASE WHEN x.review THEN 'PAYMENT_REVIEW' ELSE s.source_state END source_state,
 (s.eligible OR s.source_state='CANCELLED' AND x.paid>0 AND s.verified_minor=s.amount_minor
 AND s.refunded_minor+x.paid=s.amount_minor) AND NOT x.review eligible,
 s.lines,s.amount_minor,s.tax_minor,s.discount_minor,s.deposit_minor,s.fee_minor,s.verified_minor,s.cash_minor,
 s.refunded_minor+x.paid refunded_minor,s.inventory_cost_minor,s.payment_ref
 FROM provider_before_line_cancellation_sources s
 CROSS JOIN LATERAL (SELECT coalesce(sum(c.refunded_minor),0)::bigint paid,
 coalesce(bool_or(c.state IN ('REVIEW','FAILED','PENDING_PAYMENT')),false) review
 FROM vendor_order_lines l JOIN vendor_line_cancellations c ON c.line_id=l.id
 WHERE s.source='GOODS' AND l.order_id=s.source_id) x;

ALTER VIEW provider_open_commitments RENAME TO provider_before_line_cancellation_commitments;
CREATE VIEW provider_open_commitments AS
 SELECT * FROM provider_before_line_cancellation_commitments
 UNION ALL SELECT o.workspace_id,'VENDOR','LINE_CANCELLATION',c.id
 FROM vendor_line_cancellations c JOIN vendor_order_lines l ON l.id=c.line_id JOIN vendor_seller_orders o ON o.id=l.order_id
 WHERE c.state NOT IN ('DECLINED','REFUNDED');

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM vendor_line_cancellations)
 THEN RAISE EXCEPTION 'retain order cancellation history'; END IF;
 EXECUTE 'CREATE OR REPLACE VIEW provider_commercial_sources AS ' || pg_get_viewdef('provider_before_line_cancellation_sources'::regclass);
END $$;
-- +goose StatementEnd
DROP VIEW provider_before_line_cancellation_sources;
DROP VIEW provider_open_commitments;
ALTER VIEW provider_before_line_cancellation_commitments RENAME TO provider_open_commitments;
DROP VIEW vendor_order_line_progress;
DROP TABLE vendor_line_cancellations;
