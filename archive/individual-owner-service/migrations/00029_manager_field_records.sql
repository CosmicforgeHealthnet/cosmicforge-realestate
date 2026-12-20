-- +goose Up
-- PM-08 (S11-04, S12-01, S12-02): maintenance change orders, a manager's
-- quote recommendation, and property observations (land and commercial
-- inspections, issue reports, approved fit-out requests). Observations are
-- reports, never title, boundary or lease findings.
CREATE TABLE maintenance_change_orders (
    id                uuid PRIMARY KEY,
    request_id        uuid        NOT NULL REFERENCES maintenance_requests (id),
    job_id            uuid        NOT NULL REFERENCES maintenance_jobs (id),
    amount_minor      bigint      NOT NULL CHECK (amount_minor > 0),
    currency          char(3)     NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    reason            text        NOT NULL CHECK (char_length(reason) BETWEEN 3 AND 1000),
    evidence_media_ids uuid[]     NOT NULL DEFAULT '{}',
    status            text        NOT NULL CHECK (status IN ('PROPOSED','APPROVED','REJECTED')),
    proposed_via      text        NOT NULL CHECK (proposed_via IN ('OWNER','CO_OWNER','MANAGER')),
    proposer_ref      uuid        NOT NULL,
    assignment_id     uuid        REFERENCES manager_assignments (id),
    decided_via       text        CHECK (decided_via IN ('OWNER','CO_OWNER','MANAGER')),
    decided_by        uuid,
    decided_at        timestamptz,
    limit_minor       bigint,
    version           bigint      NOT NULL DEFAULT 1,
    created_at        timestamptz NOT NULL,
    updated_at        timestamptz NOT NULL,
    CHECK ((status = 'PROPOSED') = (decided_at IS NULL))
);
CREATE INDEX maintenance_change_orders_request ON maintenance_change_orders (request_id, created_at);

ALTER TABLE maintenance_requests ADD COLUMN manager_recommendation jsonb;

CREATE TABLE property_observations (
    id                 uuid PRIMARY KEY,
    property_id        uuid        NOT NULL REFERENCES properties (id),
    unit_id            uuid,
    kind               text        NOT NULL CHECK (kind IN ('LAND_INSPECTION','LAND_ISSUE','COMMERCIAL_INSPECTION','FIT_OUT_REQUEST')),
    category           text        NOT NULL CHECK (category ~ '^[A-Z][A-Z0-9_]{1,39}$'),
    summary            text        NOT NULL CHECK (char_length(summary) BETWEEN 3 AND 4000),
    details            jsonb       NOT NULL DEFAULT '{}',
    evidence_media_ids uuid[]      NOT NULL DEFAULT '{}',
    reported_via       text        NOT NULL CHECK (reported_via IN ('OWNER','CO_OWNER','MANAGER')),
    reporter_ref       uuid        NOT NULL,
    assignment_id      uuid        REFERENCES manager_assignments (id),
    status             text        NOT NULL CHECK (status IN ('OPEN','ACKNOWLEDGED','CLOSED','APPROVED')),
    version            bigint      NOT NULL DEFAULT 1,
    created_at         timestamptz NOT NULL,
    updated_at         timestamptz NOT NULL
);
CREATE INDEX property_observations_property ON property_observations (property_id, created_at DESC);

-- +goose Down
DROP TABLE property_observations;
ALTER TABLE maintenance_requests DROP COLUMN manager_recommendation;
DROP TABLE maintenance_change_orders;
