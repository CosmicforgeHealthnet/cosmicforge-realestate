-- +goose Up
-- Group already-booked vendor jobs. Each shipment keeps its independent
-- buyer authorization, manifest, proof, charge, exception and inspection.
CREATE TABLE vendor_delivery_routes (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL REFERENCES provider_workspaces(id),
 warehouse_id uuid NOT NULL REFERENCES vendor_warehouses(id),
 created_by uuid NOT NULL,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE TABLE vendor_delivery_stops (
 route_id uuid NOT NULL REFERENCES vendor_delivery_routes(id),
 position smallint NOT NULL CHECK(position BETWEEN 1 AND 25),
 job_id uuid UNIQUE NOT NULL REFERENCES vendor_transport_jobs(id),
 booked_version bigint NOT NULL CHECK(booked_version>0),
 PRIMARY KEY(route_id,position)
);
CREATE TRIGGER immutable_delivery_route BEFORE UPDATE OR DELETE ON vendor_delivery_routes
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
CREATE TRIGGER immutable_delivery_stop BEFORE UPDATE OR DELETE ON vendor_delivery_stops
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM vendor_delivery_routes) THEN RAISE EXCEPTION 'retain multi-stop delivery commitments'; END IF;
END $$;
-- +goose StatementEnd
DROP TABLE vendor_delivery_stops,vendor_delivery_routes;
