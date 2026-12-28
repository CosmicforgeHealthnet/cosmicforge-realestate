-- +goose Up
-- Data rooms, signed reports, holds and access history. Media keeps bytes,
-- scanning and integrity; this schema keeps references, digests and grants.
CREATE TABLE evidence_items (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, workspace_id uuid NOT NULL REFERENCES workspaces(id), mandate_id uuid NOT NULL REFERENCES mandates(id), category text NOT NULL, label text NOT NULL, folder text NOT NULL DEFAULT '', tags text[] NOT NULL DEFAULT '{}', required boolean NOT NULL DEFAULT false, requested_from text NOT NULL DEFAULT '' CHECK (requested_from IN ('','CLIENT','TEAM')), due_on date,
    confidentiality text NOT NULL CHECK (confidentiality IN ('STANDARD','PRIVILEGED','SEALED')), disciplines text[] NOT NULL DEFAULT '{}', source text NOT NULL DEFAULT '' CHECK (source IN ('','PROVIDER','CLIENT')), provenance text NOT NULL DEFAULT '', property_ref uuid, media_id uuid, revision int NOT NULL DEFAULT 0, sha256 text NOT NULL DEFAULT '', size_bytes bigint NOT NULL DEFAULT 0, mime_type text NOT NULL DEFAULT '', document_date date, expires_on date, uploaded_by text NOT NULL DEFAULT '',
    client_visible boolean NOT NULL DEFAULT false, reason text NOT NULL DEFAULT '', state text NOT NULL CHECK (state IN ('REQUESTED','PROVIDED','ACCEPTED','REJECTED','UNAVAILABLE','QUARANTINED')), created_by uuid, created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(), CHECK (state IN ('REQUESTED','UNAVAILABLE') OR media_id IS NOT NULL));
CREATE INDEX evidence_items_mandate ON evidence_items (mandate_id,id DESC);
CREATE INDEX evidence_items_media ON evidence_items (media_id) WHERE media_id IS NOT NULL;
CREATE TRIGGER evidence_items_guard BEFORE UPDATE OR DELETE ON evidence_items FOR EACH ROW EXECUTE FUNCTION domain_state_guard('REQUESTED>PROVIDED,REQUESTED>UNAVAILABLE,UNAVAILABLE>PROVIDED,PROVIDED>ACCEPTED,PROVIDED>REJECTED,REJECTED>PROVIDED,ACCEPTED>PROVIDED,PROVIDED>QUARANTINED,ACCEPTED>QUARANTINED,REJECTED>QUARANTINED,QUARANTINED>PROVIDED');
CREATE TABLE evidence_versions (item_id uuid NOT NULL REFERENCES evidence_items(id), revision int NOT NULL, media_id uuid NOT NULL, sha256 text NOT NULL, size_bytes bigint NOT NULL, mime_type text NOT NULL, source text NOT NULL, provenance text NOT NULL, uploaded_by text NOT NULL, created_at timestamptz NOT NULL DEFAULT now(), PRIMARY KEY (item_id,revision));
CREATE TRIGGER evidence_versions_fixed BEFORE UPDATE OR DELETE ON evidence_versions FOR EACH ROW EXECUTE FUNCTION professional_history_fixed();
CREATE TABLE evidence_grants (
    id uuid PRIMARY KEY, workspace_id uuid NOT NULL REFERENCES workspaces(id), mandate_id uuid NOT NULL REFERENCES mandates(id), item_id uuid NOT NULL REFERENCES evidence_items(id), account_id uuid NOT NULL REFERENCES domain_accounts(id), permissions text[] NOT NULL CHECK (permissions <@ ARRAY['VIEW','DOWNLOAD','SHARE'] AND cardinality(permissions)>0), purpose text NOT NULL, granted_by uuid NOT NULL, expires_at timestamptz NOT NULL, revoked_at timestamptz, created_at timestamptz NOT NULL DEFAULT now());
