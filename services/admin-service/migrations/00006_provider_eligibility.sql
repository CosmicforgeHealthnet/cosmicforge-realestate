-- +goose Up
ALTER TABLE review_cases DROP CONSTRAINT review_cases_kind_check;
ALTER TABLE review_cases ADD CONSTRAINT review_cases_kind_check CHECK (kind IN
    ('DISPUTE','MODERATION','FINANCIAL_REMEDY','HIGH_RISK','APPEAL','MANAGER_COMPLAINT','FEE_DISPUTE','PAYOUT_APPROVAL','PRIVACY_REQUEST','PROVIDER_ELIGIBILITY'));
ALTER TABLE review_cases ADD CONSTRAINT provider_eligibility_source CHECK (
    kind <> 'PROVIDER_ELIGIBILITY' OR (source_service='artisan-service' AND
    (outcome IS NULL OR outcome IN ('APPROVED','REJECTED'))));

-- +goose Down
ALTER TABLE review_cases DROP CONSTRAINT provider_eligibility_source;
ALTER TABLE review_cases DROP CONSTRAINT review_cases_kind_check;
ALTER TABLE review_cases ADD CONSTRAINT review_cases_kind_check CHECK (kind IN
    ('DISPUTE','MODERATION','FINANCIAL_REMEDY','HIGH_RISK','APPEAL','MANAGER_COMPLAINT','FEE_DISPUTE','PAYOUT_APPROVAL','PRIVACY_REQUEST'));
