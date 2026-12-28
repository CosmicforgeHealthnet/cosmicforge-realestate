-- Companies have no sign-in of their own: one Property Operations identity, which
-- uses one-time codes, reaches every company its holder belongs to. Accounts,
-- memberships, sessions and history stay; only the password hashes go.
-- +goose Up
-- The canonical account for which this account was created. Accounts that existed
-- before have none and are attached by proving them.
ALTER TABLE business_accounts ADD COLUMN person_id uuid UNIQUE;
UPDATE business_mfa_challenges SET consumed_at=now() WHERE consumed_at IS NULL;
DROP TABLE business_credentials;

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT FROM business_accounts) THEN RAISE EXCEPTION 'accounts no longer have passwords to restore'; END IF;
END $$;
-- +goose StatementEnd
CREATE TABLE business_credentials (
 account_id uuid PRIMARY KEY REFERENCES business_accounts(id), password_hash text NOT NULL,
 changed_at timestamptz NOT NULL DEFAULT now()
);
ALTER TABLE business_accounts DROP COLUMN person_id;
