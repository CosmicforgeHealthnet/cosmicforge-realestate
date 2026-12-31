-- +goose Up
-- What a customer started to pay from their own account. The accepted terms
-- and the intent stay in the financial bindings; this row says who asked and
-- whether the money that arrived was divided among the owners.
CREATE TABLE customer_collections (
    business_type        text NOT NULL CHECK (business_type IN ('rent_obligation','deposit_obligation','closing_milestone','shortlet_booking','shortlet_booking_extension')),
    business_id          uuid NOT NULL,
    property_id          uuid NOT NULL REFERENCES properties (id),
    owner_account_id     uuid NOT NULL REFERENCES owner_accounts (account_id),
    customer_ref_id      uuid NOT NULL,
    deposit_authority_id uuid,
    state                text NOT NULL DEFAULT 'OPEN' CHECK (state IN ('OPEN','DIVIDED','LEFT_TO_OWNER','ENDED')),
    reason_code          text CHECK (reason_code ~ '^[A-Z][A-Z0-9_]{1,63}$'),
    attempts             integer NOT NULL DEFAULT 0,
    next_attempt_at      timestamptz NOT NULL,
    created_at           timestamptz NOT NULL,
    updated_at           timestamptz NOT NULL,
    PRIMARY KEY (business_type, business_id)
);
CREATE INDEX customer_collections_due ON customer_collections (next_attempt_at) WHERE state IN ('OPEN','LEFT_TO_OWNER');

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN IF EXISTS (SELECT FROM customer_collections) THEN RAISE EXCEPTION 'customers started payments that are kept here'; END IF; END $$;
-- +goose StatementEnd
DROP TABLE customer_collections;
