-- +goose Up
ALTER TABLE review_cases DROP CONSTRAINT review_cases_kind_check;
ALTER TABLE review_cases ADD CONSTRAINT review_cases_kind_check CHECK (kind IN
 ('DISPUTE','MODERATION','FINANCIAL_REMEDY','HIGH_RISK','APPEAL','MANAGER_COMPLAINT','FEE_DISPUTE','PAYOUT_APPROVAL','PRIVACY_REQUEST','PROVIDER_ELIGIBILITY','ORDER_DISPUTE','PROVIDER_REMEDIATION'));
ALTER TABLE review_cases ADD CONSTRAINT remediation_source CHECK (
 kind<>'PROVIDER_REMEDIATION' OR (source_service='artisan-service' AND source_reference LIKE 'remediation:%'
 AND amount_minor IS NULL AND currency IS NULL AND subject_service IS NULL AND subject_account_id IS NULL
 AND (outcome IS NULL OR outcome IN ('VERIFIED','REJECTED'))));

-- +goose Down
ALTER TABLE review_cases DROP CONSTRAINT remediation_source;
ALTER TABLE review_cases DROP CONSTRAINT review_cases_kind_check;
ALTER TABLE review_cases ADD CONSTRAINT review_cases_kind_check CHECK (kind IN
 ('DISPUTE','MODERATION','FINANCIAL_REMEDY','HIGH_RISK','APPEAL','MANAGER_COMPLAINT','FEE_DISPUTE','PAYOUT_APPROVAL','PRIVACY_REQUEST','PROVIDER_ELIGIBILITY','ORDER_DISPUTE'));
