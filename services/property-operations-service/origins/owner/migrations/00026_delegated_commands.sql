-- +goose Up
-- PM-05: typed delegated commands from property-manager-service and the
-- approval requests owners decide (property-manager spec §§8, 14, 22).
-- This service stays the authority: every command is re-authorized against
-- the live assignment, its current permission version and the owner's
-- policy in the same transaction that applies it. One receipt per command
-- id makes a resend safe and lets property-manager-service read the outcome
-- back after a timeout.
CREATE TABLE delegated_command_receipts (
    command_id        uuid PRIMARY KEY,
    assignment_id     uuid        NOT NULL REFERENCES manager_assignments (id),
    property_id       uuid        NOT NULL REFERENCES properties (id),
    manager_ref_id    uuid        NOT NULL,
    performed_by      uuid,
    action            text        NOT NULL,
    capability        text        NOT NULL,
    digest            text        NOT NULL CHECK (digest ~ '^[0-9a-f]{64}$'),
    approval_id       uuid,
    state             text        NOT NULL CHECK (state IN ('COMMITTED','DENIED','CONFLICT')),
    reason_code       text,
    message           text,
    result            jsonb,
    created_at        timestamptz NOT NULL
);
CREATE INDEX delegated_command_receipts_assignment_idx ON delegated_command_receipts (assignment_id, created_at DESC);

-- An approval request covers one exact action (digest, amount); only the
-- owner side decides it, and a command can cite it once it is APPROVED.
CREATE TABLE manager_approval_requests (
    id                uuid PRIMARY KEY,
    assignment_id     uuid        NOT NULL REFERENCES manager_assignments (id),
    property_id       uuid        NOT NULL REFERENCES properties (id),
    manager_ref_id    uuid        NOT NULL,
    performed_by      uuid,
    action            text        NOT NULL,
    payload           jsonb       NOT NULL,
    digest            text        NOT NULL CHECK (digest ~ '^[0-9a-f]{64}$'),
    amount_minor      bigint      CHECK (amount_minor IS NULL OR amount_minor >= 0),
    currency          text        CHECK (currency IS NULL OR currency ~ '^[A-Z]{3}$'),
    summary           text        NOT NULL,
    state             text        NOT NULL DEFAULT 'PENDING' CHECK (state IN ('PENDING','APPROVED','REJECTED','EXPIRED','USED')),
    decided_by        uuid,
    decided_at        timestamptz,
    decision_note     text,
    expires_at        timestamptz NOT NULL,
    created_at        timestamptz NOT NULL,
    version           bigint      NOT NULL DEFAULT 1
);
CREATE INDEX manager_approval_requests_property_idx ON manager_approval_requests (property_id, created_at DESC);
CREATE INDEX manager_approval_requests_pending_idx ON manager_approval_requests (expires_at) WHERE state = 'PENDING';

-- +goose Down
DROP TABLE manager_approval_requests;
DROP TABLE delegated_command_receipts;
