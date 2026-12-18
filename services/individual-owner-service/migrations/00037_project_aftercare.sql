-- +goose Up

CREATE TABLE owner_project_aftercare (
 authorization_id uuid PRIMARY KEY REFERENCES owner_project_authorizations(id),
 acceptance_id uuid NOT NULL UNIQUE,
 digest text NOT NULL CHECK(digest ~ '^[0-9a-f]{64}$'),
 cleaning_id uuid NOT NULL UNIQUE REFERENCES maintenance_requests(id),
 schedule_id uuid NOT NULL UNIQUE REFERENCES preventive_schedules(id),
 linked_by uuid NOT NULL REFERENCES owner_accounts(account_id),
 linked_at timestamptz NOT NULL
);
-- +goose StatementBegin
CREATE FUNCTION protect_project_aftercare() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 RAISE EXCEPTION 'retain handover and maintenance evidence' USING ERRCODE='23514';
END $$;
-- +goose StatementEnd
CREATE TRIGGER project_aftercare_fixed BEFORE UPDATE OR DELETE ON owner_project_aftercare FOR EACH ROW EXECUTE FUNCTION protect_project_aftercare();


-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS (SELECT FROM owner_project_aftercare) THEN RAISE EXCEPTION 'retain project and maintenance evidence'; END IF;
END $$;
-- +goose StatementEnd
DROP TABLE owner_project_aftercare;
DROP FUNCTION protect_project_aftercare();
