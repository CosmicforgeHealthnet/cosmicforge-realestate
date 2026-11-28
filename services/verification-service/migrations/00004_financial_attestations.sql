-- Financial attestations: verification-service tells payment-service that a
-- financial identity (and optionally a payout account reference) belongs to
-- a subject it has VERIFIED. One row per verification and financial
-- identity; when the verification expires or is superseded the attestation
-- is withdrawn at payment-service by the expiry worker.

-- +goose Up
CREATE TABLE financial_attestations (
    attestation_id         uuid PRIMARY KEY CHECK (substring(attestation_id::text,15,1)='7'),
    verification_id        uuid        NOT NULL REFERENCES verification_cases (verification_id),
    requested_by_service   text        NOT NULL,
    subject_domain         text        NOT NULL,
    subject_id             uuid        NOT NULL,
    financial_identity_id  uuid        NOT NULL,
    wallet_id              uuid,
    beneficiary_ref        text        CHECK (beneficiary_ref IS NULL OR char_length(beneficiary_ref) BETWEEN 1 AND 128),
    jurisdiction           text        CHECK (jurisdiction IS NULL OR jurisdiction ~ '^[A-Z]{2}$'),
    payout_account_id      uuid,
    state                  text        NOT NULL CHECK (state IN ('ATTESTED','WITHDRAWAL_PENDING','WITHDRAWN')),
    expires_at             timestamptz NOT NULL,
    created_at             timestamptz NOT NULL,
    updated_at             timestamptz NOT NULL,
    CONSTRAINT financial_attestations_payout_pair CHECK ((beneficiary_ref IS NULL) = (jurisdiction IS NULL) AND (beneficiary_ref IS NULL OR wallet_id IS NOT NULL)),
    CONSTRAINT financial_attestations_uniq UNIQUE (verification_id, financial_identity_id)
);
CREATE INDEX financial_attestations_pending_idx ON financial_attestations (updated_at) WHERE state = 'WITHDRAWAL_PENDING';

-- +goose Down
DROP TABLE IF EXISTS financial_attestations;
