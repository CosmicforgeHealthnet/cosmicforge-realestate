-- +goose Up
-- The connection to CosmicForge Centralized Admin. It is switched off unless
-- an operator enrols this product; the tables stay empty until then.
CREATE TABLE central_staff (
    account_id uuid PRIMARY KEY REFERENCES domain_accounts(id),
    staff_ref  text        NOT NULL UNIQUE CHECK (staff_ref ~ '^[A-Za-z0-9][A-Za-z0-9._:@-]{0,127}$'),
    linked_by  uuid        NOT NULL REFERENCES domain_accounts(id),
    linked_at  timestamptz NOT NULL DEFAULT now(),
    CHECK (linked_by <> account_id)
);
CREATE TABLE central_nonces (
    kind       text        NOT NULL CHECK (kind IN ('REQUEST','DELEGATION')),
    nonce      text        NOT NULL CHECK (length(nonce) BETWEEN 1 AND 128),
    expires_at timestamptz NOT NULL,
    PRIMARY KEY (kind, nonce)
);
CREATE INDEX central_nonces_expiry ON central_nonces (expires_at);
CREATE TABLE central_operations (
    id              uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    command_id      uuid        NOT NULL,
    idempotency_key text        NOT NULL UNIQUE CHECK (length(idempotency_key) BETWEEN 16 AND 128),
    capability      text        NOT NULL,
    target_id       text        NOT NULL,
    digest          text        NOT NULL CHECK (digest ~ '^sha256:[a-f0-9]{64}$'),
    staff_ref       text        NOT NULL,
    account_id      uuid        REFERENCES domain_accounts(id),
    reason_code     text        NOT NULL,
    case_reference  text,
    state           text        NOT NULL CHECK (state IN ('RECEIVED','SUCCEEDED','FAILED','REJECTED')),
    outcome         text        CHECK (length(outcome) <= 100),
    attempted_at    timestamptz,
    version         bigint      NOT NULL DEFAULT 1,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    CHECK (state='RECEIVED' OR outcome IS NOT NULL),
    CHECK (state='REJECTED' OR account_id IS NOT NULL)
);
CREATE TRIGGER central_operations_guard BEFORE UPDATE OR DELETE ON central_operations FOR EACH ROW
    EXECUTE FUNCTION domain_state_guard('RECEIVED>SUCCEEDED,RECEIVED>FAILED');
CREATE TABLE central_events (
    dataset_id    text        NOT NULL,
    partition_key text        NOT NULL,
    sequence      bigint      NOT NULL CHECK (sequence > 0),
    metric_id     text        NOT NULL,
    hour          timestamptz NOT NULL,
    observed      boolean     NOT NULL,
    event         jsonb       NOT NULL CHECK (jsonb_typeof(event)='object'),
    PRIMARY KEY (dataset_id, partition_key, sequence),
    UNIQUE (metric_id, partition_key, hour)
);
CREATE TABLE central_acknowledgements (
    dataset_id    text        NOT NULL,
    partition_key text        NOT NULL,
    sequence      bigint      NOT NULL CHECK (sequence > 0),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (dataset_id, partition_key)
);

-- +goose Down
DROP TABLE central_acknowledgements, central_events, central_operations, central_nonces, central_staff;
