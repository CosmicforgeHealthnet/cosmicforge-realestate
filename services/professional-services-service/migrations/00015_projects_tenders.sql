-- +goose Up
-- Construction workbenches and professional tenders. Existing private
-- contractor invitations and property-source contracts are not touched.
ALTER TABLE cases DROP CONSTRAINT cases_kind_check, ADD CONSTRAINT cases_kind_check CHECK (kind IN ('LEGAL','TITLE','SURVEY','VALUATION','INSPECTION','COST','MONITORING','ASSESSMENT','DESIGN','PLANNING','PROJECT'));
INSERT INTO service_catalogue(code,version,name,professions,regulated,independent,case_kind,reason)
 SELECT code,version+1,name,professions,regulated,independent,'PROJECT','Construction workbench' FROM current_services WHERE code='CONSTRUCTION_MANAGEMENT';
CREATE UNIQUE INDEX case_entries_activity ON case_entries (case_id,(data->>'code')) WHERE kind='ACTIVITY' AND state<>'REMOVED';
ALTER TABLE service_requests ADD COLUMN agreed_minor bigint CHECK (agreed_minor>0), ADD COLUMN agreed_expense_minor bigint CHECK (agreed_expense_minor>=0);

-- workspace_id is the commissioning firm; an issuer of another service has none.
CREATE TABLE tenders (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, workspace_id uuid REFERENCES workspaces(id), party_domain text NOT NULL, party_id uuid NOT NULL, party_org uuid, issuer_name text NOT NULL, previous_id uuid REFERENCES tenders(id), revision int NOT NULL DEFAULT 1,
    title text NOT NULL, services text[] NOT NULL CHECK (cardinality(services)>0), jurisdiction text NOT NULL, scope text NOT NULL, deliverables text[] NOT NULL DEFAULT '{}', requirements text NOT NULL DEFAULT '', confidentiality text NOT NULL, conflict_policy text NOT NULL DEFAULT '', visibility text NOT NULL CHECK (visibility IN ('PUBLIC','INVITED')), party_role text NOT NULL, authority_reference text NOT NULL,
    currency text NOT NULL, budget_minor bigint CHECK (budget_minor>0), show_budget boolean NOT NULL DEFAULT false, two_envelope boolean NOT NULL DEFAULT false, minimum_score int NOT NULL DEFAULT 0, subcontracting boolean NOT NULL DEFAULT false, criteria jsonb NOT NULL, documents jsonb NOT NULL DEFAULT '[]', property_ref uuid, property_label text NOT NULL DEFAULT '', project_ref uuid,
    closes_at timestamptz NOT NULL, published_at timestamptz, opened_at timestamptz, priced_at timestamptz, awarded_bid uuid, awarded_by text NOT NULL DEFAULT '', end_reason text NOT NULL DEFAULT '',
    state text NOT NULL CHECK (state IN ('DRAFT','OPEN','EVALUATION','PRICED','AWARDED','CANCELLED')), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(), CHECK ((state='AWARDED') = (awarded_bid IS NOT NULL)));
CREATE INDEX tenders_party ON tenders (party_domain,party_id,id DESC);
CREATE INDEX tenders_open ON tenders (closes_at) WHERE state='OPEN';
CREATE TRIGGER tenders_guard BEFORE UPDATE OR DELETE ON tenders FOR EACH ROW EXECUTE FUNCTION domain_state_guard('DRAFT>OPEN,DRAFT>CANCELLED,OPEN>EVALUATION,OPEN>PRICED,OPEN>CANCELLED,EVALUATION>PRICED,EVALUATION>CANCELLED,PRICED>AWARDED,PRICED>CANCELLED');
CREATE TABLE tender_revisions (tender_id uuid NOT NULL REFERENCES tenders(id), revision int NOT NULL, terms jsonb NOT NULL, digest text NOT NULL, note text NOT NULL, created_at timestamptz NOT NULL DEFAULT now(), PRIMARY KEY (tender_id,revision));
CREATE TRIGGER tender_revisions_fixed BEFORE UPDATE OR DELETE ON tender_revisions FOR EACH ROW EXECUTE FUNCTION professional_history_fixed();
CREATE TABLE tender_invitations (tender_id uuid NOT NULL REFERENCES tenders(id), workspace_id uuid NOT NULL REFERENCES workspaces(id), invited_at timestamptz NOT NULL DEFAULT now(), PRIMARY KEY (tender_id,workspace_id));
CREATE INDEX tender_invitations_workspace ON tender_invitations (workspace_id);
CREATE TABLE bids (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, tender_id uuid NOT NULL REFERENCES tenders(id), workspace_id uuid NOT NULL REFERENCES workspaces(id), lead_id uuid NOT NULL REFERENCES domain_accounts(id), service text NOT NULL, arrangement text NOT NULL DEFAULT 'JOINT' CHECK (arrangement IN ('JOINT','SUBCONTRACT')), tender_revision int NOT NULL, revision int NOT NULL DEFAULT 0,
    proposal jsonb NOT NULL DEFAULT '{}', amount_minor bigint NOT NULL DEFAULT 0, expense_minor bigint NOT NULL DEFAULT 0, interests jsonb NOT NULL DEFAULT '[]', digest text NOT NULL DEFAULT '', submitted_at timestamptz, submitted_by uuid, note text NOT NULL DEFAULT '',
    state text NOT NULL CHECK (state IN ('DRAFT','SUBMITTED','WITHDRAWN','INADMISSIBLE','REJECTED','AWARDED')), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(), UNIQUE (tender_id,workspace_id), CHECK (state<>'SUBMITTED' OR digest<>''));
