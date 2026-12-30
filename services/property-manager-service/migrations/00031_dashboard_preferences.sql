-- +goose Up
-- Presentation settings only. No account data, metrics or authority snapshots.
CREATE TABLE manager_dashboard_preferences (
 account_id uuid NOT NULL REFERENCES domain_accounts(id) ON DELETE CASCADE,
 workspace text NOT NULL,
 role_key text NOT NULL,
 preferences jsonb NOT NULL CHECK(jsonb_typeof(preferences)='object'),
 revision bigint NOT NULL CHECK(revision > 0),
 updated_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(account_id,workspace,role_key)
);
-- +goose Down
DROP TABLE manager_dashboard_preferences;
