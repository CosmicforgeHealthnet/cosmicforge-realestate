-- +goose Up
-- The identity check behind an account recovery. It never counts as the
-- account's own identity verification.
ALTER TABLE verification_cases DROP CONSTRAINT verification_cases_verification_type_check;
ALTER TABLE verification_cases ADD CONSTRAINT verification_cases_verification_type_check
    CHECK (verification_type IN ('IDENTITY','BUSINESS','PROPERTY_AUTHORITY','PROFESSIONAL_CREDENTIAL','OPERATING_CAPACITY','INSURANCE_COVER','PROVIDER_CATEGORY','ACCOUNT_RECOVERY'));

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM verification_cases WHERE verification_type='ACCOUNT_RECOVERY') THEN
        RAISE EXCEPTION 'account recovery has case history; retain the additive schema';
    END IF;
END
$$;
-- +goose StatementEnd
ALTER TABLE verification_cases DROP CONSTRAINT verification_cases_verification_type_check;
ALTER TABLE verification_cases ADD CONSTRAINT verification_cases_verification_type_check
    CHECK (verification_type IN ('IDENTITY','BUSINESS','PROPERTY_AUTHORITY','PROFESSIONAL_CREDENTIAL','OPERATING_CAPACITY','INSURANCE_COVER','PROVIDER_CATEGORY'));
