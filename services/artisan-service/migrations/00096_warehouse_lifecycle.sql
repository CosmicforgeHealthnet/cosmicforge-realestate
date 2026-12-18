-- +goose Up
ALTER TABLE vendor_warehouses
 ADD COLUMN version bigint NOT NULL DEFAULT 1 CHECK(version>0),
 ADD COLUMN kind text NOT NULL DEFAULT 'WAREHOUSE' CHECK(kind IN ('BRANCH','WAREHOUSE','SHOWROOM','FACTORY','DISTRIBUTION_CENTRE','PICKUP_POINT')),
 ADD COLUMN opening_hours text,
 ADD COLUMN coverage text[],
 ADD COLUMN bin_capacity integer CHECK(bin_capacity BETWEEN 1 AND 10000),
 ADD COLUMN closed_at timestamptz,
 ADD COLUMN closed_by uuid REFERENCES domain_accounts(id),
 ADD COLUMN closure_reason text,
 ADD CHECK ((closed_at IS NULL)=(closed_by IS NULL) AND (closed_at IS NULL)=(closure_reason IS NULL));
CREATE TABLE vendor_bins (
 id uuid PRIMARY KEY,
 warehouse_id uuid NOT NULL REFERENCES vendor_warehouses(id),
 label text NOT NULL CHECK(length(label) BETWEEN 1 AND 60),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 retired_at timestamptz,
 UNIQUE(warehouse_id,id)
);
CREATE UNIQUE INDEX vendor_active_bin_labels ON vendor_bins(warehouse_id,lower(label)) WHERE retired_at IS NULL;
ALTER TABLE vendor_stock_lots ADD COLUMN bin_id uuid,
 ADD FOREIGN KEY (warehouse_id,bin_id) REFERENCES vendor_bins(warehouse_id,id);
CREATE INDEX vendor_bin_contents ON vendor_stock_lots(bin_id) WHERE bin_id IS NOT NULL;
CREATE TABLE vendor_putaways (
 id uuid PRIMARY KEY,
 lot_id uuid NOT NULL REFERENCES vendor_stock_lots(id),
 version bigint NOT NULL,
 source_bin uuid REFERENCES vendor_bins(id),
 destination_bin uuid NOT NULL REFERENCES vendor_bins(id),
 actor_id uuid NOT NULL REFERENCES domain_accounts(id),
 recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 UNIQUE(lot_id,version)
);
CREATE TRIGGER vendor_putaway_guard BEFORE UPDATE OR DELETE ON vendor_putaways
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM vendor_bins) OR EXISTS(SELECT FROM vendor_warehouses WHERE version>1) THEN
  RAISE EXCEPTION 'retain location and bin history';
 END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE vendor_putaways;
ALTER TABLE vendor_stock_lots DROP COLUMN bin_id;
DROP TABLE vendor_bins;
ALTER TABLE vendor_warehouses DROP COLUMN version,DROP COLUMN kind,DROP COLUMN opening_hours,
 DROP COLUMN coverage,DROP COLUMN bin_capacity,DROP COLUMN closed_at,DROP COLUMN closed_by,DROP COLUMN closure_reason;
