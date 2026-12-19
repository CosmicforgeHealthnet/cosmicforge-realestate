-- +goose Up
-- One row per registered operation. Counts describe completed attempts,
-- independent of event delivery and domain-specific exception queues.
CREATE TABLE provider_sweep_observations (
 operation text PRIMARY KEY CHECK(operation ~ '^[a-z][a-zA-Z0-9]{0,80}$'),
 attempts bigint NOT NULL CHECK(attempts>0),
 failures bigint NOT NULL CHECK(failures BETWEEN 0 AND attempts),
 consecutive_failures bigint NOT NULL CHECK(consecutive_failures BETWEEN 0 AND failures),
 elapsed_ms bigint NOT NULL CHECK(elapsed_ms>=0),
 observed_at timestamptz NOT NULL,
 last_success_at timestamptz,
 last_failure_at timestamptz
) WITH (fillfactor=75);
-- +goose Down
DROP TABLE provider_sweep_observations;
