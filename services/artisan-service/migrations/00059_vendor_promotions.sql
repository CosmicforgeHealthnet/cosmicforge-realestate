-- +goose Up
-- Pricing stays pinned to a single product revision. A redeemed use follows
-- its checkout hold through cancellation, expiry, payment and fulfilment.
CREATE TABLE vendor_promotions (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL REFERENCES provider_workspaces(id),
 product_id uuid NOT NULL,
 product_version bigint NOT NULL,
 variant_id uuid NOT NULL,
 code_digest text NOT NULL,
 minimum_minor bigint NOT NULL CHECK(minimum_minor BETWEEN 1 AND 9000000000000000),
 discount_minor bigint NOT NULL CHECK(discount_minor>0 AND discount_minor<minimum_minor),
 budget_minor bigint NOT NULL CHECK(budget_minor BETWEEN discount_minor AND 9000000000000000),
 max_uses integer NOT NULL CHECK(max_uses BETWEEN 1 AND 1000000),
 per_buyer integer NOT NULL CHECK(per_buyer BETWEEN 1 AND max_uses),
 starts_at timestamptz NOT NULL,
 ends_at timestamptz NOT NULL CHECK(ends_at>starts_at),
 withdrawn_at timestamptz,
 FOREIGN KEY(workspace_id,variant_id) REFERENCES vendor_product_skus(workspace_id,variant_id),
 FOREIGN KEY(product_id,product_version) REFERENCES vendor_product_versions(product_id,version),
 UNIQUE(variant_id,code_digest)
);
CREATE INDEX vendor_promo_owner ON vendor_promotions(workspace_id,id DESC);
CREATE TABLE vendor_promotion_uses (
 hold_id uuid NOT NULL REFERENCES vendor_checkout_holds(id),
 promotion_id uuid NOT NULL REFERENCES vendor_promotions(id),
 PRIMARY KEY(hold_id,promotion_id)
);
CREATE INDEX vendor_promo_spend ON vendor_promotion_uses(promotion_id);
CREATE TRIGGER fixed_promotion_use BEFORE UPDATE OR DELETE ON vendor_promotion_uses FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM vendor_promotions) THEN RAISE EXCEPTION 'retain discount authority and usage'; END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE vendor_promotion_uses,vendor_promotions;
