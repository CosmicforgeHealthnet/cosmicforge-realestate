-- +goose Up
-- PM-05 delegated commands and source approval requests (spec §§8, 22).
-- The property source (Individual Owner or Business) is the authority for
-- every delegated action: PM checks its own side (account, firm staff
-- effective scope, mandate projection and capability) and sends a signed,
-- digest-bound command; the source re-authorizes in its own transaction and
-- commits or rejects. An outcome that is not known (timeout, outage) is never
-- assumed: the command waits in UNKNOWN_PENDING_READBACK until the source is
-- read back by command id.

-- Approval requests are created and decided at the source; PM keeps the
-- reference and the digest of the exact action they cover.
CREATE TABLE source_approval_refs (
    id                    uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    actor_account_id      uuid        NOT NULL REFERENCES domain_accounts(id),
    manager_account_id    uuid        NOT NULL,
    mandate_source        text        NOT NULL CHECK (mandate_source IN ('OWNER','BUSINESS')),
    mandate_id            uuid        NOT NULL,
    source_assignment_id  uuid        NOT NULL,
    organisation_id       uuid,
    property_id           uuid        NOT NULL,
    action                text        NOT NULL,
    payload               jsonb       NOT NULL,
    digest                text        NOT NULL CHECK (digest ~ '^[0-9a-f]{64}$'),
    amount_minor          bigint      CHECK (amount_minor IS NULL OR amount_minor >= 0),
    currency              text        CHECK (currency IS NULL OR currency ~ '^[A-Z]{3}$'),
    summary               text        NOT NULL CHECK (length(summary) BETWEEN 3 AND 500),
    state                 text        NOT NULL CHECK (state IN ('REQUESTED','PENDING','APPROVED','REJECTED','EXPIRED','UNKNOWN_PENDING_READBACK')),
    source_state_at       timestamptz,
    created_at            timestamptz NOT NULL DEFAULT now(),
    updated_at            timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX source_approval_refs_actor_idx ON source_approval_refs (actor_account_id, created_at DESC);

CREATE TABLE delegated_commands (
    id                    uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    command_key           text        NOT NULL CHECK (length(command_key) BETWEEN 1 AND 128),
    actor_account_id      uuid        NOT NULL REFERENCES domain_accounts(id),
    manager_account_id    uuid        NOT NULL,
    firm_id               uuid        REFERENCES manager_firms(id),
    membership_version    bigint,
    mandate_source        text        NOT NULL CHECK (mandate_source IN ('OWNER','BUSINESS')),
    mandate_id            uuid        NOT NULL,
    source_assignment_id  uuid        NOT NULL,
    organisation_id       uuid,
    property_id           uuid        NOT NULL,
    permission_version    bigint,
    action                text        NOT NULL,
    source_capability     text        NOT NULL,
    payload               jsonb       NOT NULL,
    digest                text        NOT NULL CHECK (digest ~ '^[0-9a-f]{64}$'),
    approval_request_id   uuid        REFERENCES source_approval_refs(id),
    state                 text        NOT NULL DEFAULT 'RECEIVED' CHECK (state IN ('RECEIVED','SENT','COMMITTED','DENIED','CONFLICT','UNKNOWN_PENDING_READBACK')),
    reason_code           text,
    message               text,
    result                jsonb,
    attempts              integer     NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    next_readback_at      timestamptz,
    created_at            timestamptz NOT NULL DEFAULT now(),
    updated_at            timestamptz NOT NULL DEFAULT now(),
    settled_at            timestamptz,
    UNIQUE (actor_account_id, command_key)
);
CREATE INDEX delegated_commands_actor_idx ON delegated_commands (actor_account_id, created_at DESC);
CREATE INDEX delegated_commands_readback_idx ON delegated_commands (next_readback_at) WHERE state IN ('SENT','UNKNOWN_PENDING_READBACK');

CREATE TABLE command_attempts (
    id           uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    command_id   uuid        NOT NULL REFERENCES delegated_commands(id),
    kind         text        NOT NULL CHECK (kind IN ('SEND','READBACK')),
    outcome      text        NOT NULL,
    code         text,
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX command_attempts_command_idx ON command_attempts (command_id, created_at);
CREATE TRIGGER command_attempts_no_update BEFORE UPDATE OR DELETE ON command_attempts FOR EACH ROW EXECUTE FUNCTION append_only_guard();

-- +goose Down
DROP TRIGGER command_attempts_no_update ON command_attempts;
DROP TABLE command_attempts;
DROP TABLE delegated_commands;
DROP TABLE source_approval_refs;
