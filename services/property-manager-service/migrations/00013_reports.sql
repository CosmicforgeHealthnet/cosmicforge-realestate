-- +goose Up
-- PM-10 reports and performance (spec §14). A report is an immutable
-- snapshot of the manager's own records for one mandate and window, with the
-- mandate's source version and freshness at generation; rendered documents
-- live in Media (only the reference is kept). Owners comment and escalate
-- through their source service. Metrics always carry their denominator.

CREATE TABLE manager_reports (
    id                  uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    mandate_source      text        NOT NULL CHECK (mandate_source IN ('OWNER','BUSINESS')),
    mandate_id          uuid        NOT NULL,
    manager_owner_type  text        NOT NULL CHECK (manager_owner_type IN ('ACCOUNT','FIRM')),
    manager_owner_id    uuid        NOT NULL,
    property_id         uuid        NOT NULL,
    source_party_id     uuid,
    kind                text        NOT NULL CHECK (kind IN ('DAILY','WEEKLY','MONTHLY','INCIDENT','INSPECTION','MAINTENANCE','BOOKING','FINANCIAL','END_OF_ASSIGNMENT')),
    window_start        timestamptz NOT NULL,
    window_end          timestamptz NOT NULL,
    currency            text        CHECK (currency IS NULL OR currency ~ '^[A-Z]{3}$'),
    source_version      bigint      NOT NULL,
    freshness           text        NOT NULL CHECK (freshness IN ('FRESH','STALE','NOT_LIVE')),
    state               text        NOT NULL DEFAULT 'DRAFT' CHECK (state IN ('DRAFT','SUBMITTED','ACKNOWLEDGED','ESCALATED','WITHDRAWN')),
    summary             text        NOT NULL DEFAULT '' CHECK (length(summary) <= 4000),
    content             jsonb       NOT NULL,
    content_digest      text        CHECK (content_digest IS NULL OR content_digest ~ '^[0-9a-f]{64}$'),
    evidence_media      uuid[]      NOT NULL DEFAULT '{}',
    document_media_id   uuid,
    due_at              timestamptz,
    submitted_at        timestamptz,
    author_id           uuid        NOT NULL REFERENCES domain_accounts(id),
    version             bigint      NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    CHECK (window_end > window_start)
);
CREATE INDEX manager_reports_mandate_idx ON manager_reports (mandate_source, mandate_id, created_at DESC);
CREATE INDEX manager_reports_owner_idx ON manager_reports (manager_owner_type, manager_owner_id, created_at DESC);

-- +goose StatementBegin
-- A submitted report's content is a snapshot: it never changes.
CREATE FUNCTION manager_reports_snapshot() RETURNS trigger LANGUAGE plpgsql AS $fn$
BEGIN
    IF TG_OP='DELETE' THEN RAISE EXCEPTION 'manager_reports are retained' USING ERRCODE='23514'; END IF;
    IF OLD.state <> 'DRAFT' AND (NEW.content IS DISTINCT FROM OLD.content OR NEW.content_digest IS DISTINCT FROM OLD.content_digest
        OR NEW.window_start IS DISTINCT FROM OLD.window_start OR NEW.window_end IS DISTINCT FROM OLD.window_end OR NEW.summary IS DISTINCT FROM OLD.summary) THEN
        RAISE EXCEPTION 'a submitted report is immutable' USING ERRCODE='23514';
    END IF;
    RETURN NEW;
END;
$fn$;
-- +goose StatementEnd
CREATE TRIGGER manager_reports_snapshot BEFORE UPDATE OR DELETE ON manager_reports FOR EACH ROW EXECUTE FUNCTION manager_reports_snapshot();

-- Owner / organisation comments and escalations, relayed by the source.
CREATE TABLE report_comments (
    id            uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    report_id     uuid        NOT NULL REFERENCES manager_reports(id),
    author_party  text        NOT NULL CHECK (author_party IN ('OWNER','MANAGER')),
    author_domain text        NOT NULL,
    author_id     uuid        NOT NULL,
    kind          text        NOT NULL CHECK (kind IN ('COMMENT','ACKNOWLEDGEMENT','ESCALATION','REPLY')),
    body          text        NOT NULL CHECK (length(body) BETWEEN 1 AND 4000),
    created_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX report_comments_report_idx ON report_comments (report_id, created_at);
CREATE TRIGGER report_comments_no_update BEFORE UPDATE OR DELETE ON report_comments FOR EACH ROW EXECUTE FUNCTION append_only_guard();

-- +goose Down
DROP TRIGGER report_comments_no_update ON report_comments;
DROP TABLE report_comments;
DROP TRIGGER manager_reports_snapshot ON manager_reports;
DROP FUNCTION manager_reports_snapshot();
DROP TABLE manager_reports;
