-- +goose Up
CREATE TABLE professional_supply_observations (
 id uuid PRIMARY KEY,
 contract_id uuid NOT NULL,
 revision bigint NOT NULL,
 state text NOT NULL DEFAULT 'PENDING' CHECK(state IN ('PENDING','IN_PROGRESS','DOCUMENTED','REVIEW','AUTHORITY_CHANGED','UNAVAILABLE','EXPIRED')),
 progress jsonb,
 version bigint NOT NULL DEFAULT 0 CHECK(version>=0),
 observed_at timestamptz,
 failures integer NOT NULL DEFAULT 0 CHECK(failures BETWEEN 0 AND 6),
 next_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 lease_id uuid,
 UNIQUE(contract_id,revision),
 FOREIGN KEY(contract_id,revision) REFERENCES professional_supply_boq(contract_id,revision),
 CHECK(progress IS NULL OR state IN ('IN_PROGRESS','DOCUMENTED','REVIEW'))
);
CREATE INDEX professional_supply_due ON professional_supply_observations(next_at,id);
CREATE INDEX professional_supply_discrepancies ON professional_supply_observations(state,observed_at)
 WHERE state IN ('REVIEW','AUTHORITY_CHANGED','UNAVAILABLE','EXPIRED');
INSERT INTO professional_supply_observations(id,contract_id,revision)
 SELECT id,id,boq_version FROM professional_supply_contracts WHERE state='APPROVED';
CREATE TABLE professional_progress_history(
 observation_id uuid NOT NULL REFERENCES professional_supply_observations(id),
 version bigint NOT NULL CHECK(version>0),
 state text NOT NULL,
 progress jsonb,
 observed_at timestamptz NOT NULL,
 PRIMARY KEY(observation_id,version)
);
CREATE TRIGGER fixed_progress_history BEFORE UPDATE OR DELETE ON professional_progress_history
 FOR EACH ROW EXECUTE FUNCTION professional_history_fixed();

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM professional_progress_history) THEN RAISE EXCEPTION 'retain project supply observations'; END IF;
END $$;
-- +goose StatementEnd
DROP TABLE professional_progress_history,professional_supply_observations;
