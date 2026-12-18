-- +goose Up
-- One statement snapshot per capture. Cost is original lot cost, rounded
-- once per lot. Never combine currencies or value third-party custody.
CREATE TABLE vendor_valuation_snapshots (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL REFERENCES provider_workspaces(id),
 captured_by uuid NOT NULL,
 captured_at timestamptz NOT NULL,
 period text NOT NULL CHECK(period=to_char(captured_at AT TIME ZONE 'UTC','YYYY-MM')),
 totals jsonb NOT NULL CHECK(jsonb_typeof(totals)='object'),
 uncosted_lots bigint NOT NULL CHECK(uncosted_lots>=0),
 external_lots bigint NOT NULL CHECK(external_lots>=0),
 lot_count bigint NOT NULL CHECK(lot_count>=uncosted_lots+external_lots),
 FOREIGN KEY(workspace_id,captured_by) REFERENCES provider_workspace_memberships(workspace_id,account_id)
);
CREATE INDEX vendor_valuations_workspace ON vendor_valuation_snapshots(workspace_id,id DESC);
CREATE TABLE vendor_valuation_lines (
 snapshot_id uuid NOT NULL REFERENCES vendor_valuation_snapshots(id),
 lot_id uuid NOT NULL REFERENCES vendor_stock_lots(id),
 version bigint NOT NULL,
 warehouse_id uuid NOT NULL REFERENCES vendor_warehouses(id),
 sku_id uuid NOT NULL,
 unit text NOT NULL,
 owner_ref text NOT NULL,
 on_hand numeric(30,6) NOT NULL CHECK(on_hand>0),
 held numeric(30,6) NOT NULL CHECK(held>=0 AND held<=on_hand),
 expired boolean NOT NULL,
 unit_cost_minor bigint CHECK(unit_cost_minor>=0),
 currency text,
 value_minor numeric(48,0),
 PRIMARY KEY(snapshot_id,lot_id),
 CHECK((unit_cost_minor IS NULL)=(currency IS NULL) AND (currency IS NULL)=(value_minor IS NULL)),
 CHECK(owner_ref='VENDOR' OR unit_cost_minor IS NULL),
 CHECK(value_minor=round(on_hand*unit_cost_minor))
);
CREATE TRIGGER fixed_valuation BEFORE UPDATE OR DELETE ON vendor_valuation_snapshots FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
CREATE TRIGGER fixed_valuation_line BEFORE UPDATE OR DELETE ON vendor_valuation_lines FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM vendor_valuation_snapshots) THEN RAISE EXCEPTION 'retain inventory valuations'; END IF;
END $$;
-- +goose StatementEnd
DROP TABLE vendor_valuation_lines,vendor_valuation_snapshots;
