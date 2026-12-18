-- +goose Up
CREATE TABLE vendor_seller_orders (
 id uuid PRIMARY KEY,
 hold_id uuid NOT NULL REFERENCES vendor_checkout_holds(id),
 workspace_id uuid NOT NULL REFERENCES provider_workspaces(id),
 acceptance_ref uuid NOT NULL,
 terms_digest text NOT NULL CHECK(length(terms_digest)=64),
 policy_ref uuid NOT NULL,
 policy_version text NOT NULL,
 pickup jsonb NOT NULL,
 expires_at timestamptz NOT NULL,
 state text NOT NULL CHECK(state IN ('AWAITING_SELLER','AWAITING_PAYMENT','CANCELLED','EXPIRED')),
 version bigint NOT NULL DEFAULT 1,
 decided_by uuid REFERENCES domain_accounts(id),
 created_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(hold_id,workspace_id)
);
CREATE INDEX vendor_orders_queue ON vendor_seller_orders(workspace_id,id DESC);
CREATE TABLE vendor_order_lines (
 id uuid PRIMARY KEY,
 order_id uuid NOT NULL REFERENCES vendor_seller_orders(id),
 sku_id uuid NOT NULL,
 snapshot jsonb NOT NULL,
 tax_minor bigint NOT NULL CHECK(tax_minor>=0),
 fee_minor bigint NOT NULL CHECK(fee_minor>=0),
 UNIQUE(order_id,sku_id)
);
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM vendor_seller_orders) THEN
  RAISE EXCEPTION 'retain seller order history';
 END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE vendor_order_lines,vendor_seller_orders;
