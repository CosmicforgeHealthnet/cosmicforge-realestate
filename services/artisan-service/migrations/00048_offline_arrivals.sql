-- +goose Up
CREATE TABLE artisan_arrival_reports (
 booking_id uuid PRIMARY KEY REFERENCES artisan_service_bookings(id),
 worker_id uuid NOT NULL REFERENCES domain_accounts(id),
 booking_version bigint NOT NULL,
 observed_at timestamptz NOT NULL,
 received_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 CHECK(observed_at<=received_at)
);
CREATE TRIGGER artisan_arrival_guard BEFORE UPDATE OR DELETE ON artisan_arrival_reports
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM artisan_arrival_reports) THEN RAISE EXCEPTION 'retain arrival reports'; END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE artisan_arrival_reports;
