-- +goose Up
ALTER TABLE domain_accounts ADD COLUMN email_verified_at timestamptz;

CREATE TABLE provider_email_challenges (
    id                 uuid PRIMARY KEY,
    email              text        NOT NULL CHECK (email = lower(email) AND length(email) BETWEEN 3 AND 254),
    recipient_id       uuid        NOT NULL,
    code_digest        text        NOT NULL CHECK (length(code_digest) = 64),
    attempts           integer     NOT NULL DEFAULT 0 CHECK (attempts BETWEEN 0 AND 5),
    created_at         timestamptz NOT NULL,
    expires_at         timestamptz NOT NULL CHECK (expires_at > created_at),
    inactive_at        timestamptz,
    next_delivery_at   timestamptz NOT NULL,
    delivery_attempts  integer     NOT NULL DEFAULT 0,
    accepted_at        timestamptz
);

CREATE INDEX provider_email_challenges_email ON provider_email_challenges (email, created_at DESC);
CREATE INDEX provider_email_challenges_delivery ON provider_email_challenges (next_delivery_at)
    WHERE inactive_at IS NULL AND accepted_at IS NULL AND delivery_attempts < 5;

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM domain_accounts WHERE email_verified_at IS NOT NULL) THEN
        RAISE EXCEPTION 'provider email verification is in use; roll back the binary with this schema retained';
    END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE provider_email_challenges;
ALTER TABLE domain_accounts DROP COLUMN email_verified_at;
