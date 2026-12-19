-- +goose Up
ALTER TABLE vendor_price_books
 ADD COLUMN minimum_qty numeric(24,6) CHECK(minimum_qty>0),
 ADD COLUMN starts_at timestamptz,
 ADD COLUMN ends_at timestamptz,
 ADD CHECK(starts_at IS NULL OR ends_at IS NULL OR starts_at<ends_at);
CREATE TABLE vendor_price_audiences (
 id uuid PRIMARY KEY,
 price_book_id uuid NOT NULL REFERENCES vendor_price_books(id),
 warehouse_id uuid REFERENCES vendor_warehouses(id),
 prior_order_id uuid REFERENCES vendor_seller_orders(id),
 completed_orders integer CHECK(completed_orders BETWEEN 1 AND 1000),
 tiers jsonb NOT NULL CHECK(jsonb_typeof(tiers)='array' AND jsonb_array_length(tiers) BETWEEN 1 AND 100),
 CHECK(num_nonnulls(warehouse_id,prior_order_id,completed_orders)=1),
 UNIQUE(price_book_id,warehouse_id),
 UNIQUE(price_book_id,prior_order_id),
 UNIQUE(price_book_id,completed_orders)
);
CREATE TRIGGER vendor_price_book_immutable BEFORE UPDATE OR DELETE ON vendor_price_books
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
CREATE TRIGGER vendor_price_audience_immutable BEFORE UPDATE OR DELETE ON vendor_price_audiences
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
CREATE INDEX vendor_price_order_history ON vendor_seller_orders(workspace_id,hold_id) WHERE state='COLLECTED';
CREATE INDEX vendor_buyer_quote_history ON vendor_commerce_quotes(buyer_ref,id);

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM vendor_price_audiences) OR EXISTS(SELECT FROM vendor_price_books WHERE minimum_qty IS NOT NULL OR starts_at IS NOT NULL OR ends_at IS NOT NULL) THEN
  RAISE EXCEPTION 'retain scoped price history';
 END IF;
END
$$;
-- +goose StatementEnd
DROP INDEX vendor_price_order_history,vendor_buyer_quote_history;
DROP TABLE vendor_price_audiences;
DROP TRIGGER vendor_price_book_immutable ON vendor_price_books;
ALTER TABLE vendor_price_books DROP COLUMN minimum_qty,DROP COLUMN starts_at,DROP COLUMN ends_at;
