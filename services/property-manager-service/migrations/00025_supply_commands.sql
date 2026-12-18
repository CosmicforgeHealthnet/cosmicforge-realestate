-- +goose Up
CREATE TABLE manager_supply_dispatch (
 command_id uuid PRIMARY KEY REFERENCES delegated_commands(id),
 state text NOT NULL DEFAULT 'PENDING' CHECK(state IN ('PENDING','ACCEPTED','REJECTED','BLOCKED')),
 provider_result jsonb,
 observed_at timestamptz,
 retry_at timestamptz NOT NULL DEFAULT now(),
 attempts integer NOT NULL DEFAULT 0,
 last_code text
);
CREATE INDEX manager_supply_pending ON manager_supply_dispatch(retry_at) WHERE state='PENDING';
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM manager_supply_dispatch) THEN RAISE EXCEPTION 'retain supplier receipts'; END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE manager_supply_dispatch;
