-- +goose Up
CREATE TABLE business_project_schedule_history (
 grant_id uuid NOT NULL REFERENCES business_project_authorizations(id),
 revision bigint NOT NULL CHECK (revision>0),
 schedule jsonb NOT NULL,
 approval_id uuid UNIQUE NOT NULL REFERENCES approval_requests(id),
 replaced_by text NOT NULL CHECK(replaced_by ~ '^[0-9a-f]{64}$'),
 replaced_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(grant_id,revision),
 UNIQUE(grant_id,replaced_by),
 CHECK(revision=(schedule->>'boq_version')::bigint)
);
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS (SELECT FROM business_project_schedule_history) THEN RAISE EXCEPTION 'retain project variation history'; END IF;
END $$;
-- +goose StatementEnd
DROP TABLE business_project_schedule_history;
