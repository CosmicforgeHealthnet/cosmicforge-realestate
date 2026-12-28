-- +goose Up
-- Accounts register with an email address and a phone number, and sign in with
-- a code sent to either. A number identifies an account once it is confirmed.
-- Existing accounts keep everything; the password hashes that no route has
-- read since 00004 are removed.
ALTER TABLE domain_accounts
    ADD COLUMN phone text CHECK (phone ~ '^\+[1-9][0-9]{7,14}$'),
    ADD COLUMN phone_verified_at timestamptz,
    ADD CONSTRAINT domain_accounts_phone_proof CHECK (phone_verified_at IS NULL OR phone IS NOT NULL),
    DROP COLUMN password_hash;
CREATE UNIQUE INDEX domain_accounts_phone ON domain_accounts (phone) WHERE phone_verified_at IS NOT NULL;

ALTER TABLE email_otp_challenges RENAME TO otp_challenges;
ALTER TABLE otp_challenges RENAME COLUMN email TO destination;
ALTER TABLE otp_challenges
    DROP CONSTRAINT email_otp_challenges_purpose_check,
    DROP CONSTRAINT email_otp_challenges_email_check,
    ADD COLUMN channel text NOT NULL DEFAULT 'EMAIL' CHECK (channel IN ('EMAIL','SMS')),
    ADD CONSTRAINT otp_challenges_purpose_check CHECK (purpose IN ('REGISTER','LOGIN','STEP_UP','EMAIL_CHANGE','PHONE_CHANGE')),
    ADD CONSTRAINT otp_challenges_destination_check CHECK (destination = lower(destination) AND length(destination) BETWEEN 3 AND 254);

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
DELETE FROM otp_challenges WHERE channel='SMS' OR purpose='PHONE_CHANGE';
ALTER TABLE otp_challenges
    DROP CONSTRAINT otp_challenges_purpose_check,
    DROP CONSTRAINT otp_challenges_destination_check,
    DROP COLUMN channel;
ALTER TABLE otp_challenges RENAME COLUMN destination TO email;
ALTER TABLE otp_challenges RENAME TO email_otp_challenges;
ALTER TABLE email_otp_challenges
    ADD CONSTRAINT email_otp_challenges_purpose_check CHECK (purpose IN ('REGISTER','LOGIN','STEP_UP','EMAIL_CHANGE')),
    ADD CONSTRAINT email_otp_challenges_email_check CHECK (email = lower(email) AND length(email) BETWEEN 3 AND 254);
DROP INDEX domain_accounts_phone;
ALTER TABLE domain_accounts
    DROP CONSTRAINT domain_accounts_phone_proof,
    DROP COLUMN phone_verified_at,
    DROP COLUMN phone,
    ADD COLUMN password_hash text;
