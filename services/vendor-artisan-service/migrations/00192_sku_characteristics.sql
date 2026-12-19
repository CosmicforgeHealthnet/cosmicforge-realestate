-- +goose Up
ALTER TABLE vendor_product_skus ADD COLUMN characteristics jsonb NOT NULL DEFAULT '{}'::jsonb,
 ADD CONSTRAINT sku_characteristics CHECK(
 jsonb_typeof(characteristics)='object' AND
 characteristics - ARRAY['colour','width_mm','height_mm','depth_mm','upholstery','style','seating_capacity','configuration','mattress_size']::text[]='{}'::jsonb
 );
CREATE TRIGGER sku_characteristics_fixed BEFORE UPDATE OF characteristics ON vendor_product_skus
 FOR EACH ROW WHEN (OLD.characteristics IS DISTINCT FROM NEW.characteristics) EXECUTE FUNCTION vendor_stock_immutable();

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM vendor_product_skus WHERE characteristics <> '{}'::jsonb) THEN
  RAISE EXCEPTION 'retain issued variant characteristics';
 END IF;
END $$;
-- +goose StatementEnd
DROP TRIGGER sku_characteristics_fixed ON vendor_product_skus;
ALTER TABLE vendor_product_skus DROP COLUMN characteristics;
