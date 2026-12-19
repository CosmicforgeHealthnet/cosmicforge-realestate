-- +goose Up
ALTER TABLE vendor_price_books ADD COLUMN wholesale boolean NOT NULL DEFAULT false,
 ADD CONSTRAINT wholesale_minimum CHECK(NOT wholesale OR minimum_qty IS NOT NULL AND minimum_qty>0);
ALTER TABLE provider_fee_previews DROP CONSTRAINT preview_family,
 ADD CONSTRAINT preview_family CHECK(
  (price_preview_id IS NOT NULL AND policy_key IN ('VENDOR_GOODS','VENDOR_WHOLESALE')) OR
  (job_quote_id IS NOT NULL AND policy_key='ARTISAN_SERVICE') OR
  (booking_payment_id IS NOT NULL AND policy_key IN ('ARTISAN_RECURRING','ARTISAN_MANPOWER')));
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM vendor_price_books WHERE wholesale) THEN RAISE EXCEPTION 'retain wholesale pricing mandates'; END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE provider_fee_previews DROP CONSTRAINT preview_family,
 ADD CONSTRAINT preview_family CHECK(
  (price_preview_id IS NOT NULL AND policy_key='VENDOR_GOODS') OR
  (job_quote_id IS NOT NULL AND policy_key='ARTISAN_SERVICE') OR
  (booking_payment_id IS NOT NULL AND policy_key IN ('ARTISAN_RECURRING','ARTISAN_MANPOWER')));
ALTER TABLE vendor_price_books DROP CONSTRAINT wholesale_minimum, DROP COLUMN wholesale;
