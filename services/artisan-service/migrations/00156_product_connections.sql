-- +goose Up
-- Link sets can be replaced without editing either published contract.
-- An empty revision removes the entire previous set.
CREATE TABLE vendor_product_connections(
 product_id uuid NOT NULL,
 product_version bigint NOT NULL,
 revision bigint NOT NULL CHECK(revision>0),
 connections jsonb NOT NULL CHECK(jsonb_typeof(connections)='array' AND jsonb_array_length(connections)<=12),
 created_by uuid NOT NULL REFERENCES domain_accounts(id),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(product_id,product_version,revision),
 FOREIGN KEY(product_id,product_version) REFERENCES vendor_product_versions(product_id,version)
);
CREATE TRIGGER vendor_product_connections_guard BEFORE UPDATE OR DELETE ON vendor_product_connections
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
 IF EXISTS(SELECT FROM vendor_product_connections) THEN
  RAISE EXCEPTION 'retain recorded product links';
 END IF;
END $$;
-- +goose StatementEnd
DROP TABLE vendor_product_connections;
