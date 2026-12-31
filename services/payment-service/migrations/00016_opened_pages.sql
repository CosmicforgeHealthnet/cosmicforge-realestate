-- +goose Up
-- When the provider was last asked about a payment page that was opened. The
-- provider's notice can get lost, and the customer may never come back.
CREATE TABLE collection_checks (
 intent_id uuid PRIMARY KEY REFERENCES payment_intents(intent_id),
 checks integer NOT NULL DEFAULT 1 CHECK(checks>0),
 last_error_code text,
 next_at timestamptz NOT NULL,
 updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX payment_intents_opened ON payment_intents(created_at) WHERE state='INITIALIZED';

-- +goose Down
DROP INDEX payment_intents_opened;
DROP TABLE collection_checks;