CREATE INDEX evidence_grants_live ON evidence_grants (item_id,account_id) WHERE revoked_at IS NULL;
CREATE TABLE room_questions (id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, workspace_id uuid NOT NULL REFERENCES workspaces(id), mandate_id uuid NOT NULL REFERENCES mandates(id), item_id uuid REFERENCES evidence_items(id), side text NOT NULL CHECK (side IN ('PROVIDER','CLIENT')), asked_by text NOT NULL, question text NOT NULL, answer text NOT NULL DEFAULT '', answered_by text NOT NULL DEFAULT '', answered_at timestamptz, state text NOT NULL CHECK (state IN ('OPEN','ANSWERED')), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now());
CREATE INDEX room_questions_mandate ON room_questions (mandate_id,id DESC);
CREATE TRIGGER room_questions_guard BEFORE UPDATE OR DELETE ON room_questions FOR EACH ROW EXECUTE FUNCTION domain_state_guard('OPEN>ANSWERED');
CREATE TABLE private_notes (id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, workspace_id uuid NOT NULL REFERENCES workspaces(id), mandate_id uuid NOT NULL REFERENCES mandates(id), account_id uuid NOT NULL REFERENCES domain_accounts(id), privileged boolean NOT NULL DEFAULT false, body text NOT NULL, created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now());
CREATE INDEX private_notes_own ON private_notes (account_id,mandate_id,id DESC);
CREATE TABLE access_log (id uuid PRIMARY KEY, workspace_id uuid NOT NULL, mandate_id uuid, subject_type text NOT NULL, subject_id uuid NOT NULL, actor text NOT NULL, action text NOT NULL, purpose text NOT NULL DEFAULT '', watermark text NOT NULL DEFAULT '', granted boolean NOT NULL DEFAULT true, created_at timestamptz NOT NULL DEFAULT now());
CREATE INDEX access_log_subject ON access_log (subject_id,id DESC);
CREATE INDEX access_log_workspace ON access_log (workspace_id,id DESC);
CREATE TRIGGER access_log_fixed BEFORE UPDATE OR DELETE ON access_log FOR EACH ROW EXECUTE FUNCTION professional_history_fixed();
CREATE TABLE legal_holds (id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, workspace_id uuid NOT NULL REFERENCES workspaces(id), mandate_id uuid NOT NULL REFERENCES mandates(id), reason text NOT NULL, reference text NOT NULL, placed_by text NOT NULL, released_by text NOT NULL DEFAULT '', released_at timestamptz, state text NOT NULL CHECK (state IN ('ACTIVE','RELEASED')), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(), UNIQUE (mandate_id,reference));
CREATE TRIGGER legal_holds_guard BEFORE UPDATE OR DELETE ON legal_holds FOR EACH ROW EXECUTE FUNCTION domain_state_guard('ACTIVE>RELEASED');
CREATE TABLE media_holds (hold_id uuid NOT NULL REFERENCES legal_holds(id), media_id uuid NOT NULL, action text NOT NULL CHECK (action IN ('PLACE','RELEASE')), attempts int NOT NULL DEFAULT 0, next_at timestamptz NOT NULL DEFAULT now(), done_at timestamptz, error text NOT NULL DEFAULT '', PRIMARY KEY (hold_id,media_id,action));
CREATE INDEX media_holds_due ON media_holds (next_at) WHERE done_at IS NULL;

CREATE TABLE signing_keys (id text PRIMARY KEY, algorithm text NOT NULL CHECK (algorithm='Ed25519'), public_key text NOT NULL, created_at timestamptz NOT NULL DEFAULT now());
CREATE TRIGGER signing_keys_fixed BEFORE UPDATE OR DELETE ON signing_keys FOR EACH ROW EXECUTE FUNCTION professional_history_fixed();
CREATE TABLE reports (
    id uuid PRIMARY KEY, version bigint NOT NULL DEFAULT 1, workspace_id uuid NOT NULL REFERENCES workspaces(id), mandate_id uuid NOT NULL REFERENCES mandates(id), series_id uuid NOT NULL, revision int NOT NULL, previous_id uuid REFERENCES reports(id), change_reason text NOT NULL DEFAULT '', case_id uuid, kind text NOT NULL, title text NOT NULL, language text NOT NULL, body jsonb NOT NULL, signers jsonb NOT NULL, valid_until date, property_ref uuid,
    content text NOT NULL DEFAULT '', manifest text NOT NULL DEFAULT '', manifest_digest text NOT NULL DEFAULT '', frozen_at timestamptz, signed_at timestamptz, delivered_at timestamptz, acknowledged_at timestamptz, acknowledged_by text NOT NULL DEFAULT '', end_reason text NOT NULL DEFAULT '', author_id uuid NOT NULL REFERENCES domain_accounts(id), expiry_notified boolean NOT NULL DEFAULT false,
    state text NOT NULL CHECK (state IN ('DRAFT','REVIEW','FINAL','SIGNED','SUPERSEDED','WITHDRAWN','QUARANTINED')), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(), UNIQUE (series_id,revision), CHECK (state='DRAFT' OR manifest_digest<>''));
