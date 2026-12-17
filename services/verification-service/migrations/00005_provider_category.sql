-- +goose Up
ALTER TABLE verification_cases DROP CONSTRAINT verification_cases_verification_type_check;
ALTER TABLE verification_cases DROP CONSTRAINT verification_cases_subject_type_check;
ALTER TABLE verification_cases ADD CONSTRAINT verification_cases_verification_type_check
    CHECK (verification_type IN ('IDENTITY','BUSINESS','PROPERTY_AUTHORITY','PROFESSIONAL_CREDENTIAL','OPERATING_CAPACITY','INSURANCE_COVER','PROVIDER_CATEGORY'));
ALTER TABLE verification_cases ADD CONSTRAINT verification_cases_subject_type_check
    CHECK (subject_type IN ('USER','BUSINESS','PROPERTY','PROFESSIONAL','PROVIDER_CATEGORY'));
ALTER TABLE verification_cases ADD CONSTRAINT verification_cases_provider_category_scope
    CHECK ((verification_type='PROVIDER_CATEGORY')=(subject_type='PROVIDER_CATEGORY')
        AND (verification_type<>'PROVIDER_CATEGORY' OR (subject_domain='artisan' AND requested_by_service='artisan-service')));

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM verification_cases WHERE verification_type='PROVIDER_CATEGORY') THEN
        RAISE EXCEPTION 'provider category verification has case history; retain the additive schema';
    END IF;
END
$$;
-- +goose StatementEnd
ALTER TABLE verification_cases DROP CONSTRAINT verification_cases_provider_category_scope;
ALTER TABLE verification_cases DROP CONSTRAINT verification_cases_verification_type_check;
ALTER TABLE verification_cases DROP CONSTRAINT verification_cases_subject_type_check;
ALTER TABLE verification_cases ADD CONSTRAINT verification_cases_verification_type_check
    CHECK (verification_type IN ('IDENTITY','BUSINESS','PROPERTY_AUTHORITY','PROFESSIONAL_CREDENTIAL','OPERATING_CAPACITY','INSURANCE_COVER'));
ALTER TABLE verification_cases ADD CONSTRAINT verification_cases_subject_type_check
    CHECK (subject_type IN ('USER','BUSINESS','PROPERTY','PROFESSIONAL'));
