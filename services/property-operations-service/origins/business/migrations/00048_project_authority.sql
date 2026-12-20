-- +goose Up
CREATE TABLE business_project_authorizations (
 id uuid PRIMARY KEY,
 organisation_id uuid NOT NULL REFERENCES organisations(id),
 property_id uuid NOT NULL,
 created_by uuid NOT NULL REFERENCES business_accounts(id),
 budget_id uuid NOT NULL,
 budget_line_no integer NOT NULL,
 project_id uuid NOT NULL UNIQUE,
 contract_id uuid NOT NULL UNIQUE,
 approval_id uuid UNIQUE,
 schedule_approval_id uuid UNIQUE,
 grant_data jsonb NOT NULL,
 schedule jsonb,
 state text NOT NULL CHECK(state IN ('PENDING','APPROVED','REVOKED')),
 created_at timestamptz NOT NULL DEFAULT now(),
 revoked_reason text,
 FOREIGN KEY(organisation_id,property_id) REFERENCES properties(organisation_id,id),
 FOREIGN KEY(organisation_id,budget_id) REFERENCES budgets(organisation_id,id),
 FOREIGN KEY(budget_id,budget_line_no) REFERENCES budget_lines(budget_id,line_no),
 FOREIGN KEY(organisation_id,approval_id) REFERENCES approval_requests(organisation_id,id),
 FOREIGN KEY(organisation_id,schedule_approval_id) REFERENCES approval_requests(organisation_id,id),
 CHECK((state='REVOKED')=(revoked_reason IS NOT NULL)),
 CHECK(state<>'APPROVED' OR approval_id IS NOT NULL),
 CHECK((schedule IS NULL)=(schedule_approval_id IS NULL)),
 CHECK(id=(grant_data->>'id')::uuid AND property_id=(grant_data->>'property_id')::uuid AND state=grant_data->>'state'),
 UNIQUE(organisation_id,id,budget_id,budget_line_no)
);
CREATE INDEX business_projects_property ON business_project_authorizations(organisation_id,property_id);
CREATE TABLE business_project_commitments (
 grant_id uuid PRIMARY KEY,
 organisation_id uuid NOT NULL,
 budget_id uuid NOT NULL,
 budget_line_no integer NOT NULL,
 amount_minor bigint NOT NULL CHECK(amount_minor>0),
 digest text UNIQUE NOT NULL CHECK(length(digest)=64),
 committed_at timestamptz NOT NULL DEFAULT now(),
 released_at timestamptz,
 FOREIGN KEY(organisation_id,grant_id,budget_id,budget_line_no)
 REFERENCES business_project_authorizations(organisation_id,id,budget_id,budget_line_no)
);
CREATE INDEX business_project_usage ON business_project_commitments(budget_id,budget_line_no) WHERE released_at IS NULL;
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM business_project_authorizations) THEN RAISE EXCEPTION 'retain project approvals and commitments'; END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE business_project_commitments,business_project_authorizations;
