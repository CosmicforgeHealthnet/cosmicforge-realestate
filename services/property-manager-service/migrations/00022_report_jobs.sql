-- +goose Up
-- S14-02: rendered report documents (Media references only, never bytes)
-- and the periodic report schedule's runs.
CREATE TABLE report_documents (
    report_id       uuid        PRIMARY KEY REFERENCES manager_reports(id),
    content_digest  text        NOT NULL,
    state           text        NOT NULL DEFAULT 'PENDING' CHECK (state IN ('PENDING','UPLOADED','READY','FAILED')),
    media_id        uuid,
    attempts        integer     NOT NULL DEFAULT 0,
    last_error      text,
    next_attempt_at timestamptz NOT NULL DEFAULT now(),
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    CHECK (state IN ('PENDING','FAILED') OR media_id IS NOT NULL)
);
CREATE INDEX report_documents_due ON report_documents (next_attempt_at) WHERE state IN ('PENDING','UPLOADED');

CREATE TABLE report_schedule_runs (
    mandate_source  text        NOT NULL CHECK (mandate_source IN ('OWNER','BUSINESS')),
    mandate_id      uuid        NOT NULL,
    kind            text        NOT NULL CHECK (kind IN ('WEEKLY','MONTHLY','QUARTERLY')),
    window_start    timestamptz NOT NULL,
    report_id       uuid        NOT NULL REFERENCES manager_reports(id),
    created_at      timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (mandate_source, mandate_id, kind, window_start)
);

ALTER TABLE manager_reports DROP CONSTRAINT manager_reports_kind_check;
ALTER TABLE manager_reports ADD CONSTRAINT manager_reports_kind_check CHECK (kind IN ('DAILY','WEEKLY','MONTHLY','QUARTERLY','INCIDENT','INSPECTION','MAINTENANCE','BOOKING','FINANCIAL','END_OF_ASSIGNMENT','HOSPITALITY'));

-- +goose Down
ALTER TABLE manager_reports DROP CONSTRAINT manager_reports_kind_check;
ALTER TABLE manager_reports ADD CONSTRAINT manager_reports_kind_check CHECK (kind IN ('DAILY','WEEKLY','MONTHLY','INCIDENT','INSPECTION','MAINTENANCE','BOOKING','FINANCIAL','END_OF_ASSIGNMENT','HOSPITALITY'));
DROP TABLE report_schedule_runs;
DROP TABLE report_documents;
