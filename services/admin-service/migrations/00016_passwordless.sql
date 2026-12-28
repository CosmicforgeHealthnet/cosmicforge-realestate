-- +goose Up
-- Accounts sign in with a one-time code sent to a confirmed email address or
-- phone number. Accounts, roles, sessions and history stay as they are; the
-- stored password hashes are removed for good.
ALTER TABLE domain_accounts ADD COLUMN IF NOT EXISTS email_verified_at timestamptz;
ALTER TABLE domain_accounts
    ADD COLUMN phone text CHECK (phone ~ '^\+[1-9][0-9]{7,14}$'),
    ADD COLUMN phone_verified_at timestamptz,
    ADD CONSTRAINT domain_accounts_phone_proof CHECK (phone_verified_at IS NULL OR phone IS NOT NULL),
    DROP COLUMN password_hash;
-- Only a confirmed number identifies an account; anyone may type a number.
CREATE UNIQUE INDEX domain_accounts_phone ON domain_accounts (phone) WHERE phone_verified_at IS NOT NULL;

-- A row without a recipient answers a request for an unknown or suspended
-- account: it looks the same to the caller and no code can redeem it.
CREATE TABLE sign_in_codes (
    id            uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    purpose       text        NOT NULL CHECK (purpose IN ('REGISTER','LOGIN','EMAIL','PHONE','STEP_UP')),
    channel       text        NOT NULL CHECK (channel IN ('EMAIL','SMS')),
    destination   text        NOT NULL CHECK (length(destination) BETWEEN 3 AND 254),
    recipient_id  uuid,
    session_id    uuid REFERENCES auth_sessions(id),
    phone         text CHECK (phone ~ '^\+[1-9][0-9]{7,14}$'),
    display_name  text CHECK (length(display_name) BETWEEN 2 AND 120),
    details       jsonb       NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(details)='object' AND length(details::text)<=2000),
    code_digest   text        NOT NULL,
    attempts      integer     NOT NULL DEFAULT 0 CHECK (attempts BETWEEN 0 AND 5),
    created_at    timestamptz NOT NULL,
    expires_at    timestamptz NOT NULL CHECK (expires_at>created_at),
    closed_at     timestamptz,
    CHECK (purpose<>'REGISTER' OR recipient_id IS NULL OR display_name IS NOT NULL),
    CHECK (purpose IN ('REGISTER','LOGIN') OR recipient_id IS NULL OR session_id IS NOT NULL)
);
CREATE INDEX sign_in_codes_destination ON sign_in_codes (destination, created_at DESC);
CREATE INDEX sign_in_codes_expiry ON sign_in_codes (expires_at);

-- +goose Down
-- +goose StatementBegin
DO $guard$
BEGIN
    IF EXISTS (SELECT FROM domain_accounts WHERE phone IS NOT NULL) THEN
        RAISE EXCEPTION 'phone numbers of accounts would be lost';
    END IF;
END
$guard$;
-- +goose StatementEnd
DROP TABLE sign_in_codes;
DROP INDEX domain_accounts_phone;
ALTER TABLE domain_accounts
    DROP CONSTRAINT domain_accounts_phone_proof,
    DROP COLUMN phone_verified_at,
    DROP COLUMN phone,
    ADD COLUMN password_hash text NOT NULL DEFAULT '';