CREATE UNIQUE INDEX reports_open ON reports (series_id) WHERE state IN ('DRAFT','REVIEW','FINAL');
CREATE UNIQUE INDEX reports_signed ON reports (series_id) WHERE state='SIGNED';
CREATE INDEX reports_mandate ON reports (mandate_id,id DESC);
CREATE INDEX reports_property ON reports (property_ref,kind) WHERE state='SIGNED';
CREATE TRIGGER reports_guard BEFORE UPDATE OR DELETE ON reports FOR EACH ROW EXECUTE FUNCTION domain_state_guard('DRAFT>REVIEW,DRAFT>WITHDRAWN,REVIEW>DRAFT,REVIEW>FINAL,FINAL>DRAFT,FINAL>SIGNED,SIGNED>SUPERSEDED,SIGNED>WITHDRAWN,SIGNED>QUARANTINED,QUARANTINED>SIGNED,QUARANTINED>WITHDRAWN');
-- +goose StatementBegin
CREATE FUNCTION report_bytes_fixed() RETURNS trigger LANGUAGE plpgsql AS $fn$
BEGIN
    IF OLD.state NOT IN ('DRAFT') AND NEW.state<>'DRAFT' AND (NEW.content,NEW.manifest,NEW.manifest_digest,NEW.body,NEW.signers,NEW.title,NEW.kind,NEW.valid_until) IS DISTINCT FROM (OLD.content,OLD.manifest,OLD.manifest_digest,OLD.body,OLD.signers,OLD.title,OLD.kind,OLD.valid_until) THEN RAISE EXCEPTION 'a frozen report never changes' USING ERRCODE='23514'; END IF;
    IF OLD.state='FINAL' AND NEW.state='DRAFT' AND EXISTS(SELECT FROM report_signatures WHERE report_id=OLD.id AND manifest_digest=OLD.manifest_digest) THEN RAISE EXCEPTION 'a signed manifest cannot reopen' USING ERRCODE='23514'; END IF;
    RETURN NEW;
END $fn$;
-- +goose StatementEnd
CREATE TRIGGER reports_bytes BEFORE UPDATE ON reports FOR EACH ROW EXECUTE FUNCTION report_bytes_fixed();
CREATE TABLE report_signatures (id uuid PRIMARY KEY, report_id uuid NOT NULL REFERENCES reports(id), account_id uuid NOT NULL REFERENCES domain_accounts(id), discipline text NOT NULL, kind text NOT NULL CHECK (kind IN ('PLATFORM_INTEGRITY','PROVIDER_VERIFIED','HANDWRITTEN_ATTESTED')), manifest_digest text NOT NULL, statement text NOT NULL, algorithm text NOT NULL, key_id text NOT NULL REFERENCES signing_keys(id), signature text NOT NULL, credential_id uuid, credential_version bigint NOT NULL DEFAULT 0, created_at timestamptz NOT NULL DEFAULT now(), UNIQUE (report_id,account_id,discipline));
CREATE TRIGGER report_signatures_fixed BEFORE UPDATE OR DELETE ON report_signatures FOR EACH ROW EXECUTE FUNCTION professional_history_fixed();
CREATE TABLE report_reviews (id uuid PRIMARY KEY, report_id uuid NOT NULL REFERENCES reports(id), side text NOT NULL CHECK (side IN ('REVIEWER','CLIENT')), author text NOT NULL, outcome text NOT NULL CHECK (outcome IN ('APPROVED','CHANGES','QUERY')), notes text NOT NULL, manifest_digest text NOT NULL, created_at timestamptz NOT NULL DEFAULT now());
CREATE INDEX report_reviews_report ON report_reviews (report_id,id);
CREATE TRIGGER report_reviews_fixed BEFORE UPDATE OR DELETE ON report_reviews FOR EACH ROW EXECUTE FUNCTION professional_history_fixed();
CREATE TABLE report_exports (id uuid PRIMARY KEY, report_id uuid NOT NULL REFERENCES reports(id), workspace_id uuid NOT NULL, kind text NOT NULL CHECK (kind IN ('ORIGINAL','REDACTED','ACCESSIBLE')), redactions text[] NOT NULL DEFAULT '{}', reason text NOT NULL, original_digest text NOT NULL, digest text NOT NULL, document text NOT NULL, created_by uuid NOT NULL, created_at timestamptz NOT NULL DEFAULT now());
CREATE TRIGGER report_exports_fixed BEFORE UPDATE OR DELETE ON report_exports FOR EACH ROW EXECUTE FUNCTION professional_history_fixed();
CREATE TABLE integrity_decisions (id uuid PRIMARY KEY, subject_type text NOT NULL CHECK (subject_type IN ('REPORT','EVIDENCE')), subject_id uuid NOT NULL, action text NOT NULL CHECK (action IN ('QUARANTINE','RESTORE')), reason text NOT NULL, authority text NOT NULL, decision_reference text NOT NULL, decision_version int NOT NULL, created_at timestamptz NOT NULL DEFAULT now(), UNIQUE (decision_reference,decision_version));
CREATE TRIGGER integrity_decisions_fixed BEFORE UPDATE OR DELETE ON integrity_decisions FOR EACH ROW EXECUTE FUNCTION professional_history_fixed();

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN IF EXISTS(SELECT FROM evidence_items) OR EXISTS(SELECT FROM reports) THEN RAISE EXCEPTION 'evidence or reports exist; recover forward instead'; END IF; END $$;
-- +goose StatementEnd
DROP TABLE integrity_decisions,report_exports,report_reviews,report_signatures,reports,signing_keys,media_holds,legal_holds,access_log,private_notes,room_questions,evidence_grants,evidence_versions,evidence_items;
DROP FUNCTION report_bytes_fixed();
