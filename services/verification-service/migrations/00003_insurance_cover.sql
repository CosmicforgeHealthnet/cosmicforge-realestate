-- +goose Up
-- Insurance cover (professional indemnity, public liability, fidelity, ...)
-- as a verification type for user and business subjects, initiated by
-- property-manager-service. The cover kind is bound by the case's
-- caller_reference ("insurance:<KIND>").
ALTER TABLE verification_cases DROP CONSTRAINT verification_cases_verification_type_check;
ALTER TABLE verification_cases ADD CONSTRAINT verification_cases_verification_type_check
    CHECK (verification_type IN ('IDENTITY','BUSINESS','PROPERTY_AUTHORITY','PROFESSIONAL_CREDENTIAL','OPERATING_CAPACITY','INSURANCE_COVER'));

-- +goose Down
SELECT 1;
