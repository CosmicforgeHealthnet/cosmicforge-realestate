-- +goose Up
-- PM-01 account security (spec §4, Amendment A1: passwordless).
--
-- Property manager accounts register and sign in with an email address and
-- an emailed one-time code; there are no passwords. Existing accounts keep
-- their ids, roles and sessions. Their stored password hashes are no longer
-- read by any route (the column becomes nullable; values are left in place
-- and are governed by retention, not deleted by this migration).

ALTER TABLE domain_accounts ALTER COLUMN password_hash DROP NOT NULL;
ALTER TABLE domain_accounts DROP CONSTRAINT domain_accounts_status_check;
ALTER TABLE domain_accounts ADD CONSTRAINT domain_accounts_status_check
    CHECK (status IN ('PENDING_VERIFICATION','ACTIVE','SUSPENDED','RESTRICTED','CLOSURE_PENDING','CLOSED'));

-- Governed onboarding state, separate from the technical account status.
CREATE TABLE account_profiles (
    account_id         uuid PRIMARY KEY REFERENCES domain_accounts(id),
    account_type       text        NOT NULL CHECK (account_type IN ('INDEPENDENT_MANAGER','COMPANY_REPRESENTATIVE','STAFF')),
    onboarding_state   text        NOT NULL DEFAULT 'REGISTERED'
                                   CHECK (onboarding_state IN ('REGISTERED','CONTACT_VERIFIED','PROFILE_DRAFT','VERIFICATION_PENDING','VERIFIED')),
    email_verified_at  timestamptz,
    locale             text        NOT NULL DEFAULT 'en' CHECK (locale ~ '^[a-z]{2}(-[A-Z]{2})?$'),
    timezone           text        NOT NULL DEFAULT 'UTC' CHECK (length(timezone) BETWEEN 1 AND 64),
    version            bigint      NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now()
);
INSERT INTO account_profiles(account_id, account_type)
    SELECT id, 'INDEPENDENT_MANAGER' FROM domain_accounts;

-- Emailed one-time codes. Only an HMAC of the code is stored. A challenge is
-- single-use, expires, locks after max_attempts wrong codes and is
-- superseded by a newer challenge of the same purpose.
CREATE TABLE email_otp_challenges (
    id                 uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    account_id         uuid        NOT NULL REFERENCES domain_accounts(id),
    purpose            text        NOT NULL CHECK (purpose IN ('REGISTER','LOGIN','STEP_UP','EMAIL_CHANGE')),
    email              text        NOT NULL CHECK (email = lower(email) AND length(email) BETWEEN 3 AND 254),
    code_hash          text        NOT NULL,
    session_id         uuid        REFERENCES auth_sessions(id),
    attempts           integer     NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    max_attempts       integer     NOT NULL DEFAULT 5 CHECK (max_attempts > 0),
    delivery_state     text        NOT NULL DEFAULT 'PENDING' CHECK (delivery_state IN ('PENDING','ACCEPTED','PENDING_CHANNEL','FAILED')),
    delivery_attempts  integer     NOT NULL DEFAULT 0 CHECK (delivery_attempts >= 0),
    notification_id    uuid,
    expires_at         timestamptz NOT NULL,
    consumed_at        timestamptz,
    superseded_at      timestamptz,
    locked_at          timestamptz,
    ip_hash            text,
    user_agent         text,
    created_at         timestamptz NOT NULL DEFAULT now(),
    CHECK (purpose <> 'STEP_UP' OR session_id IS NOT NULL)
);
CREATE INDEX email_otp_challenges_account_idx ON email_otp_challenges (account_id, purpose, created_at DESC);
CREATE INDEX email_otp_challenges_delivery_idx ON email_otp_challenges (created_at)
    WHERE consumed_at IS NULL AND superseded_at IS NULL AND delivery_state IN ('PENDING','PENDING_CHANNEL');

-- Request counters for unauthenticated auth endpoints (keyed by hashed IP),
-- so rate limits never depend on whether an email address has an account.
CREATE TABLE auth_rate_events (
    id          uuid PRIMARY KEY,
    key_hash    text        NOT NULL,
    kind        text        NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX auth_rate_events_key_idx ON auth_rate_events (kind, key_hash, created_at);

-- Devices an account has signed in from. device_key_hash is a hash of the
-- client-supplied X-Device-ID (or of the user agent when absent).
CREATE TABLE auth_devices (
    id               uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    account_id       uuid        NOT NULL REFERENCES domain_accounts(id),
    device_key_hash  text        NOT NULL,
    name             text        NOT NULL DEFAULT '' CHECK (length(name) <= 120),
    platform         text        NOT NULL DEFAULT '' CHECK (length(platform) <= 16),
    user_agent       text        NOT NULL DEFAULT '',
    first_seen_at    timestamptz NOT NULL DEFAULT now(),
    last_seen_at     timestamptz NOT NULL DEFAULT now(),
    revoked_at       timestamptz,
    UNIQUE (account_id, device_key_hash)
);

ALTER TABLE auth_sessions
    ADD COLUMN device_id     uuid REFERENCES auth_devices(id),
    ADD COLUMN ip_hash       text,
    ADD COLUMN last_seen_at  timestamptz,
    ADD COLUMN step_up_at    timestamptz;

-- Append-only security log (sign-in, new device, revocation, step-up, email change).
CREATE TABLE security_events (
    id          uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    account_id  uuid        NOT NULL REFERENCES domain_accounts(id),
    kind        text        NOT NULL CHECK (kind ~ '^[A-Z][A-Z0-9_]{1,63}$'),
    session_id  uuid,
    device_id   uuid,
    ip_hash     text,
    metadata    jsonb       NOT NULL DEFAULT '{}'::jsonb,
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX security_events_account_idx ON security_events (account_id, created_at DESC);

-- +goose StatementBegin
CREATE FUNCTION security_events_append_only() RETURNS trigger LANGUAGE plpgsql AS $fn$
BEGIN
    RAISE EXCEPTION 'security_events is append-only';
END;
$fn$;
-- +goose StatementEnd
CREATE TRIGGER security_events_no_update BEFORE UPDATE OR DELETE ON security_events
    FOR EACH ROW EXECUTE FUNCTION security_events_append_only();

-- +goose Down
DROP TRIGGER security_events_no_update ON security_events;
DROP FUNCTION security_events_append_only();
DROP TABLE security_events;
ALTER TABLE auth_sessions DROP COLUMN step_up_at, DROP COLUMN last_seen_at, DROP COLUMN ip_hash, DROP COLUMN device_id;
DROP TABLE auth_devices;
DROP TABLE auth_rate_events;
DROP TABLE email_otp_challenges;
DROP TABLE account_profiles;
ALTER TABLE domain_accounts DROP CONSTRAINT domain_accounts_status_check;
ALTER TABLE domain_accounts ADD CONSTRAINT domain_accounts_status_check CHECK (status IN ('ACTIVE','SUSPENDED'));
