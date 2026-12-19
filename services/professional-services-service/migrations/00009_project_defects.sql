-- +goose Up
-- Defect findings are immutable, independent of supply and billable works.
CREATE TABLE professional_project_defects (
 contract_id uuid NOT NULL REFERENCES professional_supply_contracts(id),
 reference uuid NOT NULL,
 acceptance_id uuid NOT NULL,
 handover_digest text NOT NULL REFERENCES professional_supply_handovers(digest),
 version bigint NOT NULL CHECK(version>0),
 actor_id uuid NOT NULL,
 state text NOT NULL CHECK(state IN ('REPORTED','REPAIRED','RETURNED','RESOLVED')),
 item jsonb NOT NULL,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(contract_id,reference,version),
 CHECK(item->>'state'=state AND (item->>'version')::bigint=version
 AND (item->'report'->>'acceptance_id')::uuid=acceptance_id AND item->'report'->>'handover_digest'=handover_digest
 AND (item->'report'->>'reference')::uuid=reference)
);
CREATE TRIGGER professional_defects_fixed BEFORE UPDATE OR DELETE ON professional_project_defects FOR EACH ROW EXECUTE FUNCTION professional_history_fixed();
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM professional_project_defects) THEN RAISE EXCEPTION 'retain defect reports and inspections'; END IF;
END $$;
-- +goose StatementEnd
DROP TABLE professional_project_defects;
