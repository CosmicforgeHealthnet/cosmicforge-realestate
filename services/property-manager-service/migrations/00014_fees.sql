-- +goose Up
-- PM-11 management fees (spec §15). PM owns the fee terms (the accepted
-- agreement version) and the obligation context; Payment owns money
-- movement, collection, allocation, refunds and statements of record. An
-- obligation exists once per agreement + billing period + charge type +
-- instance; its outcome comes only from Payment (unknown -> PENDING_READBACK).

CREATE TABLE fee_obligations (
    id                    uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    agreement_id          uuid        NOT NULL REFERENCES management_agreements(id),
    agreement_version_id  uuid        NOT NULL REFERENCES agreement_versions(id),
    source                text        NOT NULL CHECK (source IN ('OWNER','BUSINESS')),
    source_party_id       uuid        NOT NULL,
    manager_owner_type    text        NOT NULL CHECK (manager_owner_type IN ('ACCOUNT','FIRM')),
    manager_owner_id      uuid        NOT NULL,
    charge_type           text        NOT NULL CHECK (charge_type IN ('MANAGEMENT_FEE','PRORATION_CHARGE','PRORATION_CREDIT')),
    charge_instance       text        NOT NULL CHECK (length(charge_instance) BETWEEN 1 AND 80),
    period_start          date        NOT NULL,
    period_end            date        NOT NULL,
    currency              text        NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    amount_minor          bigint      NOT NULL CHECK (amount_minor >= 0),
    basis                 jsonb       NOT NULL,
    state                 text        NOT NULL DEFAULT 'DUE' CHECK (state IN ('DRAFT','DUE','COLLECTION_PENDING','PENDING_READBACK','VERIFIED','SETTLED','FAILED','DISPUTED','REVERSED','CANCELLED')),
    reason_code           text,
    payment_ref           text,
    idempotency_key       text        NOT NULL UNIQUE,
    attempts              integer     NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    next_attempt_at       timestamptz NOT NULL DEFAULT now(),
    version               bigint      NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at            timestamptz NOT NULL DEFAULT now(),
    updated_at            timestamptz NOT NULL DEFAULT now(),
    UNIQUE (agreement_id, period_start, charge_type, charge_instance),
    CHECK (period_end > period_start)
);
CREATE INDEX fee_obligations_owner_idx ON fee_obligations (manager_owner_type, manager_owner_id, period_start DESC);
CREATE INDEX fee_obligations_party_idx ON fee_obligations (source, source_party_id, period_start DESC);
CREATE INDEX fee_obligations_due_idx ON fee_obligations (next_attempt_at) WHERE state IN ('DUE','COLLECTION_PENDING','PENDING_READBACK');

CREATE TABLE fee_obligation_history (
    id             uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    obligation_id  uuid        NOT NULL REFERENCES fee_obligations(id),
    from_state     text,
    to_state       text        NOT NULL,
    reason_code    text,
    actor          text        NOT NULL,
    created_at     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX fee_obligation_history_idx ON fee_obligation_history (obligation_id, created_at);
CREATE TRIGGER fee_obligation_history_no_update BEFORE UPDATE OR DELETE ON fee_obligation_history FOR EACH ROW EXECUTE FUNCTION append_only_guard();

-- +goose StatementBegin
-- Amounts and terms of an obligation never change; only its state moves.
CREATE FUNCTION fee_obligations_guard() RETURNS trigger LANGUAGE plpgsql AS $fn$
BEGIN
    IF TG_OP='DELETE' THEN RAISE EXCEPTION 'fee obligations are retained' USING ERRCODE='23514'; END IF;
    IF NEW.amount_minor <> OLD.amount_minor OR NEW.currency <> OLD.currency OR NEW.basis IS DISTINCT FROM OLD.basis OR NEW.idempotency_key <> OLD.idempotency_key
        OR NEW.period_start <> OLD.period_start OR NEW.agreement_version_id <> OLD.agreement_version_id THEN
        RAISE EXCEPTION 'fee obligation terms are immutable' USING ERRCODE='23514';
    END IF;
    RETURN NEW;
END;
$fn$;
-- +goose StatementEnd
CREATE TRIGGER fee_obligations_guard BEFORE UPDATE OR DELETE ON fee_obligations FOR EACH ROW EXECUTE FUNCTION fee_obligations_guard();

-- +goose Down
DROP TRIGGER fee_obligations_guard ON fee_obligations;
DROP FUNCTION fee_obligations_guard();
DROP TRIGGER fee_obligation_history_no_update ON fee_obligation_history;
DROP TABLE fee_obligation_history;
DROP TABLE fee_obligations;
