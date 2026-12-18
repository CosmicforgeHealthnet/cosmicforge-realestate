-- +goose Up
CREATE TABLE artisan_workmanship_warranties (
 id uuid PRIMARY KEY,
 booking_id uuid UNIQUE NOT NULL REFERENCES artisan_service_bookings(id),
 issuer text NOT NULL,
 terms text NOT NULL,
 starts_at timestamptz NOT NULL,
 ends_at timestamptz NOT NULL CHECK(ends_at>starts_at),
 state text NOT NULL CHECK(state IN ('ACTIVE','EXPIRED'))
);
CREATE INDEX artisan_warranty_due ON artisan_workmanship_warranties(ends_at) WHERE state='ACTIVE';
ALTER TABLE vendor_warranty_claims ALTER COLUMN warranty_id DROP NOT NULL,
 ADD COLUMN workmanship_id uuid REFERENCES artisan_workmanship_warranties(id),
 ADD CONSTRAINT claim_origin CHECK(num_nonnulls(warranty_id,workmanship_id)=1);
CREATE UNIQUE INDEX artisan_active_workmanship_claim ON vendor_warranty_claims(workmanship_id) WHERE workmanship_id IS NOT NULL AND state<>'ACCEPTED';
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM artisan_workmanship_warranties) THEN RAISE EXCEPTION 'retain workmanship coverage'; END IF;
END
$$;
-- +goose StatementEnd
DROP INDEX artisan_active_workmanship_claim;
ALTER TABLE vendor_warranty_claims DROP COLUMN workmanship_id,ALTER COLUMN warranty_id SET NOT NULL;
DROP TABLE artisan_workmanship_warranties;
