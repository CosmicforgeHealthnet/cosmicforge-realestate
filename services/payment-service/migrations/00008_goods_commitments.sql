-- +goose Up
CREATE TABLE goods_commitments (
 quote_id uuid PRIMARY KEY REFERENCES locked_quotes(quote_id),
 hold_ref uuid NOT NULL UNIQUE,
 fingerprint text NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now()
);
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM goods_commitments) THEN
  RAISE EXCEPTION 'retain goods commitments';
 END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE goods_commitments;
