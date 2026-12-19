-- +goose Up
-- Property supply uses a locked quote and allocation without a marketplace
-- checkout. Preserve the checkout foreign key for every original variant.
ALTER TABLE goods_refund_reviews
 DROP CONSTRAINT goods_refund_reviews_quote_id_fkey,
 ADD CONSTRAINT goods_review_quote FOREIGN KEY(quote_id) REFERENCES locked_quotes(quote_id),
 ADD COLUMN checkout_quote_id uuid GENERATED ALWAYS AS
   (CASE WHEN component_ref <> 'goods' THEN quote_id END) STORED REFERENCES goods_commitments(quote_id);
CREATE UNIQUE INDEX property_return_per_invoice ON goods_refund_reviews(quote_id) WHERE component_ref='goods';

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM goods_refund_reviews WHERE component_ref='goods') THEN
  RAISE EXCEPTION 'retain property return review evidence';
 END IF;
END $$;
-- +goose StatementEnd
DROP INDEX property_return_per_invoice;
ALTER TABLE goods_refund_reviews DROP COLUMN checkout_quote_id, DROP CONSTRAINT goods_review_quote,
 ADD CONSTRAINT goods_refund_reviews_quote_id_fkey FOREIGN KEY(quote_id) REFERENCES goods_commitments(quote_id);
