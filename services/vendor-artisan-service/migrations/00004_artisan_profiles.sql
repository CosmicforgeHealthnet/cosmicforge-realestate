-- +goose Up
-- PM-08 (S11-03): an artisan's trade profile and verified credential, so
-- owners, businesses and delegated managers can discover verified artisans
-- by trade, region, skill, availability and indicative call-out fee. The
-- credential is decided only by the Verification Service.
CREATE TABLE artisan_profiles (
    account_id        uuid PRIMARY KEY REFERENCES domain_accounts(id),
    id                uuid        NOT NULL UNIQUE CHECK (substring(id::text,15,1)='7'),
    display_name      text        NOT NULL CHECK (length(display_name) BETWEEN 2 AND 120),
    trades            text[]      NOT NULL CHECK (cardinality(trades) BETWEEN 1 AND 10),
    regions           text[]      NOT NULL DEFAULT '{}' CHECK (cardinality(regions) <= 30),
    skills            text[]      NOT NULL DEFAULT '{}' CHECK (cardinality(skills) <= 30),
    availability      text        NOT NULL DEFAULT 'AVAILABLE' CHECK (availability IN ('AVAILABLE','LIMITED','UNAVAILABLE')),
    callout_fee_minor bigint      CHECK (callout_fee_minor IS NULL OR callout_fee_minor > 0),
    fee_currency      text        CHECK (fee_currency IS NULL OR fee_currency ~ '^[A-Z]{3}$'),
    listed            boolean     NOT NULL DEFAULT false,
    state             text        NOT NULL CHECK (state IN ('UNVERIFIED','PENDING','VERIFIED','REJECTED','EXPIRED')),
    verification_id   uuid,
    verified_at       timestamptz,
    expires_at        timestamptz,
    version           bigint      NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now(),
    CHECK (state <> 'VERIFIED' OR verification_id IS NOT NULL AND verified_at IS NOT NULL),
    CHECK ((callout_fee_minor IS NULL) = (fee_currency IS NULL)),
    CHECK (NOT listed OR cardinality(regions) > 0)
);
CREATE TRIGGER artisan_profiles_guard BEFORE UPDATE OR DELETE ON artisan_profiles FOR EACH ROW
    EXECUTE FUNCTION domain_state_guard('UNVERIFIED>PENDING,REJECTED>PENDING,EXPIRED>PENDING,PENDING>PENDING,PENDING>VERIFIED,PENDING>REJECTED,VERIFIED>EXPIRED,VERIFIED>PENDING');
CREATE INDEX artisan_directory ON artisan_profiles (state, availability) WHERE listed;

-- +goose Down
DROP TABLE artisan_profiles;
