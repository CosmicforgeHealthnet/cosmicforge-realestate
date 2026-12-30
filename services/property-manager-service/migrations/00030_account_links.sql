-- +goose Up
-- Every account has one permanent Ownesto ID, kept in the registry of
-- verification-service (ADR-0019). This table is what still has to be reported
-- there: it is written in the transaction that creates or changes an account,
-- so no account is forgotten when the registry is away. Accounts from before
-- this migration are reported the same way.
CREATE TABLE ownesto_profiles (
    account_id       uuid PRIMARY KEY REFERENCES domain_accounts(id),
    ownesto_id       text        UNIQUE CHECK (ownesto_id ~ '^[A-HJ-NP-Z2-9]{10}$'),
    revision         bigint      NOT NULL DEFAULT 1 CHECK (revision>0),
    synced_revision  bigint      NOT NULL DEFAULT 0,
    attempts         integer     NOT NULL DEFAULT 0,
    next_attempt_at  timestamptz DEFAULT now(),
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    CHECK (synced_revision<=revision)
);
CREATE INDEX ownesto_profiles_due ON ownesto_profiles (next_attempt_at) WHERE next_attempt_at IS NOT NULL;
INSERT INTO ownesto_profiles(account_id) SELECT id FROM domain_accounts;

-- +goose StatementBegin
CREATE FUNCTION ownesto_profile_changed() RETURNS trigger LANGUAGE plpgsql AS $fn$
BEGIN
    INSERT INTO ownesto_profiles(account_id) VALUES (CASE TG_TABLE_NAME WHEN 'domain_accounts' THEN (to_jsonb(NEW)->>'id')::uuid ELSE (to_jsonb(NEW)->>'account_id')::uuid END)
    ON CONFLICT (account_id) DO UPDATE SET revision=ownesto_profiles.revision+1,attempts=0,next_attempt_at=now(),updated_at=now();
    RETURN NULL;
END
$fn$;
CREATE FUNCTION ownesto_id_permanent() RETURNS trigger LANGUAGE plpgsql AS $fn$
BEGIN
    IF OLD.ownesto_id IS NOT NULL AND NEW.ownesto_id IS DISTINCT FROM OLD.ownesto_id THEN
        RAISE EXCEPTION 'an Ownesto ID is permanent';
    END IF;
    RETURN NEW;
END
$fn$;
-- +goose StatementEnd
CREATE TRIGGER ownesto_profile_opened AFTER INSERT ON domain_accounts
    FOR EACH ROW EXECUTE FUNCTION ownesto_profile_changed();
CREATE TRIGGER ownesto_profile_changed AFTER UPDATE OF status,display_name,email,phone,phone_verified_at ON domain_accounts
    FOR EACH ROW WHEN ((OLD.status,OLD.display_name,OLD.email,OLD.phone,OLD.phone_verified_at) IS DISTINCT FROM (NEW.status,NEW.display_name,NEW.email,NEW.phone,NEW.phone_verified_at)) EXECUTE FUNCTION ownesto_profile_changed();
CREATE TRIGGER ownesto_profile_confirmed AFTER UPDATE OF email_verified_at ON account_profiles
    FOR EACH ROW WHEN (OLD.email_verified_at IS DISTINCT FROM NEW.email_verified_at) EXECUTE FUNCTION ownesto_profile_changed();
CREATE TRIGGER ownesto_id_permanent BEFORE UPDATE OF ownesto_id ON ownesto_profiles
    FOR EACH ROW EXECUTE FUNCTION ownesto_id_permanent();

-- Codes that show who controls a contact point before anybody is searched by
-- it. The contact point itself is not kept.
CREATE TABLE ownesto_contact_codes (
    id              uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    account_id      uuid        NOT NULL REFERENCES domain_accounts(id),
    session_id      uuid        NOT NULL REFERENCES auth_sessions(id),
    contact_digest  text        NOT NULL CHECK (contact_digest ~ '^[0-9a-f]{64}$'),
    code_digest     text        NOT NULL,
    attempts        integer     NOT NULL DEFAULT 0 CHECK (attempts BETWEEN 0 AND 5),
    created_at      timestamptz NOT NULL,
    expires_at      timestamptz NOT NULL CHECK (expires_at>created_at),
    proved_at       timestamptz,
    used_at         timestamptz CHECK (used_at IS NULL OR proved_at IS NOT NULL)
);
CREATE INDEX ownesto_contact_codes_contact ON ownesto_contact_codes (contact_digest,created_at);
CREATE INDEX ownesto_contact_codes_account ON ownesto_contact_codes (account_id,created_at);
CREATE INDEX ownesto_contact_codes_expiry ON ownesto_contact_codes (expires_at);

-- +goose Down
-- +goose StatementBegin
DO $guard$
BEGIN
    IF EXISTS (SELECT FROM ownesto_profiles WHERE ownesto_id IS NOT NULL) THEN
        RAISE EXCEPTION 'Ownesto IDs are permanent';
    END IF;
END
$guard$;
-- +goose StatementEnd
DROP TABLE ownesto_contact_codes;
DROP TRIGGER ownesto_profile_confirmed ON account_profiles;
DROP TRIGGER ownesto_profile_changed ON domain_accounts;
DROP TRIGGER ownesto_profile_opened ON domain_accounts;
DROP TABLE ownesto_profiles;
DROP FUNCTION ownesto_id_permanent();
DROP FUNCTION ownesto_profile_changed();
