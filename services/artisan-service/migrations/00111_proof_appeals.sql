-- +goose Up
-- Appeals preserve the original verification. An overturned decision permits
-- a new application, never an automatic active grant.
CREATE TABLE provider_proof_appeals (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL REFERENCES provider_workspaces(id),
 actor_id uuid NOT NULL REFERENCES domain_accounts(id),
 legal_case_id uuid UNIQUE REFERENCES provider_workspace_verification_cases(id),
 category_case_id uuid UNIQUE REFERENCES provider_category_verification_cases(id),
 proof_id uuid NOT NULL UNIQUE,
 parent_case uuid UNIQUE,
 grounds text CHECK(length(grounds) BETWEEN 10 AND 2000),
 digest text NOT NULL CHECK(digest ~ '^[0-9a-f]{64}$'),
 admin_case uuid UNIQUE,
 admin_version bigint NOT NULL DEFAULT 0 CHECK(admin_version>=0),
 outcome text CHECK(outcome IN ('UPHELD','OVERTURNED')),
 reviewer uuid,
 supervisor uuid,
 next_attempt timestamptz NOT NULL DEFAULT now(),
 created_at timestamptz NOT NULL DEFAULT now(),
 decided_at timestamptz,
 CHECK (num_nonnulls(legal_case_id,category_case_id)=1),
 CHECK (parent_case IS NULL OR category_case_id IS NOT NULL),
 CHECK ((admin_case IS NULL)=(admin_version=0)),
 CHECK ((outcome IS NULL AND reviewer IS NULL AND supervisor IS NULL AND decided_at IS NULL AND grounds IS NOT NULL)
   OR (outcome IS NOT NULL AND admin_case IS NOT NULL AND reviewer IS NOT NULL AND supervisor IS NOT NULL
       AND reviewer<>supervisor AND decided_at IS NOT NULL AND grounds IS NULL))
);
CREATE INDEX provider_pending_proof_appeals ON provider_proof_appeals(next_attempt,id) WHERE outcome IS NULL;
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM provider_proof_appeals) THEN RAISE EXCEPTION 'retain reviewed proof appeals'; END IF;
END $$;
-- +goose StatementEnd
DROP TABLE provider_proof_appeals;
