-- +goose Up
ALTER TABLE provider_onboarding_flows DROP CONSTRAINT provider_onboarding_flows_state_check;
ALTER TABLE provider_onboarding_flows ADD CONSTRAINT provider_onboarding_flows_state_check CHECK (state IN ('DRAFT','SUBMITTED'));
ALTER TABLE provider_role_applications DROP CONSTRAINT provider_role_applications_state_check;
ALTER TABLE provider_role_applications ADD CONSTRAINT provider_role_applications_state_check CHECK (state IN ('DRAFT','EVIDENCE_REQUIRED'));

-- +goose Down
-- Constraint replacement fails safely if submitted applications already exist.
ALTER TABLE provider_role_applications DROP CONSTRAINT provider_role_applications_state_check;
ALTER TABLE provider_role_applications ADD CONSTRAINT provider_role_applications_state_check CHECK (state='DRAFT');
ALTER TABLE provider_onboarding_flows DROP CONSTRAINT provider_onboarding_flows_state_check;
ALTER TABLE provider_onboarding_flows ADD CONSTRAINT provider_onboarding_flows_state_check CHECK (state='DRAFT');
