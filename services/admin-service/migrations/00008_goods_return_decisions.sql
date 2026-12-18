-- +goose Up
CREATE TABLE admin_goods_return_delivery (
 case_id uuid PRIMARY KEY REFERENCES review_cases(id),
 payload jsonb NOT NULL,
 next_attempt timestamptz DEFAULT now(),
 delivered_at timestamptz
);
CREATE INDEX admin_goods_due ON admin_goods_return_delivery(next_attempt) WHERE next_attempt IS NOT NULL;
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM admin_goods_return_delivery) THEN
  RAISE EXCEPTION 'retain signed return decisions';
 END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE admin_goods_return_delivery;
