-- +goose Up
CREATE TABLE admin_provider_replays (
 id uuid PRIMARY KEY,
 event_id uuid NOT NULL,
 dead_at timestamptz NOT NULL,
 attempts integer NOT NULL CHECK(attempts>0),
 reason_code text NOT NULL CHECK(reason_code IN ('BROKER_RECOVERED','CONTRACT_REPAIRED','ACL_RESTORED')),
 maker uuid NOT NULL REFERENCES domain_accounts(id),
 checker uuid REFERENCES domain_accounts(id) CHECK(checker<>maker),
 state text NOT NULL DEFAULT 'PROPOSED' CHECK(state IN ('PROPOSED','REJECTED','QUEUED','CONFIRMED','BLOCKED')),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 decided_at timestamptz,
 next_attempt timestamptz,
 tries integer NOT NULL DEFAULT 0,
 confirmed_at timestamptz,
 CHECK((state='PROPOSED')=(checker IS NULL)),
 CHECK((state='QUEUED')=(next_attempt IS NOT NULL)),
 CHECK((state='CONFIRMED')=(confirmed_at IS NOT NULL))
);
CREATE UNIQUE INDEX one_recovery_per_failure ON admin_provider_replays(event_id,dead_at) WHERE state IN ('PROPOSED','QUEUED','CONFIRMED');
CREATE INDEX replays_due ON admin_provider_replays(next_attempt) WHERE state='QUEUED';
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM admin_provider_replays) THEN RAISE EXCEPTION 'retain replay approvals'; END IF;
END $$;
-- +goose StatementEnd
DROP TABLE admin_provider_replays;
