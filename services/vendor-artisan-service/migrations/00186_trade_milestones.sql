-- +goose Up
ALTER TABLE artisan_booking_payments DROP CONSTRAINT artisan_booking_payments_model_check,
 ADD COLUMN milestone text NOT NULL DEFAULT '',
 ADD CONSTRAINT artisan_booking_payments_model_check CHECK(model IN ('','SERVICE_PERIOD','STAFFED_SHIFT','TRADE_MILESTONE')),
 ADD CONSTRAINT booking_milestone CHECK(CASE WHEN model='TRADE_MILESTONE' THEN length(trim(milestone)) BETWEEN 3 AND 160 AND callout_minor=0 ELSE milestone='' END);
ALTER TABLE provider_fee_previews DROP CONSTRAINT preview_family,
 ADD CONSTRAINT preview_family CHECK(
  (price_preview_id IS NOT NULL AND policy_key IN ('VENDOR_GOODS','VENDOR_WHOLESALE')) OR
  (job_quote_id IS NOT NULL AND policy_key IN ('ARTISAN_SERVICE','ARTISAN_TRADE')) OR
  (booking_payment_id IS NOT NULL AND policy_key IN ('ARTISAN_RECURRING','ARTISAN_MANPOWER','ARTISAN_TRADE')));
ALTER VIEW provider_invoice_periods RENAME TO provider_nontrade_periods;
CREATE VIEW provider_invoice_periods AS
 SELECT * FROM provider_nontrade_periods
 UNION ALL
 SELECT 'SERVICE',b.id,
 CASE WHEN b.state='CONFIRMED' AND b.visit_state='COMPLETED' AND h.booking_id IS NOT NULL AND q.id IS NOT NULL AND j.id IS NOT NULL
 THEN jsonb_build_object('kind','TRADE_MILESTONE','milestone',q.terms->>'milestone','quote_id',q.id,
 'quote_digest',q.digest,'booking_id',b.id,'booking_version',b.version,'accepted_at',h.created_at,
 'report_digest',h.digest,'agreement_digest',b.digest,'steps',q.terms->'steps') END
 FROM artisan_service_bookings b
 LEFT JOIN artisan_job_requests j ON j.booking_id=b.id AND j.buyer_ref=b.buyer_ref AND j.state='ACCEPTED'
 LEFT JOIN artisan_job_quotes q ON q.request_id=j.id AND q.digest=b.snapshot#>>'{quote,digest}' AND q.terms=b.snapshot->'quote'
 LEFT JOIN artisan_visit_history h ON h.booking_id=b.id AND h.version=b.version AND h.state='COMPLETED'
 AND h.action='accept' AND h.actor_ref=b.buyer_ref AND h.actor_domain='marketplace'
 AND h.digest=b.report_digest AND length(h.digest)=64
 WHERE b.contract_id IS NULL AND b.snapshot->'quote' ? 'milestone';
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM artisan_job_quotes WHERE terms ? 'milestone') THEN RAISE EXCEPTION 'retain trade milestone obligations'; END IF;
END $$;
-- +goose StatementEnd
DROP VIEW provider_invoice_periods;
ALTER VIEW provider_nontrade_periods RENAME TO provider_invoice_periods;
ALTER TABLE provider_fee_previews DROP CONSTRAINT preview_family,
 ADD CONSTRAINT preview_family CHECK(
  (price_preview_id IS NOT NULL AND policy_key IN ('VENDOR_GOODS','VENDOR_WHOLESALE')) OR
  (job_quote_id IS NOT NULL AND policy_key='ARTISAN_SERVICE') OR
  (booking_payment_id IS NOT NULL AND policy_key IN ('ARTISAN_RECURRING','ARTISAN_MANPOWER')));
ALTER TABLE artisan_booking_payments DROP CONSTRAINT booking_milestone, DROP COLUMN milestone,
 DROP CONSTRAINT artisan_booking_payments_model_check,
 ADD CONSTRAINT artisan_booking_payments_model_check CHECK(model IN ('','SERVICE_PERIOD','STAFFED_SHIFT'));
