-- +goose Up
CREATE TABLE vendor_pickup_windows (
 id uuid PRIMARY KEY,
 warehouse_id uuid NOT NULL REFERENCES vendor_warehouses(id),
 public_point text NOT NULL CHECK(length(public_point) BETWEEN 3 AND 300),
 starts_at timestamptz NOT NULL,
 ends_at timestamptz NOT NULL CHECK(ends_at>starts_at),
 capacity integer NOT NULL CHECK(capacity>0),
 created_by uuid NOT NULL REFERENCES domain_accounts(id),
 closed_at timestamptz,
 UNIQUE(id,warehouse_id)
);
CREATE INDEX vendor_pickup_upcoming ON vendor_pickup_windows(warehouse_id,starts_at) WHERE closed_at IS NULL;
CREATE TABLE vendor_pickup_reservations (
 hold_id uuid NOT NULL REFERENCES vendor_checkout_holds(id),
 warehouse_id uuid NOT NULL,
 window_id uuid NOT NULL,
 PRIMARY KEY(hold_id,warehouse_id),
 FOREIGN KEY(window_id,warehouse_id) REFERENCES vendor_pickup_windows(id,warehouse_id)
);
CREATE INDEX vendor_pickup_capacity ON vendor_pickup_reservations(window_id);
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM vendor_pickup_windows) THEN
  RAISE EXCEPTION 'retain pickup history';
 END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE vendor_pickup_reservations, vendor_pickup_windows;
