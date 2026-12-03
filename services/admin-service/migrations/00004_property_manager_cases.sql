-- +goose Up
-- Property Manager governance in admin-service: manager complaints, fee
-- disputes and manager payout approvals are review cases with the same
-- maker-checker and TOTP step-up as every privileged decision. Decisions
-- take effect only in the owning services (property-manager-service applies
-- complaint and fee outcomes, payment-service records withdrawal approvals
-- and executes payouts). attributes carries the source's references needed
-- to enforce the decision (never money or personal data).
ALTER TABLE review_cases DROP CONSTRAINT review_cases_kind_check;
ALTER TABLE review_cases ADD CONSTRAINT review_cases_kind_check CHECK (kind IN
    ('DISPUTE','MODERATION','FINANCIAL_REMEDY','HIGH_RISK','APPEAL','MANAGER_COMPLAINT','FEE_DISPUTE','PAYOUT_APPROVAL'));
ALTER TABLE review_cases ADD COLUMN attributes jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(attributes) = 'object');
ALTER TABLE review_cases ADD CONSTRAINT review_cases_pm_money_check
    CHECK (kind NOT IN ('FEE_DISPUTE','PAYOUT_APPROVAL') OR (amount_minor IS NOT NULL AND currency IS NOT NULL));

-- +goose Down
ALTER TABLE review_cases DROP CONSTRAINT review_cases_pm_money_check;
ALTER TABLE review_cases DROP COLUMN attributes;
ALTER TABLE review_cases DROP CONSTRAINT review_cases_kind_check;
ALTER TABLE review_cases ADD CONSTRAINT review_cases_kind_check CHECK (kind IN ('DISPUTE','MODERATION','FINANCIAL_REMEDY','HIGH_RISK','APPEAL'));
