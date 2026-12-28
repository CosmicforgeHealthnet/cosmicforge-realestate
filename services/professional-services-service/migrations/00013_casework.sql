-- +goose Up
-- Specialist case files. Every record is typed and validated by the service;
-- the database keeps each earlier version, the state rules and the approvals.
CREATE TABLE case_templates (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, workspace_id uuid REFERENCES workspaces(id), kind text NOT NULL, code text NOT NULL, revision int NOT NULL, title text NOT NULL, method text NOT NULL DEFAULT '', content jsonb NOT NULL, state text NOT NULL CHECK (state IN ('DRAFT','PUBLISHED','RETIRED')), created_by uuid, created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(), UNIQUE NULLS NOT DISTINCT (workspace_id,kind,code,revision));
CREATE UNIQUE INDEX case_templates_live ON case_templates (workspace_id,kind,code) NULLS NOT DISTINCT WHERE state='PUBLISHED';
CREATE TRIGGER case_templates_guard BEFORE UPDATE OR DELETE ON case_templates FOR EACH ROW EXECUTE FUNCTION domain_state_guard('DRAFT>PUBLISHED,PUBLISHED>RETIRED,DRAFT>RETIRED');
CREATE TABLE cases (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, workspace_id uuid NOT NULL REFERENCES workspaces(id), mandate_id uuid NOT NULL REFERENCES mandates(id), kind text NOT NULL CHECK (kind IN ('LEGAL','TITLE','SURVEY','VALUATION','INSPECTION','COST','MONITORING','ASSESSMENT','DESIGN','PLANNING')), service text NOT NULL, title text NOT NULL, property_ref uuid, template_id uuid REFERENCES case_templates(id), previous_id uuid REFERENCES cases(id), data jsonb NOT NULL, conclusion jsonb NOT NULL DEFAULT '{}', created_by uuid NOT NULL REFERENCES domain_accounts(id),
    state text NOT NULL CHECK (state IN ('OPEN','CLOSED')), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now());
CREATE INDEX cases_mandate ON cases (mandate_id,id DESC);
CREATE TRIGGER cases_guard BEFORE UPDATE OR DELETE ON cases FOR EACH ROW EXECUTE FUNCTION domain_state_guard('OPEN>CLOSED,CLOSED>OPEN');
CREATE TABLE case_entries (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, workspace_id uuid NOT NULL REFERENCES workspaces(id), case_id uuid NOT NULL REFERENCES cases(id), mandate_id uuid NOT NULL REFERENCES mandates(id), kind text NOT NULL, data jsonb NOT NULL, severity text NOT NULL DEFAULT '', due_on date, evidence_ids uuid[] NOT NULL DEFAULT '{}', author_id uuid NOT NULL REFERENCES domain_accounts(id), resolution text NOT NULL DEFAULT '', resolved_by uuid, resolved_at timestamptz, client_ref uuid, reminded_at timestamptz,
    state text NOT NULL CHECK (state IN ('OPEN','DONE','WAIVED','REMOVED','REPAIRED','APPROVED','SUPERSEDED')), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(), UNIQUE (case_id,client_ref));
CREATE INDEX case_entries_case ON case_entries (case_id,kind,id);
CREATE INDEX case_entries_due ON case_entries (due_on) WHERE state='OPEN' AND due_on IS NOT NULL AND reminded_at IS NULL;
CREATE TRIGGER case_entries_guard BEFORE UPDATE OR DELETE ON case_entries FOR EACH ROW EXECUTE FUNCTION domain_state_guard('OPEN>DONE,OPEN>WAIVED,OPEN>REMOVED,OPEN>REPAIRED,OPEN>APPROVED,DONE>OPEN,WAIVED>OPEN,REPAIRED>OPEN,REPAIRED>DONE,APPROVED>SUPERSEDED,OPEN>SUPERSEDED');
CREATE TABLE case_history (subject_id uuid NOT NULL, version bigint NOT NULL, state text NOT NULL, data jsonb NOT NULL, changed_at timestamptz NOT NULL DEFAULT now(), PRIMARY KEY (subject_id,version));
CREATE TRIGGER case_history_fixed BEFORE UPDATE OR DELETE ON case_history FOR EACH ROW EXECUTE FUNCTION professional_history_fixed();
-- +goose StatementBegin
CREATE FUNCTION case_keep_history() RETURNS trigger LANGUAGE plpgsql AS $fn$
BEGIN INSERT INTO case_history(subject_id,version,state,data) VALUES (NEW.id,NEW.version,NEW.state,NEW.data) ON CONFLICT DO NOTHING; RETURN NEW; END $fn$;
-- +goose StatementEnd
CREATE TRIGGER cases_history AFTER INSERT OR UPDATE ON cases FOR EACH ROW EXECUTE FUNCTION case_keep_history();
CREATE TRIGGER case_entries_history AFTER INSERT OR UPDATE ON case_entries FOR EACH ROW EXECUTE FUNCTION case_keep_history();

