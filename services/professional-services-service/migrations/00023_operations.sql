-- +goose Up
-- Outcome and duration of every background task; never a message or a name.
CREATE TABLE sweep_runs (task text PRIMARY KEY, attempts bigint NOT NULL, failures bigint NOT NULL, consecutive_failures bigint NOT NULL, elapsed_ms bigint NOT NULL, observed_at timestamptz NOT NULL, last_success_at timestamptz, last_failure_at timestamptz);
CREATE INDEX mandates_keyset ON mandates (workspace_id,id DESC);

-- +goose Down
DROP INDEX mandates_keyset;
DROP TABLE sweep_runs;
