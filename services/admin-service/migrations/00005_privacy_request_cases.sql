-- +goose Up
-- Property Manager privacy requests (erasure, rectification, restriction)
-- are reviewed in admin-service with maker-checker and TOTP; the decision is
-- carried out by property-manager-service (legal holds and open obligations
-- still block erasure there).
ALTER TABLE review_cases DROP CONSTRAINT review_cases_kind_check;
ALTER TABLE review_cases ADD CONSTRAINT review_cases_kind_check CHECK (kind IN
    ('DISPUTE','MODERATION','FINANCIAL_REMEDY','HIGH_RISK','APPEAL','MANAGER_COMPLAINT','FEE_DISPUTE','PAYOUT_APPROVAL','PRIVACY_REQUEST'));

-- +goose Down
ALTER TABLE review_cases DROP CONSTRAINT review_cases_kind_check;
ALTER TABLE review_cases ADD CONSTRAINT review_cases_kind_check CHECK (kind IN
    ('DISPUTE','MODERATION','FINANCIAL_REMEDY','HIGH_RISK','APPEAL','MANAGER_COMPLAINT','FEE_DISPUTE','PAYOUT_APPROVAL'));
