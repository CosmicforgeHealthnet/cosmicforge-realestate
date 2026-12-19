-- +goose Up
CREATE TABLE professional_contractor_companies (
 id uuid PRIMARY KEY,
 principal uuid NOT NULL REFERENCES professional_profiles(account_id),
 registered_name text NOT NULL CHECK(char_length(registered_name) BETWEEN 3 AND 150),
 dossier_digest text NOT NULL UNIQUE CHECK(length(dossier_digest)=64),
 verification_id uuid UNIQUE,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 submitted_at timestamptz,
 CHECK((verification_id IS NULL)=(submitted_at IS NULL))
);
CREATE INDEX professional_companies_by_principal ON professional_contractor_companies(principal,id DESC);
CREATE TABLE professional_company_evidence (
 media_id uuid PRIMARY KEY,
 company_id uuid NOT NULL REFERENCES professional_contractor_companies(id),
 purpose text NOT NULL CHECK(purpose IN ('BUSINESS_REGISTRATION_DOCUMENT','SIGNATORY_AUTHORITY')),
 UNIQUE(company_id,purpose)
);
CREATE TRIGGER professional_company_evidence_fixed BEFORE UPDATE OR DELETE ON professional_company_evidence FOR EACH ROW EXECUTE FUNCTION professional_history_fixed();

CREATE TABLE professional_construction_tenders (
 id uuid PRIMARY KEY,
 source_domain text NOT NULL CHECK(source_domain IN ('individual-owner','business-operations')),
 grant_id uuid NOT NULL,
 contractor uuid NOT NULL REFERENCES professional_profiles(account_id),
 company_id uuid REFERENCES professional_contractor_companies(id),
 grant_digest text NOT NULL CHECK(length(grant_digest)=64),
 expires_at timestamptz NOT NULL,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 UNIQUE(source_domain,grant_id)
);
CREATE INDEX professional_tenders_by_actor ON professional_construction_tenders(contractor,id DESC);
CREATE TABLE professional_tender_decisions (
 tender_id uuid PRIMARY KEY REFERENCES professional_construction_tenders(id),
 decision text NOT NULL CHECK(decision IN ('DECLINED','ACCEPTED')),
 verified_principal uuid NOT NULL,
 verified_company uuid,
 decided_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE TRIGGER professional_tender_fixed BEFORE UPDATE OR DELETE ON professional_construction_tenders FOR EACH ROW EXECUTE FUNCTION professional_history_fixed();
CREATE TRIGGER professional_tender_decision_fixed BEFORE UPDATE OR DELETE ON professional_tender_decisions FOR EACH ROW EXECUTE FUNCTION professional_history_fixed();
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM professional_contractor_companies) OR EXISTS(SELECT FROM professional_construction_tenders) THEN
 RAISE EXCEPTION 'retain professional company and contract evidence';
 END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE professional_tender_decisions,professional_construction_tenders,professional_company_evidence,professional_contractor_companies;
