-- +goose Up
-- Correction authorizes a fresh KYB case only. The existing registration
-- constraint and its original workspace are never displaced.
CREATE TABLE provider_registration_corrections (
 previous_case uuid PRIMARY KEY REFERENCES provider_workspace_verification_cases(id),
 replacement_case uuid UNIQUE NOT NULL REFERENCES provider_workspace_verification_cases(id),
 applicant uuid NOT NULL REFERENCES domain_accounts(id),
 admin_case uuid UNIQUE NOT NULL,
 decision_version bigint NOT NULL CHECK(decision_version>0),
 reviewer uuid NOT NULL,
 supervisor uuid NOT NULL,
 proposal_digest text UNIQUE NOT NULL CHECK (proposal_digest ~ '^[0-9a-f]{64}$'),
 applied_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 CHECK(reviewer<>supervisor AND previous_case<>replacement_case)
);
CREATE TRIGGER registry_correction_history BEFORE UPDATE OR DELETE ON provider_registration_corrections
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS (SELECT FROM provider_registration_corrections) THEN RAISE EXCEPTION 'retain registration corrections'; END IF;
END $$;
-- +goose StatementEnd
DROP TABLE provider_registration_corrections;
