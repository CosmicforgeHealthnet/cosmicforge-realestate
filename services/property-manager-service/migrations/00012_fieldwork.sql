-- +goose Up
-- PM-06 fieldwork (spec §§9, 11, 16): the PM workspace owns field tasks,
-- inspections and their evidence references; the source owns the property,
-- the mandate and every authoritative decision; Media owns evidence bytes.
-- Mandate projections record when PM last verified them live at the source,
-- so stale state never drives a mutation.

ALTER TABLE mandates ADD COLUMN last_verified_at timestamptz;
ALTER TABLE owner_mandates ADD COLUMN last_verified_at timestamptz;

-- Versioned inspection checklists (a published version is immutable).
CREATE TABLE inspection_templates (
    id                 uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    owner_type         text        NOT NULL CHECK (owner_type IN ('ACCOUNT','FIRM')),
    owner_id           uuid        NOT NULL,
    key                text        NOT NULL CHECK (key ~ '^[A-Z][A-Z0-9_]{2,63}$'),
    name               text        NOT NULL CHECK (length(name) BETWEEN 3 AND 120),
    kind               text        NOT NULL CHECK (kind IN ('ROUTINE','MOVE_IN','MOVE_OUT','COMMON_AREA','UTILITY','SAFETY','CLEANING','SECURITY','CONDITION')),
    created_by         uuid        NOT NULL REFERENCES domain_accounts(id),
    created_at         timestamptz NOT NULL DEFAULT now(),
    UNIQUE (owner_type, owner_id, key)
);

CREATE TABLE checklist_versions (
    id            uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    template_id   uuid        NOT NULL REFERENCES inspection_templates(id),
    number        integer     NOT NULL CHECK (number > 0),
    items         jsonb       NOT NULL,
    created_by    uuid        NOT NULL REFERENCES domain_accounts(id),
    created_at    timestamptz NOT NULL DEFAULT now(),
    UNIQUE (template_id, number)
);
CREATE TRIGGER checklist_versions_no_update BEFORE UPDATE OR DELETE ON checklist_versions FOR EACH ROW EXECUTE FUNCTION append_only_guard();

