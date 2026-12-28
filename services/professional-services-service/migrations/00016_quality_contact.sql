-- +goose Up
-- Reviews, complaints, protected reports, decisions, handovers,
-- conversations and personal preferences.
CREATE TABLE reviews (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, workspace_id uuid NOT NULL REFERENCES workspaces(id), mandate_id uuid NOT NULL UNIQUE REFERENCES mandates(id), party_domain text NOT NULL DEFAULT '', party_id uuid, party_org uuid, client_id uuid NOT NULL REFERENCES clients(id), service text NOT NULL, revision int NOT NULL DEFAULT 1,
    communication int NOT NULL, timeliness int NOT NULL, clarity int NOT NULL, professionalism int NOT NULL, quality int NOT NULL, comment text NOT NULL DEFAULT '', show_comment boolean NOT NULL DEFAULT false, reply text NOT NULL DEFAULT '', replied_by uuid, replied_at timestamptz,
    state text NOT NULL CHECK (state IN ('PUBLISHED','HIDDEN','WITHDRAWN')), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(),
    CHECK (least(communication,timeliness,clarity,professionalism,quality)>=1 AND greatest(communication,timeliness,clarity,professionalism,quality)<=5));
CREATE INDEX reviews_workspace ON reviews (workspace_id,id DESC);
CREATE TRIGGER reviews_guard BEFORE UPDATE OR DELETE ON reviews FOR EACH ROW EXECUTE FUNCTION domain_state_guard('PUBLISHED>HIDDEN,HIDDEN>PUBLISHED,PUBLISHED>WITHDRAWN,WITHDRAWN>PUBLISHED');
CREATE TABLE review_versions (review_id uuid NOT NULL REFERENCES reviews(id), revision int NOT NULL, content jsonb NOT NULL, author text NOT NULL, created_at timestamptz NOT NULL DEFAULT now(), PRIMARY KEY (review_id,revision));
CREATE TRIGGER review_versions_fixed BEFORE UPDATE OR DELETE ON review_versions FOR EACH ROW EXECUTE FUNCTION professional_history_fixed();
CREATE TABLE complaints (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, workspace_id uuid NOT NULL REFERENCES workspaces(id), mandate_id uuid NOT NULL REFERENCES mandates(id), party_domain text NOT NULL DEFAULT '', party_id uuid, party_org uuid, client_id uuid NOT NULL REFERENCES clients(id), kind text NOT NULL, statement text NOT NULL, wanted text NOT NULL, evidence_ids uuid[] NOT NULL DEFAULT '{}', respond_by timestamptz NOT NULL,
    response text NOT NULL DEFAULT '', proposal text NOT NULL DEFAULT '', responded_by uuid, responded_at timestamptz, resolution text NOT NULL DEFAULT '', closed_at timestamptz,
    state text NOT NULL CHECK (state IN ('OPEN','ANSWERED','RESOLVED','WITHDRAWN','ESCALATED','UPHELD','DISMISSED')), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now());
CREATE UNIQUE INDEX complaints_open ON complaints (mandate_id,kind) WHERE state IN ('OPEN','ANSWERED','ESCALATED');
CREATE INDEX complaints_workspace ON complaints (workspace_id,id DESC);
CREATE INDEX complaints_due ON complaints (respond_by) WHERE state='OPEN';
CREATE TRIGGER complaints_guard BEFORE UPDATE OR DELETE ON complaints FOR EACH ROW EXECUTE FUNCTION domain_state_guard('OPEN>ANSWERED,OPEN>WITHDRAWN,OPEN>ESCALATED,ANSWERED>RESOLVED,ANSWERED>WITHDRAWN,ANSWERED>ESCALATED,ESCALATED>UPHELD,ESCALATED>DISMISSED,UPHELD>DISMISSED,DISMISSED>UPHELD');
CREATE TABLE challenges (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, workspace_id uuid NOT NULL REFERENCES workspaces(id), subject_type text NOT NULL CHECK (subject_type IN ('REVIEW','COMPLAINT')), subject_id uuid NOT NULL, subject_version bigint NOT NULL, side text NOT NULL CHECK (side IN ('PROVIDER','CLIENT')), reason text NOT NULL, statement text NOT NULL, raised_by text NOT NULL,
    state text NOT NULL CHECK (state IN ('OPEN','UPHELD','REJECTED')), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now());
