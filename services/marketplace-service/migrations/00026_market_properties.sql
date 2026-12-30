-- +goose Up
-- What Marketplace knows of the places that owners and companies offer. The
-- origin stays the authority: a row is a copy of its last public statement,
-- hidden as soon as the origin withdraws it or the proof behind it ends.
CREATE TABLE market_properties (
    id                uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    source            text NOT NULL CHECK (source IN ('OWNER','COMPANY','STAY')),
    listing_id        uuid NOT NULL,
    property_id       uuid,
    unit_id           uuid,
    organisation_id   uuid,
    organisation_name text NOT NULL DEFAULT '',
    version           bigint NOT NULL CHECK (version >= 0),
    occurred_at       timestamptz NOT NULL,
    state             text NOT NULL CHECK (state IN ('LIVE','PAUSED','ENDED')),
    hidden_reason     text NOT NULL DEFAULT '',
    journey           text NOT NULL CHECK (journey IN ('RENT','BUY','SHORT_LET','HOTELS_AND_RESORTS','COMMERCIAL','LAND','NEW_DEVELOPMENTS')),
    deal              text NOT NULL CHECK (deal IN ('RENT','SALE','COMMERCIAL_LEASE','LAND_LEASE','LAND_SALE','OFF_PLAN','SHORT_LET','HOSPITALITY')),
    category          text NOT NULL DEFAULT '',
    property_type     text NOT NULL DEFAULT '',
    title             text NOT NULL,
    description       text NOT NULL DEFAULT '',
    city              text NOT NULL DEFAULT '',
    state_region      text NOT NULL DEFAULT '',
    country_code      text NOT NULL DEFAULT '',
    area_label        text NOT NULL DEFAULT '',
    latitude          double precision CHECK (latitude BETWEEN -90 AND 90),
    longitude         double precision CHECK (longitude BETWEEN -180 AND 180),
    bedrooms          integer,
    bathrooms         integer,
    floor_area_sqm    double precision,
    land_area_sqm     double precision,
    currency          text NOT NULL DEFAULT '',
    price_minor       bigint,
    price_period      text NOT NULL DEFAULT '',
    monthly_minor     bigint,
    upfront_minor     bigint,
    price_sqm_minor   bigint,
    charges_unknown   boolean NOT NULL DEFAULT false,
    features          text[] NOT NULL DEFAULT '{}',
    furnishing        text NOT NULL DEFAULT '',
    pets_allowed      boolean,
    parking_spaces    integer,
    max_guests        integer,
    min_term_months   integer,
    title_document    text NOT NULL DEFAULT '',
    permitted_use     text NOT NULL DEFAULT '',
    fenced            boolean,
    stage             text NOT NULL DEFAULT '',
    phase             text NOT NULL DEFAULT '',
    development_id    uuid,
    completion_on     date,
    available_from    date,
    availability      text NOT NULL DEFAULT 'UNKNOWN',
    confirmed_at      timestamptz,
    verified          boolean NOT NULL DEFAULT false,
    verified_at       timestamptz,
    verified_until    timestamptz,
    verification_level text NOT NULL DEFAULT '',
    published_at      timestamptz,
    rating_average    numeric(3,2),
    rating_count      integer NOT NULL DEFAULT 0,
    cover_media_id    uuid,
    detail            jsonb NOT NULL DEFAULT '{}',
    words             tsvector NOT NULL DEFAULT '',
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now(),
    UNIQUE (source, listing_id)
);
CREATE INDEX market_properties_words ON market_properties USING gin (words) WHERE state='LIVE';
CREATE INDEX market_properties_features ON market_properties USING gin (features) WHERE state='LIVE';
CREATE INDEX market_properties_place ON market_properties (journey, lower(city), id DESC) WHERE state='LIVE';
CREATE INDEX market_properties_price ON market_properties (journey, currency, price_minor, id) WHERE state='LIVE';
CREATE INDEX market_properties_new ON market_properties (published_at DESC, id DESC) WHERE state='LIVE';
CREATE INDEX market_properties_map ON market_properties (latitude, longitude) WHERE state='LIVE' AND latitude IS NOT NULL;
CREATE INDEX market_properties_proof ON market_properties (verified_until) WHERE state='LIVE' AND verified_until IS NOT NULL;
-- +goose StatementBegin
CREATE FUNCTION market_properties_fill() RETURNS trigger LANGUAGE plpgsql AS $fn$
BEGIN
    IF TG_OP='UPDATE' AND (NEW.source,NEW.listing_id) IS DISTINCT FROM (OLD.source,OLD.listing_id) THEN
        RAISE EXCEPTION 'a listing keeps its Marketplace identifier' USING ERRCODE='23514';
    END IF;
    NEW.words := setweight(to_tsvector('simple',NEW.title),'A') || setweight(to_tsvector('simple',concat_ws(' ',NEW.area_label,NEW.city,NEW.state_region,NEW.organisation_name)),'B')
        || setweight(to_tsvector('simple',concat_ws(' ',replace(NEW.property_type,'_',' '),replace(NEW.category,'_',' '),array_to_string(NEW.features,' '))),'C') || setweight(to_tsvector('simple',NEW.description),'D');
    RETURN NEW;
