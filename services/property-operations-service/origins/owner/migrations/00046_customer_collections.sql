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

-- A payment that failed or expired. Its terms move here word for word, so
-- that the bill can be paid again. Nothing that collected money comes here.
CREATE TABLE ended_collections (
    intent_id        uuid PRIMARY KEY,
    quote_id         uuid NOT NULL UNIQUE,
    business_type    text NOT NULL,
    business_id      uuid NOT NULL,
    property_id      uuid NOT NULL REFERENCES properties (id),
    owner_account_id uuid NOT NULL REFERENCES owner_accounts (account_id),
    state            text NOT NULL CHECK (state IN ('VERIFIED_FAILURE','CANCELLED')),
    binding          jsonb NOT NULL,
    ended_at         timestamptz NOT NULL
);
CREATE INDEX ended_collections_business ON ended_collections (business_type, business_id);
-- +goose StatementBegin
CREATE FUNCTION guard_ended_collection() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'ended payments are kept as they were'; END $$;
CREATE TRIGGER ended_collection_kept BEFORE UPDATE OR DELETE ON ended_collections FOR EACH ROW EXECUTE FUNCTION guard_ended_collection();
CREATE TRIGGER ended_collections_kept BEFORE TRUNCATE ON ended_collections EXECUTE FUNCTION guard_ended_collection();
CREATE OR REPLACE FUNCTION guard_financial_core_collection() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF TG_OP='DELETE' AND OLD.observed_state IN ('VERIFIED_FAILURE','CANCELLED') THEN
  IF EXISTS (SELECT FROM ended_collections e WHERE e.intent_id=OLD.intent_id AND e.quote_id=OLD.quote_id) THEN RETURN OLD; END IF;
 END IF;
 IF TG_OP='DELETE' OR TG_OP='TRUNCATE' THEN RAISE EXCEPTION 'financial observation retained'; END IF;
 IF (to_jsonb(OLD)-ARRAY['observed_state','settlement_state','updated_at'])<>(to_jsonb(NEW)-ARRAY['observed_state','settlement_state','updated_at']) THEN RAISE EXCEPTION 'accepted financial binding immutable'; END IF;
 RETURN NEW;
END $$;
CREATE OR REPLACE FUNCTION guard_core_business_binding() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF TG_OP='DELETE' AND OLD.observed_state IN ('VERIFIED_FAILURE','CANCELLED') THEN
  IF EXISTS (SELECT FROM ended_collections e WHERE e.intent_id=OLD.intent_id AND e.quote_id=OLD.quote_id) THEN RETURN OLD; END IF;
 END IF;
 IF TG_OP='DELETE' OR TG_OP='TRUNCATE' THEN RAISE EXCEPTION 'financial business binding retained'; END IF;
 IF (to_jsonb(OLD)-ARRAY['observed_state','settlement_state','updated_at'])<>(to_jsonb(NEW)-ARRAY['observed_state','settlement_state','updated_at']) THEN RAISE EXCEPTION 'financial business terms immutable'; END IF;
 RETURN NEW;
END $$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN IF EXISTS (SELECT FROM customer_collections) THEN RAISE EXCEPTION 'customers started payments that are kept here'; END IF; END $$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION guard_financial_core_collection() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF TG_OP='DELETE' OR TG_OP='TRUNCATE' THEN RAISE EXCEPTION 'financial observation retained'; END IF;
 IF (to_jsonb(OLD)-ARRAY['observed_state','settlement_state','updated_at'])<>(to_jsonb(NEW)-ARRAY['observed_state','settlement_state','updated_at']) THEN RAISE EXCEPTION 'accepted financial binding immutable'; END IF;
 RETURN NEW;
END $$;
CREATE OR REPLACE FUNCTION guard_core_business_binding() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF TG_OP='DELETE' OR TG_OP='TRUNCATE' THEN RAISE EXCEPTION 'financial business binding retained'; END IF;
 IF (to_jsonb(OLD)-ARRAY['observed_state','settlement_state','updated_at'])<>(to_jsonb(NEW)-ARRAY['observed_state','settlement_state','updated_at']) THEN RAISE EXCEPTION 'financial business terms immutable'; END IF;
 RETURN NEW;
END $$;
-- +goose StatementEnd
DROP TABLE ended_collections;
DROP FUNCTION guard_ended_collection();
DROP TABLE customer_collections;
