-- +goose Up
CREATE DOMAIN provider_grant_state AS text CHECK (VALUE IN
 ('REQUESTED','EVIDENCE_REQUIRED','UNDER_REVIEW','ACTIVE','PAUSED','SUSPENDED','EXPIRED','REJECTED','WITHDRAWING','WITHDRAWN'));
CREATE TABLE provider_role_grants (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL REFERENCES provider_workspaces(id),
 role text NOT NULL CHECK (role IN ('ARTISAN','VENDOR')),
 state provider_grant_state NOT NULL DEFAULT 'EVIDENCE_REQUIRED',
 version bigint NOT NULL DEFAULT 1 CHECK(version>0),
 UNIQUE(workspace_id,role),
 UNIQUE(id,workspace_id,role)
);
CREATE TABLE provider_category_grants (
 role_id uuid NOT NULL,
 workspace_id uuid NOT NULL,
 role text NOT NULL,
 category_key text NOT NULL,
 state provider_grant_state NOT NULL DEFAULT 'EVIDENCE_REQUIRED',
 category_case_id uuid UNIQUE REFERENCES provider_eligibility_reviews(category_case_id),
 version bigint NOT NULL DEFAULT 1 CHECK(version>0),
 PRIMARY KEY(role_id,category_key),
 FOREIGN KEY(role_id,workspace_id,role) REFERENCES provider_role_grants(id,workspace_id,role),
 FOREIGN KEY(workspace_id,role,category_key) REFERENCES provider_category_verification_cases(workspace_id,provider_role,category_key)
);
CREATE TABLE provider_role_actions (
 role_id uuid NOT NULL REFERENCES provider_role_grants(id),
 version bigint NOT NULL,
 actor_id uuid REFERENCES domain_accounts(id),
 action text NOT NULL,
 CHECK ((actor_id IS NULL) = (action='PROOF_EXPIRED')),
 recorded_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(role_id,version)
);
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT 1 FROM provider_role_grants) THEN
    RAISE EXCEPTION 'role grants exist; retain the additive schema';
 END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE provider_role_actions,provider_category_grants,provider_role_grants;
DROP DOMAIN provider_grant_state;