END;
$fn$;
-- +goose StatementEnd
CREATE TRIGGER market_properties_fill BEFORE INSERT OR UPDATE ON market_properties FOR EACH ROW EXECUTE FUNCTION market_properties_fill();

-- Listings known before this migration are read again at their origin.
ALTER TABLE owner_listings ADD COLUMN place_checked_at timestamptz NOT NULL DEFAULT '-infinity';

-- Every price the public was shown, and what changed for the people who
-- follow a place. Rows are added, never changed.
CREATE TABLE market_property_changes (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    property_id  uuid NOT NULL REFERENCES market_properties(id),
    kinds        text[] NOT NULL CHECK (cardinality(kinds) > 0),
    version      bigint NOT NULL,
    currency     text NOT NULL DEFAULT '',
    price_minor  bigint,
    price_before bigint,
    upfront_minor bigint,
    price_period text NOT NULL DEFAULT '',
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX market_property_changes_property ON market_property_changes (property_id, id DESC);
-- +goose StatementBegin
CREATE FUNCTION market_rows_fixed() RETURNS trigger LANGUAGE plpgsql AS $fn$
BEGIN RAISE EXCEPTION '% keeps its history', TG_TABLE_NAME USING ERRCODE='23514'; END;
$fn$;
-- +goose StatementEnd
CREATE TRIGGER market_property_changes_fixed BEFORE UPDATE OR DELETE ON market_property_changes FOR EACH ROW EXECUTE FUNCTION market_rows_fixed();

-- The nights of a stay as the company last stated them.
CREATE TABLE market_stay_days (
    property_id       uuid NOT NULL REFERENCES market_properties(id) ON DELETE CASCADE,
    day               date NOT NULL,
    available         integer NOT NULL,
    amount_minor      bigint NOT NULL,
    currency          text NOT NULL,
    minimum_nights    integer NOT NULL DEFAULT 0,
    maximum_nights    integer NOT NULL DEFAULT 0,
    stop_sell         boolean NOT NULL DEFAULT false,
    closed_to_arrival boolean NOT NULL DEFAULT false,
    PRIMARY KEY (property_id, day)
);

CREATE TABLE market_preferences (
    account_id      uuid PRIMARY KEY REFERENCES domain_accounts(id),
    personalisation boolean NOT NULL DEFAULT true,
    low_data        boolean NOT NULL DEFAULT false,
    preferences     jsonb NOT NULL DEFAULT '{}',
    version         bigint NOT NULL DEFAULT 1,
    updated_at      timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE market_saved_properties (
    account_id   uuid NOT NULL REFERENCES domain_accounts(id),
    property_id  uuid NOT NULL REFERENCES market_properties(id),
    note         text NOT NULL DEFAULT '' CHECK (length(note) <= 1000),
    alerts       text[] NOT NULL DEFAULT '{PRICE_DROP,AVAILABLE_AGAIN}',
    price_minor  bigint,
    created_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (account_id, property_id)
);
CREATE INDEX market_saved_properties_property ON market_saved_properties (property_id);
CREATE TABLE market_saved_searches (
    id           uuid PRIMARY KEY,
    account_id   uuid NOT NULL REFERENCES domain_accounts(id),
    name         text NOT NULL CHECK (length(name) BETWEEN 1 AND 120),
    filters      jsonb NOT NULL,
    alerts       text[] NOT NULL DEFAULT '{}',
    seen_change  bigint NOT NULL DEFAULT 0,
    version      bigint NOT NULL DEFAULT 1,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX market_saved_searches_account ON market_saved_searches (account_id, id DESC);
CREATE INDEX market_saved_searches_due ON market_saved_searches (seen_change, id) WHERE alerts <> '{}';
CREATE TABLE market_recent (
    account_id   uuid NOT NULL REFERENCES domain_accounts(id),
    kind         text NOT NULL CHECK (kind IN ('VIEW','SEARCH')),
    key          text NOT NULL,
    property_id  uuid REFERENCES market_properties(id),
    filters      jsonb,
    seen_at      timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (account_id, kind, key)
);
CREATE INDEX market_recent_order ON market_recent (account_id, kind, seen_at DESC);

-- One place for what a customer should know: price drops, new matches and
-- every step of their transactions. The key keeps a repeated event silent.
CREATE TABLE market_alerts (
    id              uuid PRIMARY KEY,
    account_id      uuid NOT NULL REFERENCES domain_accounts(id),
    kind            text NOT NULL,
    dedupe_key      text NOT NULL,
    property_id     uuid REFERENCES market_properties(id),
    subject_kind    text NOT NULL DEFAULT '',
    subject_id      uuid,
    title           text NOT NULL,
    detail          jsonb NOT NULL DEFAULT '{}',
    push_state      text NOT NULL DEFAULT 'PENDING' CHECK (push_state IN ('PENDING','ACCEPTED','SENT','PARTIAL','FAILED_FINAL','SUPPRESSED','EXPIRED','UNKNOWN','SKIPPED')),
    notification_id uuid,
    attempts        integer NOT NULL DEFAULT 0,
    next_attempt    timestamptz DEFAULT now(),
    read_at         timestamptz,
    created_at      timestamptz NOT NULL DEFAULT now(),
    UNIQUE (account_id, dedupe_key)
);
CREATE TABLE market_alert_progress (
    only_row     boolean PRIMARY KEY DEFAULT true CHECK (only_row),
    last_change  bigint NOT NULL DEFAULT 0,
    updated_at   timestamptz NOT NULL DEFAULT now()
);
INSERT INTO market_alert_progress DEFAULT VALUES;
CREATE INDEX market_alerts_list ON market_alerts (account_id, id DESC);
CREATE INDEX market_alerts_due ON market_alerts (next_attempt) WHERE next_attempt IS NOT NULL;

CREATE TABLE market_comparisons (
    id          uuid PRIMARY KEY,
    account_id  uuid NOT NULL REFERENCES domain_accounts(id),
    title       text NOT NULL CHECK (length(title) BETWEEN 1 AND 120),
    properties  uuid[] NOT NULL CHECK (cardinality(properties) BETWEEN 1 AND 6),
    version     bigint NOT NULL DEFAULT 1,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX market_comparisons_account ON market_comparisons (account_id, id DESC);
CREATE TABLE market_comparison_shares (
    id             uuid PRIMARY KEY,
    comparison_id  uuid NOT NULL REFERENCES market_comparisons(id) ON DELETE CASCADE,
    token_hash     text NOT NULL UNIQUE,
    label          text NOT NULL DEFAULT '',
    may_comment    boolean NOT NULL DEFAULT false,
    expires_at     timestamptz NOT NULL,
    revoked_at     timestamptz,
    created_at     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX market_comparison_shares_list ON market_comparison_shares (comparison_id, id);
CREATE TABLE market_comparison_notes (
    id             uuid PRIMARY KEY,
    comparison_id  uuid NOT NULL REFERENCES market_comparisons(id) ON DELETE CASCADE,
    property_id    uuid REFERENCES market_properties(id),
    author_id      uuid NOT NULL REFERENCES domain_accounts(id),
    author_name    text NOT NULL,
    body           text NOT NULL CHECK (length(body) BETWEEN 1 AND 2000),
    created_at     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX market_comparison_notes_list ON market_comparison_notes (comparison_id, id);

-- Sourced facts about an area. An area without a row is unknown, never safe.
CREATE TABLE market_area_indicators (
    id             uuid PRIMARY KEY,
    country_code   text NOT NULL,
    state_region   text NOT NULL DEFAULT '',
    city           text NOT NULL DEFAULT '',
    area_label     text NOT NULL DEFAULT '',
    indicator      text NOT NULL CHECK (indicator IN ('POWER','WATER','INTERNET','MOBILE_NETWORK','FLOOD','DRAINAGE','NOISE','TRAFFIC','CONSTRUCTION','ROADS','TRANSPORT','SCHOOLS','HEALTHCARE','MARKETS','SHOPPING','RECREATION','WORSHIP','EMERGENCY_SERVICES','SERVICE_CHARGE')),
    value          text NOT NULL CHECK (length(value) BETWEEN 1 AND 500),
    places         jsonb NOT NULL DEFAULT '[]',
    source_name    text NOT NULL CHECK (length(source_name) BETWEEN 2 AND 200),
    source_reference text NOT NULL DEFAULT '',
    observed_on    date NOT NULL,
    valid_until    date,
    coverage       text NOT NULL,
    confidence     text NOT NULL CHECK (confidence IN ('LOW','MEDIUM','HIGH')),
    limitations    text NOT NULL CHECK (length(limitations) BETWEEN 2 AND 1000),
    recorded_by    uuid NOT NULL,
    withdrawn_at   timestamptz,
    created_at     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX market_area_indicators_place ON market_area_indicators (country_code, lower(state_region), lower(city), lower(area_label)) WHERE withdrawn_at IS NULL;

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT FROM market_saved_properties) OR EXISTS (SELECT FROM market_saved_searches) OR EXISTS (SELECT FROM market_comparisons) OR EXISTS (SELECT FROM market_area_indicators) THEN
        RAISE EXCEPTION 'retain what customers saved and the area facts';
    END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE market_area_indicators, market_comparison_notes, market_comparison_shares, market_comparisons, market_alert_progress, market_alerts, market_recent, market_saved_searches, market_saved_properties, market_preferences, market_property_changes, market_stay_days, market_properties;
ALTER TABLE owner_listings DROP COLUMN place_checked_at;
DROP FUNCTION market_properties_fill();
DROP FUNCTION market_rows_fixed();
