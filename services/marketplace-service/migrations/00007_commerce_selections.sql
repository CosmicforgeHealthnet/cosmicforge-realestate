-- +goose Up
-- These are buyer selections only. Prices and stock are confirmed by Provider.
CREATE TABLE commerce_selections (
 id uuid PRIMARY KEY,
 account_id uuid NOT NULL REFERENCES domain_accounts(id),
 kind text NOT NULL CHECK(kind IN ('SAVED','COMPARE','CART')),
 product_id uuid NOT NULL,
 product_version bigint NOT NULL CHECK(product_version>0),
 variant_id uuid NOT NULL,
 unit text NOT NULL,
 quantity numeric(24,6) NOT NULL CHECK(quantity>0),
 version bigint NOT NULL DEFAULT 1,
 created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(account_id,kind,product_id,variant_id)
);
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT 1 FROM commerce_selections) THEN
  RAISE EXCEPTION 'retain buyer selections';
 END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE commerce_selections;
