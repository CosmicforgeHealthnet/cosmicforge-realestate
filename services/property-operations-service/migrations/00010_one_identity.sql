-- +goose Up
-- One person, one sign-in. A company account that the person created, or that an
-- invitation prepared for them, is attached because they are signed in; an
-- earlier company sign-in is still attached only by proving it.
ALTER TABLE property_operations.origin_link_decisions
    DROP CONSTRAINT origin_link_decisions_decision_check,
    ADD CONSTRAINT origin_link_decisions_decision_check
        CHECK (decision IN ('SELF_ENROLLED','BOTH_IDENTITIES_VERIFIED','CREATED_BY_ACCOUNT'));
ALTER TABLE property_operations.sign_in_setups
    ADD COLUMN company_account_id uuid,
    ADD COLUMN company_session_id uuid,
    ADD COLUMN separate_company boolean NOT NULL DEFAULT false,
    ADD CONSTRAINT sign_in_setups_company CHECK ((company_account_id IS NULL)=(company_session_id IS NULL) AND NOT (separate_company AND company_account_id IS NOT NULL));

-- +goose Down
-- +goose StatementBegin
DO $guard$
BEGIN
    IF EXISTS (SELECT FROM property_operations.origin_link_decisions WHERE decision='CREATED_BY_ACCOUNT') THEN
        RAISE EXCEPTION 'retain account link decisions';
    END IF;
END
$guard$;
-- +goose StatementEnd
ALTER TABLE property_operations.sign_in_setups
    DROP CONSTRAINT sign_in_setups_company,
    DROP COLUMN company_account_id,
    DROP COLUMN company_session_id,
    DROP COLUMN separate_company;
ALTER TABLE property_operations.origin_link_decisions
    DROP CONSTRAINT origin_link_decisions_decision_check,
    ADD CONSTRAINT origin_link_decisions_decision_check CHECK (decision IN ('SELF_ENROLLED','BOTH_IDENTITIES_VERIFIED'));
