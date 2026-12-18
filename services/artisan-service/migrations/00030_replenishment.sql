-- +goose Up
CREATE TABLE vendor_replenishment_rules (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL,
  warehouse_id uuid NOT NULL,
  sku_id uuid NOT NULL,
  unit text NOT NULL,
  threshold numeric(24,6) NOT NULL CHECK(threshold>=0),
  target numeric(24,6) NOT NULL CHECK(target>threshold OR (target=0 AND threshold=0)),
  version bigint NOT NULL CHECK(version>0),
  changed_by uuid NOT NULL REFERENCES domain_accounts(id),
  updated_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (warehouse_id,sku_id,unit),
  FOREIGN KEY(workspace_id,warehouse_id) REFERENCES vendor_warehouses(workspace_id,id),
  FOREIGN KEY(workspace_id,sku_id) REFERENCES vendor_product_skus(workspace_id,variant_id)
);
CREATE INDEX vendor_replenishment_workspace ON vendor_replenishment_rules(workspace_id,id);
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT 1 FROM vendor_replenishment_rules) THEN
  RAISE EXCEPTION 'retain warehouse replenishment settings';
 END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE vendor_replenishment_rules;
