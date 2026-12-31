-- +goose Up
-- Optional finance and insurance of partners. Marketplace shows terms, asks
-- with the customer's consent and shows the partner's own decision. It lends
-- nothing, insures nothing and decides nothing.
CREATE TABLE market_partners (
    id              uuid PRIMARY KEY,
    name            text NOT NULL CHECK (length(name) BETWEEN 2 AND 200),
    country_code    text NOT NULL CHECK (country_code ~ '^[A-Z]{2}$'),
    area            text NOT NULL CHECK (area IN ('FINANCE','INSURANCE')),
    licence_body    text NOT NULL CHECK (length(licence_body) BETWEEN 2 AND 200),
    licence_number  text NOT NULL CHECK (length(licence_number) BETWEEN 2 AND 100),
    licence_checked_on date NOT NULL,
    licence_until   date NOT NULL,
    gateway         text NOT NULL DEFAULT '' CHECK (gateway ~ '^[a-z0-9-]{0,40}$'),
    state           text NOT NULL DEFAULT 'ACTIVE' CHECK (state IN ('ACTIVE','SUSPENDED')),
    recorded_by     uuid NOT NULL,
    version         bigint NOT NULL DEFAULT 1,
    created_at      timestamptz NOT NULL DEFAULT now(),
    UNIQUE (country_code, licence_body, licence_number, area)
);

