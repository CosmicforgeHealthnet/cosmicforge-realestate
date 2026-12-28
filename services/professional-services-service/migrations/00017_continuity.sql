-- +goose Up
-- Helpers of a person, and scoped exports. A helper always acts under their
-- own name and never signs, accepts, quotes or handles money.
CREATE TABLE assistants (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, workspace_id uuid NOT NULL REFERENCES workspaces(id), principal_id uuid NOT NULL REFERENCES domain_accounts(id), email text NOT NULL, assistant_id uuid REFERENCES domain_accounts(id), purpose text NOT NULL, expires_at timestamptz NOT NULL, ended_by uuid,
    state text NOT NULL CHECK (state IN ('INVITED','ACTIVE','DECLINED','ENDED','EXPIRED')), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(), CHECK (assistant_id IS NULL OR assistant_id<>principal_id), CHECK (state<>'ACTIVE' OR assistant_id IS NOT NULL));
CREATE UNIQUE INDEX assistants_live ON assistants (workspace_id,email) WHERE state IN ('INVITED','ACTIVE');
CREATE INDEX assistants_email ON assistants (email) WHERE state IN ('INVITED','ACTIVE');
CREATE INDEX assistants_due ON assistants (expires_at) WHERE state IN ('INVITED','ACTIVE');
CREATE TRIGGER assistants_guard BEFORE UPDATE OR DELETE ON assistants FOR EACH ROW EXECUTE FUNCTION domain_state_guard('INVITED>ACTIVE,INVITED>DECLINED,INVITED>ENDED,INVITED>EXPIRED,ACTIVE>ENDED,ACTIVE>EXPIRED');
CREATE TABLE workspace_exports (id uuid PRIMARY KEY, workspace_id uuid NOT NULL REFERENCES workspaces(id), account_id uuid NOT NULL REFERENCES domain_accounts(id), purpose text NOT NULL, sections text[] NOT NULL CHECK (cardinality(sections) BETWEEN 1 AND 30), counts jsonb NOT NULL, expires_at timestamptz NOT NULL, created_at timestamptz NOT NULL DEFAULT now());
CREATE TRIGGER workspace_exports_fixed BEFORE UPDATE OR DELETE ON workspace_exports FOR EACH ROW EXECUTE FUNCTION professional_history_fixed();

-- +goose Down
UPDATE workspace_memberships SET state='REVOKED',ended_reason='SCHEMA_ROLLBACK',version=version+1,updated_at=now() WHERE 'ASSISTANT'=ANY(roles) AND state IN ('ACTIVE','SUSPENDED');
DROP TABLE workspace_exports,assistants;
