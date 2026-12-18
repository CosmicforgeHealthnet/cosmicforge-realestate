-- +goose Up
CREATE TABLE professional_supply_handovers(
 contract_id uuid NOT NULL REFERENCES professional_supply_contracts(id),
 version bigint NOT NULL CHECK(version>0),
 actor_id uuid NOT NULL REFERENCES professional_profiles(account_id),
 state text NOT NULL CHECK(state IN ('PROPOSED','APPROVED','RETURNED')),
 digest text NOT NULL UNIQUE CHECK(length(digest)=64),
 report jsonb NOT NULL,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(contract_id,version),
 CHECK(report->>'state'=state AND report->>'digest'=digest AND (report->>'version')::bigint=version)
);
CREATE UNIQUE INDEX professional_final_handover ON professional_supply_handovers(contract_id) WHERE state='APPROVED';
CREATE TRIGGER professional_handover_fixed BEFORE UPDATE OR DELETE ON professional_supply_handovers FOR EACH ROW EXECUTE FUNCTION professional_history_fixed();
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM professional_supply_handovers) THEN RAISE EXCEPTION 'retain handover inspections'; END IF;
END $$;
-- +goose StatementEnd
DROP TABLE professional_supply_handovers;
