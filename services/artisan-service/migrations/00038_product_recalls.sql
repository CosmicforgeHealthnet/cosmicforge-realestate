-- +goose Up
ALTER TABLE vendor_products ADD COLUMN recall_state text NOT NULL DEFAULT '' CHECK(recall_state IN ('','PENDING','RECALLED'));
CREATE TABLE vendor_recall_cases (
 id uuid PRIMARY KEY,
 product_id uuid NOT NULL REFERENCES vendor_products(id),
 product_version bigint NOT NULL,
 reported_by uuid NOT NULL,
 reason text NOT NULL,
 state text NOT NULL CHECK(state IN ('PENDING','RECALLED','CLEARED')),
 created_at timestamptz NOT NULL DEFAULT now(),
 reconcile_at timestamptz NOT NULL DEFAULT now(),
 admin_case uuid UNIQUE,
 decided_at timestamptz,
 FOREIGN KEY(product_id,product_version) REFERENCES vendor_product_versions(product_id,version)
);
CREATE UNIQUE INDEX vendor_product_recall_block ON vendor_recall_cases(product_id) WHERE state<>'CLEARED';
CREATE INDEX vendor_product_recall_due ON vendor_recall_cases(reconcile_at) WHERE state='PENDING';
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM vendor_recall_cases) THEN
  RAISE EXCEPTION 'retain recall history';
 END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE vendor_recall_cases;
ALTER TABLE vendor_products DROP COLUMN recall_state;
