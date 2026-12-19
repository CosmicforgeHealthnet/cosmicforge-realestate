-- +goose Up
CREATE TABLE project_schedule_seals (
 contract_id uuid NOT NULL,
 revision bigint NOT NULL CHECK (revision > 0),
 digest text NOT NULL CHECK (digest ~ '^[0-9a-f]{64}$'),
 contractor uuid NOT NULL,
 grant_id uuid NOT NULL,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(contract_id,revision)
);
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS (SELECT FROM project_schedule_seals) THEN RAISE EXCEPTION 'retain project variation seals'; END IF;
END $$;
-- +goose StatementEnd
DROP TABLE project_schedule_seals;
