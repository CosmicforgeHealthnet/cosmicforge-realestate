-- +goose Up
ALTER TABLE commerce_checkouts DROP CONSTRAINT commerce_checkouts_state_check,
 ADD CHECK(state IN ('DRAFT','QUOTED','HELD','CANCELLED','EXPIRED','PAYMENT_PENDING','PAID','PAYMENT_FAILED'));
CREATE TABLE commerce_collections(
 checkout_id uuid PRIMARY KEY REFERENCES commerce_checkouts(id),
 quote_ref uuid NOT NULL UNIQUE REFERENCES commerce_acceptances(id),
 locked_quote jsonb NOT NULL,
 policy_version text NOT NULL,
 requires_custody boolean NOT NULL,
 authorized_at timestamptz NOT NULL DEFAULT now(),
 intent_ref uuid UNIQUE,
 allocation_ref uuid UNIQUE,
 payment_state text NOT NULL DEFAULT 'UNCOMMITTED'
);
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM commerce_collections) THEN
  RAISE EXCEPTION 'retain authorized payment history';
 END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE commerce_collections;
ALTER TABLE commerce_checkouts DROP CONSTRAINT commerce_checkouts_state_check,
 ADD CHECK(state IN ('DRAFT','QUOTED','HELD','CANCELLED','EXPIRED'));
