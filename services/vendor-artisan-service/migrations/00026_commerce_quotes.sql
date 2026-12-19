-- +goose Up
CREATE TABLE vendor_commerce_quotes (
 id uuid PRIMARY KEY,
 buyer_ref uuid NOT NULL,
 checkout_ref uuid NOT NULL UNIQUE,
 digest text NOT NULL CHECK(length(digest)=64),
 snapshot jsonb NOT NULL,
 expires_at timestamptz NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now()
);
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT 1 FROM vendor_commerce_quotes) THEN
  RAISE EXCEPTION 'retain buyer quote history';
 END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE vendor_commerce_quotes;
