-- +goose Up
-- Serial equipment uses a dedicated calendar. No quantity in a sale lot
-- is created or reserved by a rental.
CREATE TABLE vendor_equipment (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL REFERENCES provider_workspaces(id),
 product_id uuid NOT NULL,
 product_version bigint NOT NULL,
 warehouse_id uuid NOT NULL,
 serial text NOT NULL CHECK(length(serial) BETWEEN 2 AND 100),
 operator_required boolean NOT NULL,
 terms jsonb NOT NULL,
 state text NOT NULL DEFAULT 'UNINSPECTED' CHECK(state IN ('UNINSPECTED','SAFE','UNSAFE','MAINTENANCE','OUT','RETURNED')),
 version bigint NOT NULL DEFAULT 1,
 inspection_until timestamptz,
 UNIQUE(workspace_id,serial),
 FOREIGN KEY(product_id,product_version) REFERENCES vendor_product_versions(product_id,version),
 FOREIGN KEY(workspace_id,warehouse_id) REFERENCES vendor_warehouses(workspace_id,id)
);
CREATE TABLE vendor_equipment_logs (
 id uuid PRIMARY KEY,
 equipment_id uuid NOT NULL REFERENCES vendor_equipment(id),
 version bigint NOT NULL,
 action text NOT NULL, detail text NOT NULL, media_id uuid UNIQUE,
 starts_at timestamptz, ends_at timestamptz,
 actor_id uuid NOT NULL REFERENCES domain_accounts(id),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 UNIQUE(equipment_id,version)
);
CREATE INDEX equipment_block_times ON vendor_equipment_logs(equipment_id,starts_at,ends_at) WHERE action='maintenance';
CREATE TABLE vendor_rentals (
 id uuid PRIMARY KEY,
 equipment_id uuid NOT NULL REFERENCES vendor_equipment(id),
 buyer_ref uuid NOT NULL,
 operator_booking uuid REFERENCES artisan_service_bookings(id),
 starts_at timestamptz NOT NULL, ends_at timestamptz NOT NULL CHECK(ends_at>starts_at),
 expires_at timestamptz NOT NULL,
 state text NOT NULL CHECK(state IN ('QUOTED','HELD','PAYMENT_PENDING','CONFIRMED','OUT','OVERDUE','BREAKDOWN','RETURNED','REVIEW','DISPUTED','REFUND_DUE','CANCELLED','CLOSED','EXPIRED')),
 version bigint NOT NULL CHECK(version>0),
 agreement jsonb NOT NULL,
 payment_quote uuid UNIQUE,
 next_payment_check timestamptz NOT NULL DEFAULT now(),
 confirmed_at timestamptz,
 handed_at timestamptz,
 returned_at timestamptz,
 CHECK(returned_at IS NULL OR handed_at IS NOT NULL),
 CHECK(confirmed_at IS NULL OR payment_quote IS NOT NULL)
);
CREATE INDEX vendor_rental_followup ON vendor_rentals(next_payment_check) WHERE state IN ('PAYMENT_PENDING','REFUND_DUE','CLOSED');
CREATE INDEX vendor_rental_calendar ON vendor_rentals(equipment_id,starts_at,ends_at);
CREATE INDEX vendor_rental_buyer ON vendor_rentals(buyer_ref,id);
CREATE INDEX vendor_rental_due ON vendor_rentals(expires_at) WHERE state IN ('HELD','QUOTED');
CREATE INDEX vendor_rental_operator ON vendor_rentals(operator_booking) WHERE operator_booking IS NOT NULL;
CREATE TABLE vendor_rental_history (
 rental_id uuid NOT NULL REFERENCES vendor_rentals(id),
 version bigint NOT NULL, action text NOT NULL, state text NOT NULL,
 actor_id uuid, actor_kind text NOT NULL,
 agreement jsonb NOT NULL, detail text NOT NULL, media_id uuid UNIQUE,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(rental_id,version)
);
CREATE TRIGGER rental_history_immutable BEFORE UPDATE OR DELETE ON vendor_rental_history FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
CREATE TRIGGER equipment_log_immutable BEFORE UPDATE OR DELETE ON vendor_equipment_logs FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM vendor_equipment) THEN RAISE EXCEPTION 'retain rental contracts and inspection history'; END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE vendor_rental_history,vendor_rentals,vendor_equipment_logs,vendor_equipment;