CREATE INDEX bids_workspace ON bids (workspace_id,id DESC);
CREATE UNIQUE INDEX bids_awarded ON bids (tender_id) WHERE state='AWARDED';
CREATE TRIGGER bids_guard BEFORE UPDATE OR DELETE ON bids FOR EACH ROW EXECUTE FUNCTION domain_state_guard('DRAFT>SUBMITTED,DRAFT>WITHDRAWN,SUBMITTED>DRAFT,SUBMITTED>WITHDRAWN,WITHDRAWN>DRAFT,SUBMITTED>INADMISSIBLE,SUBMITTED>REJECTED,SUBMITTED>AWARDED');
ALTER TABLE tenders ADD CONSTRAINT tenders_award FOREIGN KEY (awarded_bid) REFERENCES bids(id);
CREATE TABLE bid_submissions (bid_id uuid NOT NULL REFERENCES bids(id), revision int NOT NULL, content jsonb NOT NULL, digest text NOT NULL, submitted_by uuid NOT NULL, submitted_at timestamptz NOT NULL, PRIMARY KEY (bid_id,revision));
CREATE TRIGGER bid_submissions_fixed BEFORE UPDATE OR DELETE ON bid_submissions FOR EACH ROW EXECUTE FUNCTION professional_history_fixed();
CREATE TABLE bid_partners (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, bid_id uuid NOT NULL REFERENCES bids(id), workspace_id uuid NOT NULL REFERENCES workspaces(id), account_id uuid REFERENCES domain_accounts(id), service text NOT NULL, responsibility text NOT NULL, share_minor bigint NOT NULL CHECK (share_minor>0), interests jsonb NOT NULL DEFAULT '[]', answered_at timestamptz,
    state text NOT NULL CHECK (state IN ('INVITED','ACCEPTED','DECLINED','REMOVED')), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now());
CREATE UNIQUE INDEX bid_partners_live ON bid_partners (bid_id,workspace_id) WHERE state IN ('INVITED','ACCEPTED');
CREATE INDEX bid_partners_workspace ON bid_partners (workspace_id);
CREATE TRIGGER bid_partners_guard BEFORE UPDATE OR DELETE ON bid_partners FOR EACH ROW EXECUTE FUNCTION domain_state_guard('INVITED>ACCEPTED,INVITED>DECLINED,INVITED>REMOVED,ACCEPTED>REMOVED,ACCEPTED>DECLINED');
CREATE TABLE tender_messages (id uuid PRIMARY KEY, tender_id uuid NOT NULL REFERENCES tenders(id), workspace_id uuid REFERENCES workspaces(id), kind text NOT NULL CHECK (kind IN ('QUESTION','ANSWER','AMENDMENT','APPEAL','APPEAL_ANSWER')), reply_to uuid REFERENCES tender_messages(id), body text NOT NULL, author text NOT NULL, public boolean NOT NULL DEFAULT false, created_at timestamptz NOT NULL DEFAULT now());
CREATE UNIQUE INDEX tender_messages_answer ON tender_messages (reply_to) WHERE reply_to IS NOT NULL;
CREATE INDEX tender_messages_tender ON tender_messages (tender_id,id);
CREATE TRIGGER tender_messages_fixed BEFORE UPDATE OR DELETE ON tender_messages FOR EACH ROW EXECUTE FUNCTION professional_history_fixed();
CREATE TABLE bid_scores (id uuid PRIMARY KEY, bid_id uuid NOT NULL REFERENCES bids(id), tender_id uuid NOT NULL REFERENCES tenders(id), evaluator text NOT NULL, statement text NOT NULL, scores jsonb NOT NULL, bid_digest text NOT NULL, created_at timestamptz NOT NULL DEFAULT now(), UNIQUE (bid_id,evaluator));
CREATE TRIGGER bid_scores_fixed BEFORE UPDATE OR DELETE ON bid_scores FOR EACH ROW EXECUTE FUNCTION professional_history_fixed();

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN IF EXISTS(SELECT FROM tenders) OR EXISTS(SELECT FROM cases WHERE kind='PROJECT') THEN RAISE EXCEPTION 'tenders or projects exist; recover forward instead'; END IF; END $$;
-- +goose StatementEnd
DROP TABLE bid_scores,tender_messages,bid_partners,bid_submissions;
ALTER TABLE tenders DROP CONSTRAINT tenders_award;
DROP TABLE bids,tender_invitations,tender_revisions,tenders;
ALTER TABLE service_requests DROP COLUMN agreed_minor, DROP COLUMN agreed_expense_minor;
DROP INDEX case_entries_activity;
ALTER TABLE service_catalogue DISABLE TRIGGER service_catalogue_fixed;
DELETE FROM service_catalogue WHERE code='CONSTRUCTION_MANAGEMENT' AND reason='Construction workbench';
ALTER TABLE service_catalogue ENABLE TRIGGER service_catalogue_fixed;
ALTER TABLE cases DROP CONSTRAINT cases_kind_check, ADD CONSTRAINT cases_kind_check CHECK (kind IN ('LEGAL','TITLE','SURVEY','VALUATION','INSPECTION','COST','MONITORING','ASSESSMENT','DESIGN','PLANNING'));
