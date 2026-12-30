-- +goose Up
-- Changed accounts are looked up by time, to keep their linked accounts right.
CREATE INDEX owner_accounts_updated ON owner_accounts (updated_at);

-- +goose Down
DROP INDEX owner_accounts_updated;
