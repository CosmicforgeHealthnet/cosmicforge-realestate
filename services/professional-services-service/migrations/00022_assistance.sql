-- +goose Up
-- Requests to the central CosmicForge AI. A suggestion is never a record of
-- the matter: it is kept apart, expires, and only a professional's own words
-- enter a report. Privileged and sealed files are never sent.
CREATE TABLE ai_policies (workspace_id uuid PRIMARY KEY REFERENCES workspaces(id), version bigint NOT NULL DEFAULT 1, enabled boolean NOT NULL, uses text[] NOT NULL DEFAULT '{}', retention_days int NOT NULL CHECK (retention_days BETWEEN 1 AND 90), updated_by uuid NOT NULL REFERENCES domain_accounts(id), updated_at timestamptz NOT NULL DEFAULT now());
CREATE TABLE ai_consents (id uuid PRIMARY KEY, mandate_id uuid NOT NULL REFERENCES mandates(id), given_by text NOT NULL, statement text NOT NULL, created_at timestamptz NOT NULL DEFAULT now(), revoked_at timestamptz, revoked_by text NOT NULL DEFAULT '');
CREATE UNIQUE INDEX ai_consents_live ON ai_consents (mandate_id) WHERE revoked_at IS NULL;
CREATE TABLE ai_jobs (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, workspace_id uuid NOT NULL REFERENCES workspaces(id), mandate_id uuid NOT NULL REFERENCES mandates(id), account_id uuid NOT NULL REFERENCES domain_accounts(id), purpose text NOT NULL, question text NOT NULL DEFAULT '', prompt_version text NOT NULL, language text NOT NULL, sources jsonb NOT NULL, digest text NOT NULL, warnings jsonb NOT NULL DEFAULT '[]',
    output jsonb, dropped int NOT NULL DEFAULT 0, provider text NOT NULL DEFAULT '', model text NOT NULL DEFAULT '', units bigint NOT NULL DEFAULT 0, attempts int NOT NULL DEFAULT 0, next_attempt_at timestamptz NOT NULL, sent_at timestamptz, ready_at timestamptz, failure text NOT NULL DEFAULT '', reviewed_by uuid REFERENCES domain_accounts(id), reviewed_at timestamptz, final_text text NOT NULL DEFAULT '', review_note text NOT NULL DEFAULT '', report_id uuid REFERENCES reports(id), remote_gone boolean NOT NULL DEFAULT false, expires_at timestamptz NOT NULL,
    state text NOT NULL CHECK (state IN ('QUEUED','SENT','READY','FAILED','CANCELLED','ACCEPTED','EDITED','REJECTED','PURGED')), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(), CHECK (state NOT IN ('ACCEPTED','EDITED','REJECTED') OR reviewed_by IS NOT NULL), CHECK (state<>'PURGED' OR output IS NULL AND final_text='' AND question=''));
CREATE INDEX ai_jobs_due ON ai_jobs (next_attempt_at) WHERE state IN ('QUEUED','SENT');
CREATE INDEX ai_jobs_expiry ON ai_jobs (expires_at) WHERE state NOT IN ('PURGED');
CREATE INDEX ai_jobs_remote ON ai_jobs (id) WHERE sent_at IS NOT NULL AND NOT remote_gone AND state IN ('PURGED','CANCELLED');
CREATE INDEX ai_jobs_mandate ON ai_jobs (mandate_id,id DESC);
CREATE TRIGGER ai_jobs_guard BEFORE UPDATE OR DELETE ON ai_jobs FOR EACH ROW EXECUTE FUNCTION domain_state_guard('QUEUED>SENT,QUEUED>FAILED,QUEUED>CANCELLED,SENT>READY,SENT>FAILED,SENT>CANCELLED,READY>ACCEPTED,READY>EDITED,READY>REJECTED,QUEUED>PURGED,SENT>PURGED,READY>PURGED,FAILED>PURGED,CANCELLED>PURGED,ACCEPTED>PURGED,EDITED>PURGED,REJECTED>PURGED');

-- +goose Down
-- +goose StatementBegin
DO $guard$ BEGIN
    IF EXISTS (SELECT FROM ai_jobs) OR EXISTS (SELECT FROM ai_consents) THEN RAISE EXCEPTION 'assistance records exist; use verified recovery'; END IF;
END $guard$;
-- +goose StatementEnd
DROP TABLE ai_jobs,ai_consents,ai_policies;