CREATE UNIQUE INDEX challenges_side ON challenges (subject_type,subject_id,side);
CREATE INDEX challenges_open ON challenges (id) WHERE state='OPEN';
CREATE TRIGGER challenges_guard BEFORE UPDATE OR DELETE ON challenges FOR EACH ROW EXECUTE FUNCTION domain_state_guard('OPEN>UPHELD,OPEN>REJECTED');
CREATE TABLE protected_reports (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, kind text NOT NULL, subject text NOT NULL, workspace_id uuid, report_id uuid, statement text NOT NULL, contact text NOT NULL DEFAULT '', receipt_hash text NOT NULL UNIQUE, outcome text NOT NULL DEFAULT '',
    state text NOT NULL CHECK (state IN ('RECEIVED','UNDER_REVIEW','CLOSED')), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now());
CREATE TRIGGER protected_reports_guard BEFORE UPDATE OR DELETE ON protected_reports FOR EACH ROW EXECUTE FUNCTION domain_state_guard('RECEIVED>UNDER_REVIEW,RECEIVED>CLOSED,UNDER_REVIEW>CLOSED');
CREATE TABLE protected_messages (id uuid PRIMARY KEY, report_id uuid NOT NULL REFERENCES protected_reports(id), side text NOT NULL CHECK (side IN ('REPORTER','ADMIN')), body text NOT NULL, created_at timestamptz NOT NULL DEFAULT now());
CREATE TRIGGER protected_messages_fixed BEFORE UPDATE OR DELETE ON protected_messages FOR EACH ROW EXECUTE FUNCTION professional_history_fixed();
CREATE TABLE quality_decisions (id uuid PRIMARY KEY, subject_type text NOT NULL CHECK (subject_type IN ('CHALLENGE','COMPLAINT','PROTECTED_REPORT')), subject_id uuid NOT NULL, subject_version bigint NOT NULL, outcome text NOT NULL, reason text NOT NULL, decided_by uuid NOT NULL, decision_reference text NOT NULL UNIQUE, regulator text NOT NULL DEFAULT '', regulator_reference text NOT NULL DEFAULT '', created_at timestamptz NOT NULL DEFAULT now());
CREATE INDEX quality_decisions_subject ON quality_decisions (subject_id,id);
CREATE TRIGGER quality_decisions_fixed BEFORE UPDATE OR DELETE ON quality_decisions FOR EACH ROW EXECUTE FUNCTION professional_history_fixed();
CREATE TABLE handovers (id uuid PRIMARY KEY, from_mandate uuid NOT NULL REFERENCES mandates(id), to_mandate uuid NOT NULL REFERENCES mandates(id), reason text NOT NULL, ordered_by text NOT NULL, evidence_ids uuid[] NOT NULL DEFAULT '{}', report_ids uuid[] NOT NULL DEFAULT '{}', created_at timestamptz NOT NULL DEFAULT now(), CHECK (from_mandate<>to_mandate));
CREATE INDEX handovers_to ON handovers (to_mandate);
CREATE TRIGGER handovers_fixed BEFORE UPDATE OR DELETE ON handovers FOR EACH ROW EXECUTE FUNCTION professional_history_fixed();

-- CF Meet holds messages and calls. These rows only say who may take part.
CREATE TABLE conversations (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, workspace_id uuid NOT NULL REFERENCES workspaces(id), subject_type text NOT NULL CHECK (subject_type IN ('REQUEST','MANDATE','BOOKING','COMPLAINT')), subject_id uuid NOT NULL, conversation_ref uuid,
    state text NOT NULL CHECK (state IN ('OPEN','CLOSED')), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(), UNIQUE (subject_type,subject_id));
