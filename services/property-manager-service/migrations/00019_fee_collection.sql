-- +goose Up
-- PM-11 fee collection (spec §15, approved design 2026-11-28). The owner or
-- business that appointed the manager pays inside CosmicForge: the source
-- service locks the payment-service quote, collects and allocates; PM keeps
-- the obligation (amount from the accepted agreement version), the payer's
-- invoice view and the authoritative readback from payment-service. PM never
-- calls a payment provider and keeps no competing ledger.

ALTER TABLE fee_obligations DROP CONSTRAINT fee_obligations_state_check;
ALTER TABLE fee_obligations ADD CONSTRAINT fee_obligations_state_check CHECK (state IN
    ('DRAFT','AWAITING_APPROVAL','DUE','OVERDUE','COLLECTION_PENDING','PENDING_READBACK','VERIFIED','SETTLED','FAILED','DISPUTED','REVERSED','REFUNDED','CANCELLED'));
ALTER TABLE fee_obligations DROP CONSTRAINT fee_obligations_charge_type_check;
ALTER TABLE fee_obligations ADD CONSTRAINT fee_obligations_charge_type_check CHECK (charge_type IN
    ('MANAGEMENT_FEE','PRORATION_CHARGE','PRORATION_CREDIT','PERCENTAGE_FEE','ADDITIONAL_SERVICE'));
-- due_on: payment terms of the agreement (period start + terms).
ALTER TABLE fee_obligations ADD COLUMN due_on date;
UPDATE fee_obligations SET due_on = period_start + 7 WHERE due_on IS NULL;
ALTER TABLE fee_obligations ALTER COLUMN due_on SET NOT NULL;
-- collection: payment-service references read back (intent, quote,
-- allocation, line, net to the manager, platform commission, released).
ALTER TABLE fee_obligations ADD COLUMN collection jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(collection) = 'object');
ALTER TABLE fee_obligations ADD COLUMN reminders integer NOT NULL DEFAULT 0 CHECK (reminders >= 0);
ALTER TABLE fee_obligations ADD COLUMN last_reminded_at timestamptz;
ALTER TABLE fee_obligations ADD COLUMN description text CHECK (description IS NULL OR char_length(description) BETWEEN 3 AND 300);
CREATE INDEX fee_obligations_overdue_idx ON fee_obligations (due_on) WHERE state IN ('DUE','OVERDUE');

-- The manager's (or firm's) payment-service earnings wallet and the
-- verification-service attestation that backs it. No bank details: the
-- payout account reference is payment-service's, recorded through
-- verification-service.
CREATE TABLE fee_beneficiaries (
    id                     uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    owner_type             text        NOT NULL CHECK (owner_type IN ('ACCOUNT','FIRM')),
    owner_id               uuid        NOT NULL,
    role                   text        NOT NULL CHECK (role IN ('MANAGER','MANAGEMENT_COMPANY')),
    wallet_id              uuid        NOT NULL,
    financial_identity_id  uuid        NOT NULL,
    currency               text        NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    verification_id        uuid,
    payout_account_id      uuid,
    state                  text        NOT NULL CHECK (state IN ('REGISTERED','VERIFIED','PAYOUT_READY')),
    version                bigint      NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at             timestamptz NOT NULL DEFAULT now(),
    updated_at             timestamptz NOT NULL DEFAULT now(),
    UNIQUE (owner_type, owner_id, currency)
);

-- Payout requests: payment-service executes them after an admin approval;
-- PM records the request and reads the outcome back.
CREATE TABLE fee_payouts (
    id                 uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    beneficiary_id     uuid        NOT NULL REFERENCES fee_beneficiaries(id),
    obligation_id      uuid        NOT NULL REFERENCES fee_obligations(id),
    line_id            uuid        NOT NULL,
    amount_minor       bigint      NOT NULL CHECK (amount_minor > 0),
    currency           text        NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    requested_by       uuid        NOT NULL,
    approval_id        uuid,
    payout_ref         uuid,
    state              text        NOT NULL CHECK (state IN ('PENDING_APPROVAL','APPROVED','INITIATED','PENDING_READBACK','PAID','FAILED','REJECTED','REVERSED')),
    reason_code        text,
    version            bigint      NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),
    UNIQUE (line_id)
);
CREATE INDEX fee_payouts_beneficiary_idx ON fee_payouts (beneficiary_id, created_at DESC);
CREATE INDEX fee_payouts_open_idx ON fee_payouts (updated_at) WHERE state IN ('APPROVED','INITIATED','PENDING_READBACK');

-- +goose Down
DROP TABLE fee_payouts;
DROP TABLE fee_beneficiaries;
DROP INDEX fee_obligations_overdue_idx;
ALTER TABLE fee_obligations DROP COLUMN description, DROP COLUMN last_reminded_at, DROP COLUMN reminders, DROP COLUMN collection, DROP COLUMN due_on;
ALTER TABLE fee_obligations DROP CONSTRAINT fee_obligations_charge_type_check;
ALTER TABLE fee_obligations ADD CONSTRAINT fee_obligations_charge_type_check CHECK (charge_type IN ('MANAGEMENT_FEE','PRORATION_CHARGE','PRORATION_CREDIT'));
ALTER TABLE fee_obligations DROP CONSTRAINT fee_obligations_state_check;
ALTER TABLE fee_obligations ADD CONSTRAINT fee_obligations_state_check CHECK (state IN ('DRAFT','DUE','COLLECTION_PENDING','PENDING_READBACK','VERIFIED','SETTLED','FAILED','DISPUTED','REVERSED','CANCELLED'));
