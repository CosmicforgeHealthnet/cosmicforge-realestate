-- +goose Up
-- Follow-up work this service owes property-manager-service for a manager
-- agreement, retried by the worker until done:
--   AMENDMENT: once both parties accepted an amendment, apply it to the
--     owner's canonical assignment (term) and report it effective;
--   TERMINATION: after the owner revoked the assignments (access ends at
--     once, in this service), record the termination at PM.
CREATE TABLE manager_agreement_tasks (
    id               uuid PRIMARY KEY,
    pm_agreement_id  uuid        NOT NULL,
    kind             text        NOT NULL CHECK (kind IN ('AMENDMENT','TERMINATION')),
    pm_amendment_id  uuid,
    reason           text,
    owner_account_id uuid        NOT NULL,
    state            text        NOT NULL DEFAULT 'OPEN' CHECK (state IN ('OPEN','DONE')),
    outcome          text,
    attempts         integer     NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    next_attempt_at  timestamptz NOT NULL,
    last_error       text,
    created_at       timestamptz NOT NULL,
    done_at          timestamptz,
    CHECK ((kind = 'AMENDMENT') = (pm_amendment_id IS NOT NULL))
);
CREATE UNIQUE INDEX manager_agreement_tasks_amendment_uniq ON manager_agreement_tasks (pm_amendment_id) WHERE kind = 'AMENDMENT';
CREATE UNIQUE INDEX manager_agreement_tasks_termination_uniq ON manager_agreement_tasks (pm_agreement_id) WHERE kind = 'TERMINATION';
CREATE INDEX manager_agreement_tasks_due_idx ON manager_agreement_tasks (next_attempt_at) WHERE state = 'OPEN';

-- +goose Down
DROP TABLE manager_agreement_tasks;