CREATE TRIGGER conversations_guard BEFORE UPDATE OR DELETE ON conversations FOR EACH ROW EXECUTE FUNCTION domain_state_guard('OPEN>CLOSED');
CREATE TABLE conversation_members (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, workspace_id uuid NOT NULL REFERENCES workspaces(id), conversation_id uuid NOT NULL REFERENCES conversations(id), side text NOT NULL CHECK (side IN ('PROVIDER','CLIENT')), domain text NOT NULL, member_id uuid NOT NULL, party_org uuid, principal_id uuid, messages boolean NOT NULL DEFAULT false, voice boolean NOT NULL DEFAULT false, video boolean NOT NULL DEFAULT false, consented_at timestamptz, expires_at timestamptz NOT NULL, next_attempt timestamptz NOT NULL DEFAULT now(), lease_until timestamptz, reason text NOT NULL DEFAULT '',
    state text NOT NULL CHECK (state IN ('PENDING','ACTIVE','REVOKING','REVOKED')), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now());
CREATE UNIQUE INDEX conversation_members_live ON conversation_members (conversation_id,domain,member_id) WHERE state<>'REVOKED';
CREATE INDEX conversation_members_due ON conversation_members (next_attempt) WHERE state<>'REVOKED';
CREATE TRIGGER conversation_members_guard BEFORE UPDATE OR DELETE ON conversation_members FOR EACH ROW EXECUTE FUNCTION domain_state_guard('PENDING>ACTIVE,PENDING>REVOKING,PENDING>REVOKED,ACTIVE>REVOKING,REVOKING>REVOKED');

CREATE TABLE account_preferences (
    account_id uuid PRIMARY KEY REFERENCES domain_accounts(id), version bigint NOT NULL DEFAULT 1, preferred_name text NOT NULL DEFAULT '', phone text NOT NULL DEFAULT '', photo_media_id uuid, high_contrast boolean NOT NULL DEFAULT false, large_text boolean NOT NULL DEFAULT false, screen_reader boolean NOT NULL DEFAULT false, captions boolean NOT NULL DEFAULT false, plain_language boolean NOT NULL DEFAULT false,
    muted text[] NOT NULL DEFAULT '{}', push boolean NOT NULL DEFAULT true, email boolean NOT NULL DEFAULT true, sms_consent boolean NOT NULL DEFAULT false, whatsapp_consent boolean NOT NULL DEFAULT false, messaging_consent_at timestamptz, quiet_from text NOT NULL DEFAULT '', quiet_to text NOT NULL DEFAULT '', updated_at timestamptz NOT NULL DEFAULT now());
ALTER TABLE notices ADD COLUMN delivery text NOT NULL DEFAULT '', ADD COLUMN delivery_checked_at timestamptz;
ALTER TABLE notices DROP CONSTRAINT notices_state_check, ADD CONSTRAINT notices_state_check CHECK (state IN ('PENDING','ACCEPTED','FAILED','MUTED'));
CREATE INDEX notices_delivery ON notices (delivery_checked_at NULLS FIRST) WHERE state='ACCEPTED' AND delivery NOT IN ('DELIVERED','FAILED','SUPPRESSED');

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN IF EXISTS(SELECT FROM reviews) OR EXISTS(SELECT FROM complaints) OR EXISTS(SELECT FROM protected_reports) OR EXISTS(SELECT FROM handovers) THEN RAISE EXCEPTION 'quality records exist; recover forward instead'; END IF; END $$;
-- +goose StatementEnd
DROP INDEX notices_delivery;
UPDATE notices SET state='FAILED' WHERE state='MUTED';
ALTER TABLE notices DROP COLUMN delivery, DROP COLUMN delivery_checked_at, DROP CONSTRAINT notices_state_check, ADD CONSTRAINT notices_state_check CHECK (state IN ('PENDING','ACCEPTED','FAILED'));
DROP TABLE account_preferences,conversation_members,conversations,handovers,quality_decisions,protected_messages,protected_reports,challenges,complaints,review_versions,reviews;
