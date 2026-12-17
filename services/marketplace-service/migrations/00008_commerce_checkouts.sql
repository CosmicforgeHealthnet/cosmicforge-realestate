-- +goose Up
CREATE TABLE commerce_checkouts (
 id uuid PRIMARY KEY,
 account_id uuid NOT NULL REFERENCES domain_accounts(id),
 lines jsonb NOT NULL,
 state text NOT NULL CHECK(state IN ('DRAFT','QUOTED','CANCELLED')),
 version bigint NOT NULL DEFAULT 1,
 quote jsonb,
 created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX buyer_commerce_checkouts ON commerce_checkouts(account_id,id);
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT 1 FROM commerce_checkouts) THEN
  RAISE EXCEPTION 'retain checkout history';
 END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE commerce_checkouts;