-- Terms never change: another price is another product.
CREATE TABLE market_partner_products (
    id          uuid PRIMARY KEY,
    partner_id  uuid NOT NULL REFERENCES market_partners(id),
    kind        text NOT NULL,
    title       text NOT NULL CHECK (length(title) BETWEEN 3 AND 200),
    currency    text NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    terms       jsonb NOT NULL,
    valid_until date NOT NULL,
    state       text NOT NULL DEFAULT 'LIVE' CHECK (state IN ('LIVE','WITHDRAWN')),
    recorded_by uuid NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX market_partner_products_live ON market_partner_products (kind, id) WHERE state='LIVE';

CREATE TABLE market_partner_requests (
    id              uuid PRIMARY KEY,
    account_id      uuid NOT NULL REFERENCES domain_accounts(id),
    product_id      uuid NOT NULL REFERENCES market_partner_products(id),
    record_id       uuid REFERENCES market_records(id),
    amount_minor    bigint NOT NULL CHECK (amount_minor > 0 AND amount_minor <= 9000000000000000),
    months          integer NOT NULL CHECK (months BETWEEN 1 AND 480),
    scopes          text[] NOT NULL CHECK (cardinality(scopes) BETWEEN 1 AND 5),
    consent_version text NOT NULL,
    consent_at      timestamptz NOT NULL,
    consent_ended_at timestamptz,
    tell_holder     boolean NOT NULL,
    partner_reference text NOT NULL CHECK (partner_reference <> ''),
    state           text NOT NULL CHECK (state IN ('SUBMITTED','NEED_INFORMATION','OFFERED','ACCEPTED','ACTIVE','SETTLED','EXPIRED','DECLINED','WITHDRAWN')),
    view            jsonb NOT NULL DEFAULT '{}',
    told            text NOT NULL DEFAULT '',
    checked_at      timestamptz NOT NULL DEFAULT now(),
    version         bigint NOT NULL DEFAULT 1,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX market_partner_requests_account ON market_partner_requests (account_id, id DESC);
CREATE INDEX market_partner_requests_open ON market_partner_requests (checked_at) WHERE state NOT IN ('SETTLED','DECLINED','WITHDRAWN');
CREATE UNIQUE INDEX market_partner_requests_once ON market_partner_requests (account_id, product_id, coalesce(record_id,'00000000-0000-0000-0000-000000000000')) WHERE state IN ('SUBMITTED','NEED_INFORMATION','OFFERED');

CREATE TABLE market_partner_steps (
    id          uuid PRIMARY KEY,
    request_id  uuid NOT NULL REFERENCES market_partner_requests(id),
    actor       text NOT NULL CHECK (actor IN ('CUSTOMER','PARTNER','PLATFORM')),
    action      text NOT NULL,
    state       text NOT NULL,
    note        text NOT NULL DEFAULT '',
    at          timestamptz NOT NULL
);
CREATE INDEX market_partner_steps_request ON market_partner_steps (request_id, id);

-- +goose StatementBegin
CREATE FUNCTION market_partner_keep() RETURNS trigger LANGUAGE plpgsql AS $fn$
BEGIN
    IF TG_TABLE_NAME='market_partner_products' AND TG_OP='UPDATE' AND (NEW.partner_id,NEW.kind,NEW.title,NEW.currency,NEW.terms,NEW.valid_until,NEW.created_at) IS NOT DISTINCT FROM (OLD.partner_id,OLD.kind,OLD.title,OLD.currency,OLD.terms,OLD.valid_until,OLD.created_at) THEN
        RETURN NEW;
    END IF;
    RAISE EXCEPTION '% is a permanent record', TG_TABLE_NAME;
END
$fn$;
-- +goose StatementEnd
CREATE TRIGGER market_partner_products_keep BEFORE UPDATE OR DELETE ON market_partner_products FOR EACH ROW EXECUTE FUNCTION market_partner_keep();
CREATE TRIGGER market_partner_steps_keep BEFORE UPDATE OR DELETE ON market_partner_steps FOR EACH ROW EXECUTE FUNCTION market_partner_keep();

-- What a person of the platform helps with, and how somebody reads best.
ALTER TABLE market_cases DROP CONSTRAINT market_cases_area_check,
    ADD CONSTRAINT market_cases_area_check CHECK (area IN ('SAFETY','FRAUD','DISPUTE','UTILITY','TRUST','PRIVACY','ACCOUNT','HELP'));

CREATE TABLE market_settings (
    account_id     uuid PRIMARY KEY REFERENCES domain_accounts(id),
    preferred_name text NOT NULL DEFAULT '' CHECK (length(preferred_name) <= 120),
    language       text NOT NULL DEFAULT 'en' CHECK (language IN ('en','ha','yo','ig','pcm')),
    view           text NOT NULL DEFAULT 'FULL' CHECK (view IN ('FULL','COMPACT','TEXT')),
    needs          text[] NOT NULL DEFAULT '{}' CHECK (needs <@ '{SCREEN_READER,LARGE_TEXT,HIGH_CONTRAST,CAPTIONS,KEYBOARD_ONLY,REDUCED_MOTION,SIGN_LANGUAGE,STEP_FREE_ACCESS,ASSISTED_SERVICE}'::text[]),
    photo_media_id uuid,
    version        bigint NOT NULL DEFAULT 1,
    updated_at     timestamptz NOT NULL DEFAULT now()
);

-- Somebody the customer trusts knows where a visit is and when they should be
-- back. The link is kept as a digest and ends by itself.
CREATE TABLE market_safety_shares (
    id           uuid PRIMARY KEY,
    account_id   uuid NOT NULL REFERENCES domain_accounts(id),
    record_id    uuid NOT NULL REFERENCES market_records(id),
    token_hash   text NOT NULL UNIQUE,
    contact_name text NOT NULL CHECK (length(contact_name) BETWEEN 2 AND 120),
    note         text NOT NULL DEFAULT '' CHECK (length(note) <= 500),
    safe_by      timestamptz NOT NULL,
    state        text NOT NULL DEFAULT 'WATCHING' CHECK (state IN ('WATCHING','OVERDUE','SAFE','HELP','WITHDRAWN')),
    opened_at    timestamptz,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX market_safety_shares_account ON market_safety_shares (account_id, id DESC);
CREATE INDEX market_safety_shares_due ON market_safety_shares (safe_by) WHERE state='WATCHING';

-- The protection of a deposit that a customer pays: Payment holds it for the
-- customer until it is returned or a claim on it is decided.
CREATE TABLE market_deposit_keepers (
    business_ref text PRIMARY KEY CHECK (length(business_ref) BETWEEN 10 AND 200),
    account_id   uuid NOT NULL REFERENCES domain_accounts(id),
    authority_id uuid NOT NULL UNIQUE,
    amount_minor bigint NOT NULL CHECK (amount_minor>0),
    currency     text NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    expires_at   timestamptz NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX market_deposit_keepers_account ON market_deposit_keepers (account_id);

-- Rewards. A programme states its terms; an entry is never changed, only
-- reversed by another. No programme rewards a review.
CREATE TABLE market_reward_programmes (
    id             uuid PRIMARY KEY,
    kind           text NOT NULL CHECK (kind IN ('REFERRAL','RENEWAL','ON_TIME_PAYMENT','COMPLETED_STAY')),
    title          text NOT NULL CHECK (length(title) BETWEEN 3 AND 200),
    terms          text NOT NULL CHECK (length(terms) BETWEEN 20 AND 4000),
    points         integer NOT NULL CHECK (points BETWEEN 1 AND 1000000),
    newcomer_points integer NOT NULL DEFAULT 0 CHECK (newcomer_points BETWEEN 0 AND 1000000),
    yearly_limit   integer NOT NULL CHECK (yearly_limit BETWEEN 1 AND 1000),
    benefit        text NOT NULL CHECK (length(benefit) BETWEEN 3 AND 300),
    benefit_points integer NOT NULL CHECK (benefit_points >= 1),
    starts_at      timestamptz NOT NULL,
    ends_at        timestamptz NOT NULL CHECK (ends_at > starts_at),
    state          text NOT NULL DEFAULT 'LIVE' CHECK (state IN ('LIVE','ENDED')),
    recorded_by    uuid NOT NULL,
    created_at     timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX market_reward_programmes_live ON market_reward_programmes (kind) WHERE state='LIVE';

CREATE TABLE market_referral_codes (
    account_id uuid PRIMARY KEY REFERENCES domain_accounts(id),
    code       text NOT NULL UNIQUE CHECK (code ~ '^[A-HJ-NP-Z2-9]{8}$'),
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE market_referrals (
    id          uuid PRIMARY KEY,
    referrer_id uuid NOT NULL REFERENCES domain_accounts(id),
    newcomer_id uuid NOT NULL UNIQUE REFERENCES domain_accounts(id),
    state       text NOT NULL DEFAULT 'JOINED' CHECK (state IN ('JOINED','REWARDED','REFUSED','REVERSED')),
    reason      text NOT NULL DEFAULT '',
    record_id   uuid REFERENCES market_records(id),
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    CHECK (referrer_id<>newcomer_id)
);
CREATE INDEX market_referrals_referrer ON market_referrals (referrer_id, id DESC);

CREATE TABLE market_reward_entries (
    id           uuid PRIMARY KEY,
    account_id   uuid NOT NULL REFERENCES domain_accounts(id),
    programme_id uuid NOT NULL REFERENCES market_reward_programmes(id),
    points       integer NOT NULL CHECK (points<>0),
    kind         text NOT NULL CHECK (kind IN ('EARNED','REVERSED','USED','RETURNED')),
    source_id    uuid NOT NULL,
    note         text NOT NULL DEFAULT '',
    created_at   timestamptz NOT NULL DEFAULT now(),
    UNIQUE (account_id, kind, source_id),
    CHECK ((points>0) = (kind IN ('EARNED','RETURNED')))
);
CREATE INDEX market_reward_entries_account ON market_reward_entries (account_id, id DESC);
CREATE TRIGGER market_reward_entries_keep BEFORE UPDATE OR DELETE ON market_reward_entries FOR EACH ROW EXECUTE FUNCTION market_partner_keep();

CREATE TABLE market_reward_uses (
    id           uuid PRIMARY KEY,
    account_id   uuid NOT NULL REFERENCES domain_accounts(id),
    programme_id uuid NOT NULL REFERENCES market_reward_programmes(id),
    benefit      text NOT NULL,
    points       integer NOT NULL CHECK (points>0),
    state        text NOT NULL DEFAULT 'REQUESTED' CHECK (state IN ('REQUESTED','GIVEN','REFUSED')),
    reference    text NOT NULL DEFAULT '',
    decided_by   uuid,
    version      bigint NOT NULL DEFAULT 1,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    CHECK ((state='REQUESTED') = (decided_by IS NULL))
);
CREATE INDEX market_reward_uses_open ON market_reward_uses (created_at) WHERE state='REQUESTED';
CREATE INDEX market_reward_uses_account ON market_reward_uses (account_id, id DESC);

-- A company's deal passes from one colleague to another. It covers what
-- belongs to the same listing at the same source, and what follows later.
CREATE TABLE market_handovers (
    id           uuid PRIMARY KEY,
    circle_id    uuid NOT NULL REFERENCES market_circles(id),
    record_id    uuid NOT NULL REFERENCES market_records(id),
    from_account uuid NOT NULL REFERENCES domain_accounts(id),
    asked_by     uuid NOT NULL REFERENCES domain_accounts(id),
    to_account   uuid NOT NULL REFERENCES domain_accounts(id),
    reason       text NOT NULL CHECK (length(reason) BETWEEN 3 AND 500),
    state        text NOT NULL CHECK (state IN ('PROPOSED','ACCEPTED','DECLINED','REPLACED')),
    answer_by    timestamptz NOT NULL,
    answered_at  timestamptz,
    created_at   timestamptz NOT NULL DEFAULT now(),
    CHECK (to_account<>from_account AND to_account<>asked_by)
);
CREATE UNIQUE INDEX market_handovers_open ON market_handovers (record_id) WHERE state='PROPOSED';
CREATE INDEX market_handovers_from ON market_handovers (from_account) WHERE state='ACCEPTED';
CREATE INDEX market_handovers_to ON market_handovers (to_account) WHERE state='ACCEPTED';
CREATE INDEX market_handovers_circle ON market_handovers (circle_id,id);
CREATE FUNCTION market_same_deal(a market_records, b market_records) RETURNS boolean LANGUAGE sql IMMUTABLE AS $$
 SELECT a.account_id=b.account_id AND a.source=b.source AND (a.id=b.id OR a.listing_id=b.listing_id OR a.parent_id=b.source_id OR b.parent_id=a.source_id OR a.parent_id=b.parent_id) IS TRUE
$$;
CREATE FUNCTION market_handed_away(r market_records) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT EXISTS (SELECT FROM market_handovers h JOIN market_records x ON x.id=h.record_id WHERE h.from_account=r.account_id AND h.state='ACCEPTED' AND market_same_deal(r,x))
$$;
CREATE FUNCTION market_taken_over(account uuid) RETURNS SETOF market_records LANGUAGE sql STABLE AS $$
 SELECT r.* FROM market_records r WHERE r.ended_access_at IS NULL AND EXISTS (SELECT FROM market_handovers h JOIN market_records x ON x.id=h.record_id
  WHERE h.to_account=account AND h.state='ACCEPTED' AND r.account_id=h.from_account AND market_same_deal(r,x))
  AND r.account_id IN (SELECT from_account FROM market_handovers WHERE to_account=account AND state='ACCEPTED')
$$;
-- What a person holds now: their own deals less those that went to a
-- colleague, and those that came from one.
CREATE FUNCTION market_held(account uuid) RETURNS SETOF market_records LANGUAGE sql STABLE AS $$
 SELECT r.* FROM market_records r WHERE r.account_id=account AND r.ended_access_at IS NULL AND NOT market_handed_away(r) UNION ALL SELECT * FROM market_taken_over(account)
$$;

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM market_partner_requests) OR EXISTS (SELECT 1 FROM market_reward_entries) OR EXISTS (SELECT 1 FROM market_deposit_keepers) OR EXISTS (SELECT 1 FROM market_handovers) OR EXISTS (SELECT 1 FROM market_cases WHERE area='HELP') THEN
        RAISE EXCEPTION 'retain partner requests, rewards and cases';
    END IF;
END
$$;
-- +goose StatementEnd
DROP FUNCTION market_held(uuid);
DROP FUNCTION market_taken_over(uuid);
DROP FUNCTION market_handed_away(market_records);
DROP FUNCTION market_same_deal(market_records,market_records);
DROP TABLE market_handovers;
DROP TABLE market_reward_uses;
DROP TABLE market_reward_entries;
DROP TABLE market_referrals;
DROP TABLE market_referral_codes;
DROP TABLE market_reward_programmes;
DROP TABLE market_deposit_keepers;
DROP TABLE market_safety_shares;
DROP TABLE market_settings;
ALTER TABLE market_cases DROP CONSTRAINT market_cases_area_check,
    ADD CONSTRAINT market_cases_area_check CHECK (area IN ('SAFETY','FRAUD','DISPUTE','UTILITY','TRUST','PRIVACY','ACCOUNT'));
DROP TABLE market_partner_steps;
DROP TABLE market_partner_requests;
DROP TABLE market_partner_products;
DROP TABLE market_partners;
DROP FUNCTION market_partner_keep();
