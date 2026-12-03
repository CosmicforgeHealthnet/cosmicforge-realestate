-- +goose Up
-- Cases property-manager-service raises in admin-service (complaints about
-- a manager and their appeals, fee disputes, payout approvals, ratings to
-- moderate). Written in the transaction of the change that raises them and
-- delivered by the worker (idempotent per kind and reference at Admin).
CREATE TABLE admin_case_requests (
    id                  uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    kind                text        NOT NULL CHECK (kind IN ('MANAGER_COMPLAINT','FEE_DISPUTE','PAYOUT_APPROVAL','MODERATION','APPEAL')),
    reference           text        NOT NULL CHECK (char_length(reference) BETWEEN 3 AND 200),
    parent_kind         text,
    title               text        NOT NULL CHECK (char_length(title) BETWEEN 3 AND 200),
    summary             text        NOT NULL DEFAULT '' CHECK (char_length(summary) <= 4000),
    subject_account_id  uuid,
    amount_minor        bigint      CHECK (amount_minor IS NULL OR amount_minor > 0),
    currency            text        CHECK (currency IS NULL OR currency ~ '^[A-Z]{3}$'),
    attributes          jsonb       NOT NULL DEFAULT '{}'::jsonb,
    state               text        NOT NULL DEFAULT 'PENDING' CHECK (state IN ('PENDING','DELIVERED','FAILED')),
    admin_case_id       uuid,
    last_error          text,
    attempts            integer     NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    next_attempt_at     timestamptz NOT NULL DEFAULT now(),
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    UNIQUE (kind, reference),
    CHECK ((kind = 'APPEAL') = (parent_kind IS NOT NULL))
);
CREATE INDEX admin_case_requests_due_idx ON admin_case_requests (next_attempt_at) WHERE state = 'PENDING';

-- +goose Down
DROP TABLE admin_case_requests;
