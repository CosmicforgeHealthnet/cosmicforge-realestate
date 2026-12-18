-- +goose Up
CREATE TABLE artisan_emergency_caps (
    booking_id uuid NOT NULL,
    version bigint NOT NULL,
    buyer_ref uuid NOT NULL,
    booking_digest text NOT NULL CHECK(length(booking_digest)=64),
    previous_minor bigint NOT NULL CHECK(previous_minor>0),
    cap_minor bigint NOT NULL CHECK(cap_minor>previous_minor AND cap_minor<=9000000000000000),
    reason text NOT NULL CHECK(length(reason) BETWEEN 3 AND 1500),
    authorized_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY(booking_id,version),
    FOREIGN KEY(booking_id,version) REFERENCES artisan_visit_history(booking_id,version) DEFERRABLE INITIALLY DEFERRED
);
CREATE TRIGGER artisan_emergency_cap_fixed BEFORE UPDATE OR DELETE ON artisan_emergency_caps
    FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM artisan_emergency_caps) THEN RAISE EXCEPTION 'retain authorized emergency limits'; END IF;
END $$;
-- +goose StatementEnd
DROP TABLE artisan_emergency_caps;
