-- +goose Up
-- Attach the terms issued on acceptance to future project receipts. Do not
-- backfill old handovers, whose digests predate this optional projection.
CREATE TABLE project_trade_warranties (
 request_id uuid PRIMARY KEY REFERENCES project_supply_requests(id),
 booking_id uuid UNIQUE NOT NULL REFERENCES artisan_service_bookings(id),
 warranty_id uuid UNIQUE NOT NULL REFERENCES artisan_workmanship_warranties(id),
 terms text NOT NULL CHECK(length(terms)>0),
 starts_at timestamptz NOT NULL,
 ends_at timestamptz NOT NULL CHECK(ends_at>starts_at)
);
CREATE TRIGGER project_trade_warranty_immutable BEFORE UPDATE OR DELETE ON project_trade_warranties
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM project_trade_warranties) THEN
 RAISE EXCEPTION 'retain signed project warranty terms';
 END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE project_trade_warranties;
