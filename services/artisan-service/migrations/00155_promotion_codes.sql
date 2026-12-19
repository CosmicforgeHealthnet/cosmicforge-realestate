-- +goose Up
-- Existing primary coupons retain their promotion id. A pre-migration
-- quote can therefore still resolve its original authorization.
ALTER TABLE vendor_promotions ADD UNIQUE(id,variant_id);
CREATE TABLE vendor_coupon_codes (
 id uuid PRIMARY KEY,
 promotion_id uuid NOT NULL,
 variant_id uuid NOT NULL,
 code_digest text NOT NULL,
 issued_at timestamptz DEFAULT clock_timestamp(),
 retired_at timestamptz,
 FOREIGN KEY(promotion_id,variant_id) REFERENCES vendor_promotions(id,variant_id),
 UNIQUE(variant_id,code_digest),
 UNIQUE(promotion_id,id)
);
INSERT INTO vendor_coupon_codes(id,promotion_id,variant_id,code_digest,issued_at,retired_at)
 SELECT id,id,variant_id,code_digest,NULL,NULL FROM vendor_promotions;
CREATE TABLE vendor_quote_coupons (
 quote_id uuid NOT NULL REFERENCES vendor_commerce_quotes(id),
 promotion_id uuid NOT NULL,
 coupon_id uuid NOT NULL,
 PRIMARY KEY(quote_id,promotion_id),
 FOREIGN KEY(promotion_id,coupon_id) REFERENCES vendor_coupon_codes(promotion_id,id)
);
CREATE INDEX vendor_coupon_quoted ON vendor_quote_coupons(coupon_id);
CREATE TRIGGER fixed_coupon_quote BEFORE UPDATE OR DELETE ON vendor_quote_coupons
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
 IF EXISTS(SELECT FROM vendor_coupon_codes WHERE id<>promotion_id OR retired_at IS NOT NULL)
 OR EXISTS(SELECT FROM vendor_quote_coupons) THEN
  RAISE EXCEPTION 'retain coupon issuance and quote history';
 END IF;
END $$;
-- +goose StatementEnd
DROP TABLE vendor_quote_coupons,vendor_coupon_codes;
ALTER TABLE vendor_promotions DROP CONSTRAINT vendor_promotions_id_variant_id_key;