CREATE TABLE approvals (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, workspace_id uuid NOT NULL REFERENCES workspaces(id), mandate_id uuid NOT NULL REFERENCES mandates(id), subject_type text NOT NULL, subject_id uuid NOT NULL, title text NOT NULL, detail jsonb NOT NULL, digest text NOT NULL, amount_minor bigint NOT NULL DEFAULT 0, currency text NOT NULL DEFAULT '', requested_by uuid NOT NULL, decided_by text NOT NULL DEFAULT '', decided_at timestamptz, reason text NOT NULL DEFAULT '',
    state text NOT NULL CHECK (state IN ('PENDING','APPROVED','DECLINED','STALE')), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now());
CREATE UNIQUE INDEX approvals_pending ON approvals (subject_type,subject_id) WHERE state='PENDING';
CREATE INDEX approvals_mandate ON approvals (mandate_id,id DESC);
CREATE TRIGGER approvals_guard BEFORE UPDATE OR DELETE ON approvals FOR EACH ROW EXECUTE FUNCTION domain_state_guard('PENDING>APPROVED,PENDING>DECLINED,PENDING>STALE,APPROVED>STALE');
CREATE TABLE escalations (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, workspace_id uuid NOT NULL REFERENCES workspaces(id), mandate_id uuid NOT NULL REFERENCES mandates(id), case_id uuid NOT NULL REFERENCES cases(id), entry_id uuid NOT NULL REFERENCES case_entries(id), title text NOT NULL, advice text NOT NULL, raised_by uuid NOT NULL, acknowledged_by text NOT NULL DEFAULT '', acknowledged_at timestamptz, resolution text NOT NULL DEFAULT '', resolved_at timestamptz, reminders int NOT NULL DEFAULT 0, next_reminder_at timestamptz NOT NULL,
    state text NOT NULL CHECK (state IN ('OPEN','ACKNOWLEDGED','RESOLVED')), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(), UNIQUE (entry_id));
CREATE INDEX escalations_due ON escalations (next_reminder_at) WHERE state='OPEN';
CREATE TRIGGER escalations_guard BEFORE UPDATE OR DELETE ON escalations FOR EACH ROW EXECUTE FUNCTION domain_state_guard('OPEN>ACKNOWLEDGED,OPEN>RESOLVED,ACKNOWLEDGED>RESOLVED');
ALTER TABLE reports ADD COLUMN outcome text NOT NULL DEFAULT '', ADD COLUMN blocking boolean NOT NULL DEFAULT true, ADD CONSTRAINT reports_case FOREIGN KEY (case_id) REFERENCES cases(id);

INSERT INTO case_templates(id,kind,code,revision,title,method,content,state)
SELECT gen_random_uuid(),'INSPECTION',t.code,1,t.title,'Baseline checklist; adapt it to the building.',jsonb_build_object('items',(SELECT jsonb_agg(jsonb_build_object('code',i.code,'area',i.area,'label',i.label,'required',i.required) ORDER BY i.n) FROM (VALUES
 (1,'STRUCTURE','Structure','Structural frame and foundations: cracks, settlement, movement',true),(2,'ROOF','Roof','Roof covering, gutters and leaks',true),(3,'WALLS','Building','Walls and damp',true),(4,'FLOORS','Building','Floors and ceilings',true),(5,'OPENINGS','Building','Doors and windows',true),(6,'PLUMBING','Services','Plumbing and sanitary fittings',true),(7,'ELECTRICAL','Services','Electrical installation and meter',true),(8,'HVAC','Services','Heating, ventilation and cooling',false),(9,'WATER','Services','Water supply, storage and drainage',true),(10,'FIRE','Safety','Fire detection, escape routes and equipment',true),(11,'SECURITY','Safety','Locks, fences and access control',false),(12,'ACCESSIBILITY','Safety','Step-free access and door widths',false)) i(n,code,area,label,required))),'PUBLISHED'
FROM (VALUES ('PRE_PURCHASE','Pre-purchase inspection'),('PRE_RENTAL','Pre-rental inspection'),('MOVE_IN','Move-in inspection'),('MOVE_OUT','Move-out inspection'),('HANDOVER','Handover and snagging'),('MAINTENANCE','Maintenance inspection'),('SAFETY','Safety inspection'),('INSURANCE','Insurance inspection')) t(code,title);

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN IF EXISTS(SELECT FROM cases) OR EXISTS(SELECT FROM approvals) THEN RAISE EXCEPTION 'case files exist; recover forward instead'; END IF; END $$;
-- +goose StatementEnd
ALTER TABLE reports DROP CONSTRAINT reports_case, DROP COLUMN outcome, DROP COLUMN blocking;
DROP TABLE escalations,approvals,case_history,case_entries,cases,case_templates;
DROP FUNCTION case_keep_history();
