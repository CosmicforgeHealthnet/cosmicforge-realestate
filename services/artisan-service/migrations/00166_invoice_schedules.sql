-- +goose Up
-- One recurring occurrence is one commercial source. Manufacturing phases
-- are breakdowns of one obligation and never additional receivables.
CREATE VIEW provider_invoice_periods AS
 SELECT 'SERVICE'::text AS source,b.id AS source_id,
 CASE WHEN b.state='CONFIRMED' AND b.visit_state='COMPLETED' AND h.booking_id IS NOT NULL AND c.id IS NOT NULL AND root.id IS NOT NULL
 THEN jsonb_build_object('kind','RECURRING','contract_id',b.contract_id,'booking_id',b.id,
 'contract_digest',root.digest,'booking_version',b.version,'accepted_at',h.created_at,
 'report_digest',h.digest,'starts_at',t.starts_at,'ends_at',t.ends_at,'time_zone',t.zone,
 'occurrence',t.occurrence,'slot_id',t.id,'agreement_digest',b.digest) END AS schedule
 FROM artisan_service_bookings b
 JOIN artisan_service_slots t ON t.id=b.slot_id
 LEFT JOIN artisan_service_bookings root ON root.id=b.contract_id AND root.buyer_ref=b.buyer_ref
 LEFT JOIN artisan_service_contracts c ON c.id=b.contract_id
 LEFT JOIN artisan_visit_history h ON h.booking_id=b.id AND h.version=b.version AND h.state='COMPLETED'
 AND h.action='accept' AND h.actor_ref=b.buyer_ref AND h.actor_domain='marketplace'
 AND h.digest=b.report_digest AND length(h.digest)=64
 WHERE b.contract_id IS NOT NULL
 UNION ALL
 SELECT 'MANUFACTURING',o.id,
 CASE WHEN x.complete AND x.principal=(q.snapshot->>'total_minor')::bigint
 THEN jsonb_build_object('kind','MANUFACTURING','order_id',o.id,'quote_version',o.quote_version,'milestones',x.phases) END
 FROM vendor_custom_orders o JOIN vendor_manufacturing_history q ON q.order_id=o.id AND q.version=o.quote_version
 CROSS JOIN LATERAL (
 SELECT sum(a.deposit_minor) AS principal,bool_and(a.amount_minor IS NOT NULL AND a.terms_digest IS NOT NULL) AS complete,
 jsonb_agg(jsonb_build_object('phase',a.phase,'payment_id',a.payment_id,'terms_digest',a.terms_digest,
 'principal_minor',a.deposit_minor,'tax_minor',a.amount_minor-a.deposit_minor,'amount_minor',a.amount_minor)
 ORDER BY CASE WHEN a.phase='DEPOSIT' THEN 0 ELSE 1 END) AS phases
 FROM vendor_factory_advances a WHERE a.order_id=o.id AND a.retired_at IS NULL
 ) x;

CREATE TABLE provider_invoice_versions (
 invoice_id uuid NOT NULL REFERENCES provider_commercial_invoices(id),
 version bigint NOT NULL CHECK(version>0),
 schedule jsonb CHECK(jsonb_typeof(schedule)='object'),
 lines jsonb NOT NULL CHECK(jsonb_typeof(lines)='array'),
 amount_minor bigint NOT NULL CHECK(amount_minor>0),
 tax_minor bigint,
 discount_minor bigint NOT NULL,
 deposit_minor bigint NOT NULL,
 recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(invoice_id,version)
);
CREATE TRIGGER invoice_version_fixed BEFORE UPDATE OR DELETE ON provider_invoice_versions
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM provider_invoice_versions) THEN RAISE EXCEPTION 'retain invoice revisions and period terms'; END IF;
END $$;
-- +goose StatementEnd
DROP TABLE provider_invoice_versions;
DROP VIEW provider_invoice_periods;
