-- +goose Up

-- What a customer and the holder of a place say to each other. A
-- conversation belongs to one record of the customer and ends with it.
CREATE TABLE property_operations.customer_threads (
    id uuid PRIMARY KEY,
    customer_id uuid NOT NULL,
    source_domain text NOT NULL CHECK (source_domain IN ('individual-owner','business-operations')),
    kind text NOT NULL,
    record_id uuid NOT NULL,
    property_id uuid NOT NULL,
    title text NOT NULL CHECK (length(title) <= 300),
    customer_name text NOT NULL CHECK (length(btrim(customer_name)) BETWEEN 1 AND 120),
    -- How to reach a side directly. It is shown only while both gave theirs.
    customer_contact text CHECK (length(btrim(customer_contact)) BETWEEN 5 AND 200),
    holder_contact text CHECK (length(btrim(holder_contact)) BETWEEN 5 AND 200),
    customer_read uuid,
    holder_read uuid,
    last_customer uuid,
    last_holder uuid,
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    UNIQUE (customer_id,source_domain,kind,record_id)
);
CREATE INDEX customer_threads_property ON property_operations.customer_threads(source_domain,property_id,updated_at DESC,id);

CREATE TABLE property_operations.customer_thread_messages (
    id uuid PRIMARY KEY,
    thread_id uuid NOT NULL REFERENCES property_operations.customer_threads(id),
    side text NOT NULL CHECK (side IN ('CUSTOMER','HOLDER')),
    author_id uuid NOT NULL,
    body text NOT NULL CHECK (length(btrim(body)) BETWEEN 1 AND 4000),
    files uuid[] NOT NULL DEFAULT '{}' CHECK (cardinality(files) <= 5),
    -- PAYMENT_OUTSIDE: the text names bank details or asks for a direct payment.
    warnings text[] NOT NULL DEFAULT '{}' CHECK (warnings <@ '{PAYMENT_OUTSIDE,CONTACT_DETAILS}'::text[]),
    created_at timestamptz NOT NULL
);
CREATE INDEX customer_thread_messages_list ON property_operations.customer_thread_messages(thread_id,id DESC);
CREATE TRIGGER customer_thread_messages_fixed BEFORE UPDATE OR DELETE ON property_operations.customer_thread_messages FOR EACH ROW EXECUTE FUNCTION property_operations.passport_fixed();

CREATE TABLE property_operations.customer_calls (
    id uuid PRIMARY KEY,
    thread_id uuid NOT NULL REFERENCES property_operations.customer_threads(id),
    asked_by text NOT NULL CHECK (asked_by IN ('CUSTOMER','HOLDER')),
    mode text NOT NULL CHECK (mode IN ('VOICE','VIDEO')),
    starts_at timestamptz NOT NULL,
    topic text NOT NULL CHECK (length(btrim(topic)) BETWEEN 3 AND 300),
    state text NOT NULL DEFAULT 'ASKED' CHECK (state IN ('ASKED','AGREED','DECLINED','CANCELLED')),
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL
);
CREATE UNIQUE INDEX customer_calls_one_open ON property_operations.customer_calls(thread_id) WHERE state='ASKED';
CREATE INDEX customer_calls_list ON property_operations.customer_calls(thread_id,id DESC);

-- What a customer says about a deal that took place. One deal, one review.
CREATE TABLE property_operations.place_reviews (
    id uuid PRIMARY KEY,
    customer_id uuid NOT NULL,
    source_domain text NOT NULL CHECK (source_domain IN ('individual-owner','business-operations')),
    kind text NOT NULL CHECK (kind IN ('viewing','tenancy','shortlet','sale','sale_transaction','land_transaction','development_allocation')),
    record_id uuid NOT NULL,
    listing_id uuid,
    property_id uuid NOT NULL,
    overall integer NOT NULL CHECK (overall BETWEEN 1 AND 5),
    accuracy integer CHECK (accuracy BETWEEN 1 AND 5),
    communication integer CHECK (communication BETWEEN 1 AND 5),
    cleanliness integer CHECK (cleanliness BETWEEN 1 AND 5),
    maintenance integer CHECK (maintenance BETWEEN 1 AND 5),
    safety integer CHECK (safety BETWEEN 1 AND 5),
    value integer CHECK (value BETWEEN 1 AND 5),
    service integer CHECK (service BETWEEN 1 AND 5),
    body text NOT NULL DEFAULT '' CHECK (length(body) <= 4000),
    benefit text NOT NULL DEFAULT '' CHECK (length(benefit) <= 300),
    state text NOT NULL DEFAULT 'PUBLISHED' CHECK (state IN ('PUBLISHED','CHALLENGED','REMOVED','APPEALED')),
    response text NOT NULL DEFAULT '' CHECK (length(response) <= 2000),
    responded_at timestamptz,
    challenge text NOT NULL DEFAULT '' CHECK (challenge IN ('','FACTUALLY_WRONG','NOT_THIS_PLACE','ABUSIVE','PRIVATE_DATA','FRAUDULENT')),
    challenge_note text NOT NULL DEFAULT '' CHECK (length(challenge_note) <= 2000),
    challenged_at timestamptz,
    decision_reason text NOT NULL DEFAULT '' CHECK (length(decision_reason) <= 2000),
    decided_by uuid,
    decided_at timestamptz,
    appeal text NOT NULL DEFAULT '' CHECK (length(appeal) <= 2000),
    appeal_closed boolean NOT NULL DEFAULT false,
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    UNIQUE (customer_id,source_domain,kind,record_id)
);
CREATE INDEX place_reviews_property ON property_operations.place_reviews(source_domain,property_id,id DESC);
CREATE INDEX place_reviews_queue ON property_operations.place_reviews(state,updated_at,id) WHERE state IN ('CHALLENGED','APPEALED');

