-- +goose Up
-- Existing accepted terms, including pending legacy payments, are never
-- recategorized. A separate period or staffing charge still requires a
-- fresh approval from the buyer for exactly one completed visit.
ALTER TABLE artisan_booking_payments ADD COLUMN model text NOT NULL DEFAULT ''
 CHECK(model IN ('','SERVICE_PERIOD','STAFFED_SHIFT'));
ALTER TABLE provider_fee_previews DROP CONSTRAINT provider_fee_previews_check,
 DROP CONSTRAINT provider_fee_previews_check1,
 ADD COLUMN booking_payment_id uuid REFERENCES artisan_booking_payments(id),
 ADD CONSTRAINT preview_source CHECK(num_nonnulls(price_preview_id,job_quote_id,booking_payment_id)=1),
 ADD CONSTRAINT preview_family CHECK(
  (price_preview_id IS NOT NULL AND policy_key='VENDOR_GOODS') OR
  (job_quote_id IS NOT NULL AND policy_key='ARTISAN_SERVICE') OR
  (booking_payment_id IS NOT NULL AND policy_key IN ('ARTISAN_RECURRING','ARTISAN_MANPOWER')));
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM artisan_booking_payments WHERE model<>'') THEN RAISE EXCEPTION 'retain service payment models'; END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE provider_fee_previews DROP CONSTRAINT preview_source, DROP CONSTRAINT preview_family,
 DROP COLUMN booking_payment_id,
 ADD CONSTRAINT provider_fee_previews_check CHECK(num_nonnulls(price_preview_id,job_quote_id)=1),
 ADD CONSTRAINT provider_fee_previews_check1 CHECK((price_preview_id IS NOT NULL AND policy_key='VENDOR_GOODS') OR (job_quote_id IS NOT NULL AND policy_key='ARTISAN_SERVICE'));
ALTER TABLE artisan_booking_payments DROP COLUMN model;