-- Field tasks on a mandate.
CREATE TABLE field_tasks (
    id                  uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    mandate_source      text        NOT NULL CHECK (mandate_source IN ('OWNER','BUSINESS')),
    mandate_id          uuid        NOT NULL,
    manager_owner_type  text        NOT NULL CHECK (manager_owner_type IN ('ACCOUNT','FIRM')),
    manager_owner_id    uuid        NOT NULL,
    property_id         uuid        NOT NULL,
    unit_id             uuid,
    kind                text        NOT NULL CHECK (kind IN ('INSPECTION','METER_READING','CLEANING_CHECK','SECURITY_CHECK','WASTE_CHECK','VIEWING_OPENING','PROVIDER_ACCESS','KEY_HANDOVER','MAINTENANCE_FOLLOW_UP','GENERAL')),
    capability          text        NOT NULL,
    title               text        NOT NULL CHECK (length(title) BETWEEN 3 AND 200),
    description         text        NOT NULL DEFAULT '' CHECK (length(description) <= 4000),
    priority            text        NOT NULL DEFAULT 'NORMAL' CHECK (priority IN ('LOW','NORMAL','HIGH','URGENT')),
    state               text        NOT NULL DEFAULT 'PLANNED' CHECK (state IN ('PLANNED','ASSIGNED','IN_PROGRESS','EVIDENCE_SUBMITTED','REVIEW','COMPLETED','REWORK','CANCELLED','BLOCKED')),
    assignee_id         uuid        REFERENCES domain_accounts(id),
    reviewer_id         uuid        REFERENCES domain_accounts(id),
    scheduled_start     timestamptz,
    duration_minutes    integer     CHECK (duration_minutes IS NULL OR duration_minutes BETWEEN 5 AND 1440),
    timezone            text        NOT NULL DEFAULT 'Africa/Lagos' CHECK (length(timezone) BETWEEN 3 AND 64),
    due_at              timestamptz,
    started_at          timestamptz,
    completed_at        timestamptz,
    template_version_id uuid        REFERENCES checklist_versions(id),
    source_ref          jsonb,
    blocked_reason      text,
    created_by          uuid        NOT NULL REFERENCES domain_accounts(id),
    version             bigint      NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX field_tasks_mandate_idx ON field_tasks (mandate_source, mandate_id, created_at DESC);
CREATE INDEX field_tasks_owner_idx ON field_tasks (manager_owner_type, manager_owner_id, state, scheduled_start);
CREATE INDEX field_tasks_assignee_idx ON field_tasks (assignee_id, state, scheduled_start) WHERE assignee_id IS NOT NULL;

CREATE TABLE field_task_history (
    id            uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    task_id       uuid        NOT NULL REFERENCES field_tasks(id),
    from_state    text,
    to_state      text        NOT NULL,
    reason        text,
    actor_id      uuid,
    source        text        NOT NULL DEFAULT 'ONLINE' CHECK (source IN ('ONLINE','OFFLINE_SYNC','SYSTEM')),
    created_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX field_task_history_task_idx ON field_task_history (task_id, created_at);
CREATE TRIGGER field_task_history_no_update BEFORE UPDATE OR DELETE ON field_task_history FOR EACH ROW EXECUTE FUNCTION append_only_guard();

-- Evidence references (bytes stay in Media); rework keeps prior evidence.
CREATE TABLE task_evidence (
    id              uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    task_id         uuid        NOT NULL REFERENCES field_tasks(id),
    media_id        uuid        NOT NULL,
    kind            text        NOT NULL CHECK (kind IN ('PHOTO','VIDEO','DOCUMENT','READING')),
    captured_at     timestamptz NOT NULL,
    note            text        CHECK (note IS NULL OR length(note) <= 500),
    submitted_by    uuid        NOT NULL REFERENCES domain_accounts(id),
    created_at      timestamptz NOT NULL DEFAULT now(),
    UNIQUE (task_id, media_id)
);
CREATE TRIGGER task_evidence_no_update BEFORE UPDATE OR DELETE ON task_evidence FOR EACH ROW EXECUTE FUNCTION append_only_guard();

-- Inspections: one per inspection task, on a checklist version.
CREATE TABLE inspections (
    id                    uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    task_id               uuid        NOT NULL UNIQUE REFERENCES field_tasks(id),
    checklist_version_id  uuid        NOT NULL REFERENCES checklist_versions(id),
    inspector_id          uuid        NOT NULL REFERENCES domain_accounts(id),
    started_at            timestamptz NOT NULL,
    finished_at           timestamptz,
    location_consented    boolean     NOT NULL DEFAULT false,
    latitude              numeric(9,6),
    longitude             numeric(9,6),
    overall_severity      text        CHECK (overall_severity IS NULL OR overall_severity IN ('NONE','LOW','MEDIUM','HIGH','CRITICAL')),
    created_at            timestamptz NOT NULL DEFAULT now(),
    CHECK ((latitude IS NULL AND longitude IS NULL) OR (location_consented AND latitude BETWEEN -90 AND 90 AND longitude BETWEEN -180 AND 180))
);

CREATE TABLE checklist_responses (
    id               uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    inspection_id    uuid        NOT NULL REFERENCES inspections(id),
    item_key         text        NOT NULL,
    result           text        NOT NULL CHECK (result IN ('PASS','FAIL','NOT_APPLICABLE','OBSERVATION')),
    severity         text        NOT NULL DEFAULT 'NONE' CHECK (severity IN ('NONE','LOW','MEDIUM','HIGH','CRITICAL')),
    value            text        CHECK (value IS NULL OR length(value) <= 200),
    note             text        CHECK (note IS NULL OR length(note) <= 1000),
    evidence_media   uuid[]      NOT NULL DEFAULT '{}',
    recorded_at      timestamptz NOT NULL,
    recorded_by      uuid        NOT NULL REFERENCES domain_accounts(id),
    UNIQUE (inspection_id, item_key)
);

-- Offline: one receipt per client operation id; stale or unauthorised
-- operations become reconciliation tasks instead of being applied.
CREATE TABLE offline_operation_receipts (
    id                uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    actor_id          uuid        NOT NULL REFERENCES domain_accounts(id),
    client_op_id      text        NOT NULL CHECK (length(client_op_id) BETWEEN 8 AND 128),
    device_id         text        CHECK (device_id IS NULL OR length(device_id) <= 128),
    op                text        NOT NULL,
    task_id           uuid,
    expected_version  bigint,
    recorded_at       timestamptz NOT NULL,
    outcome           text        NOT NULL CHECK (outcome IN ('APPLIED','RECONCILIATION_REQUIRED','REJECTED')),
    reason_code       text,
    result            jsonb,
    created_at        timestamptz NOT NULL DEFAULT now(),
    UNIQUE (actor_id, client_op_id)
);

CREATE TABLE reconciliation_tasks (
    id              uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    receipt_id      uuid        NOT NULL UNIQUE REFERENCES offline_operation_receipts(id),
    actor_id        uuid        NOT NULL REFERENCES domain_accounts(id),
    task_id         uuid        REFERENCES field_tasks(id),
    reason_code     text        NOT NULL,
    payload         jsonb       NOT NULL,
    state           text        NOT NULL DEFAULT 'OPEN' CHECK (state IN ('OPEN','RESOLVED','DISCARDED')),
    resolution      text,
    resolved_by     uuid        REFERENCES domain_accounts(id),
    resolved_at     timestamptz,
    created_at      timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX reconciliation_tasks_actor_idx ON reconciliation_tasks (actor_id, state, created_at DESC);

-- +goose Down
DROP TABLE reconciliation_tasks;
DROP TABLE offline_operation_receipts;
DROP TABLE checklist_responses;
DROP TABLE inspections;
DROP TRIGGER task_evidence_no_update ON task_evidence;
DROP TABLE task_evidence;
DROP TRIGGER field_task_history_no_update ON field_task_history;
DROP TABLE field_task_history;
DROP TABLE field_tasks;
DROP TRIGGER checklist_versions_no_update ON checklist_versions;
DROP TABLE checklist_versions;
DROP TABLE inspection_templates;
ALTER TABLE owner_mandates DROP COLUMN last_verified_at;
ALTER TABLE mandates DROP COLUMN last_verified_at;
