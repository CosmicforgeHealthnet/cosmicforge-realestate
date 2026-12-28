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

-- The confirmation of an address has one name in every service.
ALTER TABLE domain_accounts DROP COLUMN email_verified_at;
ALTER TABLE domain_accounts RENAME COLUMN email_confirmed_at TO email_verified_at;
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION account_status_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP='DELETE' THEN RAISE EXCEPTION 'accounts are retained' USING ERRCODE='23514'; END IF;
  IF OLD.status='CLOSED' AND NEW.status<>'CLOSED' THEN RAISE EXCEPTION 'a closed account stays closed' USING ERRCODE='23514'; END IF;
  IF OLD.status='PENDING_VERIFICATION' AND NEW.status NOT IN ('PENDING_VERIFICATION','CLOSED') AND NEW.email_verified_at IS NULL THEN
    RAISE EXCEPTION 'the email address is not confirmed' USING ERRCODE='23514'; END IF;
  RETURN NEW;
END $$;
-- +goose StatementEnd
-- Its codes lived for a quarter of an hour; sign_in_codes replaces it.
DROP TABLE auth_challenges;
ALTER TABLE auth_sessions DROP CONSTRAINT auth_sessions_step_up_method_check,
    ADD CONSTRAINT auth_sessions_step_up_method_check CHECK (step_up_method IN ('PASSWORD','EMAIL_CODE','TOTP','RECOVERY_CODE')); -- PASSWORD: old rows

-- +goose Down
UPDATE auth_sessions SET step_up_at=NULL,step_up_method=NULL WHERE step_up_method='EMAIL_CODE';
ALTER TABLE auth_sessions DROP CONSTRAINT auth_sessions_step_up_method_check,
    ADD CONSTRAINT auth_sessions_step_up_method_check CHECK (step_up_method IN ('PASSWORD','TOTP','RECOVERY_CODE'));
CREATE TABLE auth_challenges (
    id uuid PRIMARY KEY, account_id uuid NOT NULL REFERENCES domain_accounts(id), purpose text NOT NULL CHECK (purpose IN ('CONFIRM_EMAIL','RESET_PASSWORD','EMAIL_CHANGE')),
    email text NOT NULL, code_hash text NOT NULL, session_id uuid REFERENCES auth_sessions(id), attempts int NOT NULL DEFAULT 0, max_attempts int NOT NULL DEFAULT 5,
    delivery_state text NOT NULL DEFAULT 'PENDING' CHECK (delivery_state IN ('PENDING','ACCEPTED','FAILED')), delivery_attempts int NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL, expires_at timestamptz NOT NULL, consumed_at timestamptz, superseded_at timestamptz);
CREATE INDEX auth_challenges_account ON auth_challenges (account_id,purpose,created_at DESC);
CREATE INDEX auth_challenges_undelivered ON auth_challenges (created_at) WHERE delivery_state='PENDING' AND consumed_at IS NULL AND superseded_at IS NULL;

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
ALTER TABLE domain_accounts RENAME COLUMN email_verified_at TO email_confirmed_at;
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION account_status_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP='DELETE' THEN RAISE EXCEPTION 'accounts are retained' USING ERRCODE='23514'; END IF;
  IF OLD.status='CLOSED' AND NEW.status<>'CLOSED' THEN RAISE EXCEPTION 'a closed account stays closed' USING ERRCODE='23514'; END IF;
  IF OLD.status='PENDING_VERIFICATION' AND NEW.status NOT IN ('PENDING_VERIFICATION','CLOSED') AND NEW.email_confirmed_at IS NULL THEN
    RAISE EXCEPTION 'the email address is not confirmed' USING ERRCODE='23514'; END IF;
  RETURN NEW;
END $$;
-- +goose StatementEnd
