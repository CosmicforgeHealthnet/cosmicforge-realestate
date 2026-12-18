-- +goose Up
ALTER TABLE review_cases DROP CONSTRAINT review_cases_kind_check;
ALTER TABLE review_cases ADD CONSTRAINT review_cases_kind_check CHECK (kind IN
 ('DISPUTE','MODERATION','FINANCIAL_REMEDY','HIGH_RISK','APPEAL','MANAGER_COMPLAINT','FEE_DISPUTE','PAYOUT_APPROVAL','PRIVACY_REQUEST','PROVIDER_ELIGIBILITY','ORDER_DISPUTE'));
ALTER TABLE review_cases ADD CONSTRAINT order_dispute_source CHECK (
 kind<>'ORDER_DISPUTE' OR (source_service='artisan-service' AND source_reference LIKE 'vendor-dispute:%'
 AND amount_minor IS NULL AND currency IS NULL AND subject_service IS NULL AND subject_account_id IS NULL
 AND (outcome IS NULL OR outcome IN ('UPHELD','PARTIALLY_UPHELD','REJECTED'))));

-- +goose Down
ALTER TABLE review_cases DROP CONSTRAINT order_dispute_source;
ALTER TABLE review_cases DROP CONSTRAINT review_cases_kind_check;
ALTER TABLE review_cases ADD CONSTRAINT review_cases_kind_check CHECK (kind IN
 ('DISPUTE','MODERATION','FINANCIAL_REMEDY','HIGH_RISK','APPEAL','MANAGER_COMPLAINT','FEE_DISPUTE','PAYOUT_APPROVAL','PRIVACY_REQUEST','PROVIDER_ELIGIBILITY'));
