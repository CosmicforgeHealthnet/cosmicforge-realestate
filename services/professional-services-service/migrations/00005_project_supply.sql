-- +goose Up
ALTER TABLE professional_profiles DROP CONSTRAINT professional_profiles_profession_check,
 ADD CHECK(profession IN ('VALUER','SURVEYOR','LAWYER','INSPECTOR','ARCHITECT','ENGINEER','AUDITOR','QUANTITY_SURVEYOR','PRINCIPAL_CONTRACTOR'));
CREATE TABLE professional_supply_contracts (
 id uuid PRIMARY KEY,
 source_domain text NOT NULL CHECK(source_domain IN ('individual-owner','business-operations')),
 grant_id uuid NOT NULL,
 project_id uuid NOT NULL,
 property_id uuid NOT NULL,
 contractor uuid NOT NULL REFERENCES professional_profiles(account_id),
 inspector uuid NOT NULL REFERENCES professional_profiles(account_id) CHECK(inspector<>contractor),
 grant_terms jsonb NOT NULL,
 grant_digest text NOT NULL,
 expires_at timestamptz NOT NULL,
 state text NOT NULL CHECK(state IN ('ACCEPTED','PROPOSED','RETURNED','APPROVED','WITHDRAWN')),
 version bigint NOT NULL DEFAULT 1,
 boq_version bigint NOT NULL DEFAULT 0,
 accepted_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 UNIQUE(source_domain,grant_id)
);
CREATE INDEX professional_projects_contractor ON professional_supply_contracts(contractor,id);
CREATE INDEX professional_projects_inspector ON professional_supply_contracts(inspector,id);
CREATE TABLE professional_supply_boq (
 contract_id uuid NOT NULL REFERENCES professional_supply_contracts(id),
 revision bigint NOT NULL CHECK(revision>0),
 schedule jsonb NOT NULL,
 digest text UNIQUE NOT NULL,
 proposed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(contract_id,revision)
);
CREATE TABLE professional_supply_reviews (
 contract_id uuid NOT NULL,
 revision bigint NOT NULL,
 reviewer uuid NOT NULL REFERENCES professional_profiles(account_id),
 decision text NOT NULL CHECK(decision IN ('RETURNED','APPROVED')),
 reason text NOT NULL,
 reviewed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(contract_id,revision),
 FOREIGN KEY(contract_id,revision) REFERENCES professional_supply_boq(contract_id,revision)
);
-- +goose StatementBegin
CREATE FUNCTION professional_history_fixed() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 RAISE EXCEPTION 'retain approved contract evidence' USING ERRCODE='23514';
END
$$;
-- +goose StatementEnd
CREATE TRIGGER professional_boq_fixed BEFORE UPDATE OR DELETE ON professional_supply_boq FOR EACH ROW EXECUTE FUNCTION professional_history_fixed();
CREATE TRIGGER professional_review_fixed BEFORE UPDATE OR DELETE ON professional_supply_reviews FOR EACH ROW EXECUTE FUNCTION professional_history_fixed();
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM professional_supply_contracts) OR EXISTS(SELECT FROM professional_profiles WHERE profession='PRINCIPAL_CONTRACTOR') THEN RAISE EXCEPTION 'retain contracts and credentials'; END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE professional_supply_reviews,professional_supply_boq,professional_supply_contracts;
DROP FUNCTION professional_history_fixed();
ALTER TABLE professional_profiles DROP CONSTRAINT professional_profiles_profession_check,
 ADD CHECK(profession IN ('VALUER','SURVEYOR','LAWYER','INSPECTOR','ARCHITECT','ENGINEER','AUDITOR','QUANTITY_SURVEYOR'));
