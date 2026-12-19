-- +goose Up
-- Existing shipments have no attributable historic packer or package count.
-- Only record real transitions after this migration.
CREATE TABLE vendor_shipment_handling (
 id uuid PRIMARY KEY,
 shipment_id uuid NOT NULL REFERENCES vendor_shipments(id),
 warehouse_id uuid NOT NULL REFERENCES vendor_warehouses(id),
 operation text NOT NULL CHECK (operation IN ('PICKED','PACKED')),
 order_version bigint NOT NULL CHECK (order_version>0),
 handled_by uuid NOT NULL REFERENCES domain_accounts(id),
 recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 packages integer CHECK (packages BETWEEN 1 AND 10000),
 lots jsonb NOT NULL CHECK (jsonb_typeof(lots)='array' AND jsonb_array_length(lots)>0),
 UNIQUE(shipment_id,operation),
 CHECK (operation='PACKED' OR packages IS NULL)
);
CREATE INDEX vendor_handling_location ON vendor_shipment_handling(warehouse_id,recorded_at DESC,id);
CREATE TRIGGER vendor_handling_guard BEFORE UPDATE OR DELETE ON vendor_shipment_handling
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
-- +goose Down
DROP TABLE vendor_shipment_handling;
