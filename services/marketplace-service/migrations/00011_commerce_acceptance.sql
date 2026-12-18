-- +goose Up
CREATE TABLE commerce_acceptances(
 checkout_id uuid PRIMARY KEY REFERENCES commerce_checkouts(id),
 id uuid NOT NULL UNIQUE,
 buyer_id uuid NOT NULL REFERENCES domain_accounts(id),
 digest text NOT NULL CHECK(length(digest)=64),
 snapshot jsonb NOT NULL,
 accepted_at timestamptz NOT NULL DEFAULT now()
);
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM commerce_acceptances) THEN
  RAISE EXCEPTION 'retain accepted checkout terms';
 END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE commerce_acceptances;