-- Every step of a review stays, also what was removed and why.
CREATE TABLE property_operations.place_review_events (
    id uuid PRIMARY KEY,
    review_id uuid NOT NULL REFERENCES property_operations.place_reviews(id),
    actor_role text NOT NULL CHECK (actor_role IN ('CUSTOMER','HOLDER','PLATFORM')),
    actor_id uuid NOT NULL,
    action text NOT NULL,
    note text NOT NULL DEFAULT '' CHECK (length(note) <= 2000),
    created_at timestamptz NOT NULL
);
CREATE INDEX place_review_events_list ON property_operations.place_review_events(review_id,id);
CREATE TRIGGER place_review_events_fixed BEFORE UPDATE OR DELETE ON property_operations.place_review_events FOR EACH ROW EXECUTE FUNCTION property_operations.passport_fixed();

-- The rating belongs to who gave it: nobody edits another person's words.
-- +goose StatementBegin
CREATE FUNCTION property_operations.place_review_fixed() RETURNS trigger LANGUAGE plpgsql AS $fn$
BEGIN
    IF TG_OP='DELETE' OR (NEW.customer_id,NEW.source_domain,NEW.kind,NEW.record_id,NEW.property_id,NEW.overall,NEW.accuracy,NEW.communication,NEW.cleanliness,NEW.maintenance,NEW.safety,NEW.value,NEW.service,NEW.body)
        IS DISTINCT FROM (OLD.customer_id,OLD.source_domain,OLD.kind,OLD.record_id,OLD.property_id,OLD.overall,OLD.accuracy,OLD.communication,OLD.cleanliness,OLD.maintenance,OLD.safety,OLD.value,OLD.service,OLD.body) THEN
        RAISE EXCEPTION 'a review is answered, challenged or removed, never changed';
    END IF;
    RETURN NEW;
END $fn$;
-- +goose StatementEnd
CREATE TRIGGER place_reviews_fixed BEFORE UPDATE OR DELETE ON property_operations.place_reviews FOR EACH ROW EXECUTE FUNCTION property_operations.place_review_fixed();

-- A conversation is one of the customer's records: a new message shows up in
-- the same list, with the same alerts, as every other change.
ALTER FUNCTION property_operations.customer_records(uuid) RENAME TO deal_customer_records;
-- +goose StatementBegin
CREATE FUNCTION property_operations.customer_records(customer uuid)
RETURNS TABLE(source_domain text, kind text, id uuid, parent_kind text, parent_id uuid, listing_id uuid, property_id uuid, unit_id uuid, organisation_id uuid,
    state text, title text, starts_at timestamptz, ends_at timestamptz, respond_by timestamptz, amount_minor bigint, currency text, next_actions text[], version bigint, created_at timestamptz, updated_at timestamptz)
LANGUAGE sql STABLE SET search_path=pg_catalog AS $fn$
WITH deals AS MATERIALIZED (SELECT * FROM property_operations.deal_customer_records(customer))
SELECT * FROM deals
UNION ALL SELECT t.source_domain,'conversation',t.id,t.kind,t.record_id,d.listing_id,t.property_id,NULL,d.organisation_id,
    CASE WHEN t.last_holder>coalesce(t.customer_read,'00000000-0000-0000-0000-000000000000') THEN 'NEW_MESSAGE' ELSE 'OPEN' END,t.title,NULL,NULL,NULL,NULL,NULL,'{}'::text[],t.version,t.created_at,t.updated_at
    FROM property_operations.customer_threads t JOIN deals d ON d.source_domain=t.source_domain AND d.kind=t.kind AND d.id=t.record_id WHERE t.customer_id=customer
$fn$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DO $guard$
BEGIN
    IF EXISTS (SELECT FROM property_operations.customer_threads) OR EXISTS (SELECT FROM property_operations.place_reviews) THEN
        RAISE EXCEPTION 'retain conversations and reviews';
    END IF;
END
$guard$;
-- +goose StatementEnd
DROP FUNCTION property_operations.customer_records(uuid);
ALTER FUNCTION property_operations.deal_customer_records(uuid) RENAME TO customer_records;
DROP TABLE property_operations.place_review_events, property_operations.place_reviews, property_operations.customer_calls, property_operations.customer_thread_messages, property_operations.customer_threads;
DROP FUNCTION property_operations.place_review_fixed();
