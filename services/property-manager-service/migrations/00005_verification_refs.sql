-- +goose Up
-- PM-01 verification references (spec §4, §18). verification-service owns
-- the case, its evidence and its decision; this table keeps only a typed
-- reference to the case, the last status read back and its expiry.
CREATE TABLE verification_refs (
    id                 uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    account_id         uuid        NOT NULL REFERENCES domain_accounts(id),
    verification_type  text        NOT NULL CHECK (verification_type IN ('IDENTITY','PROFESSIONAL_CREDENTIAL','INSURANCE_COVER')),
    reference          text        NOT NULL DEFAULT '' CHECK (reference = '' OR reference ~ '^(licence|insurance):[A-Z][A-Z0-9_]{1,63}$'),
    verification_id    uuid        NOT NULL UNIQUE,
    status             text        NOT NULL CHECK (status IN ('DRAFT','SUBMITTED','PROCESSING','MANUAL_REVIEW','VERIFIED','REJECTED','EXPIRED')),
    reason_code        text,
    decided_at         timestamptz,
    expires_at         timestamptz,
    last_synced_at     timestamptz NOT NULL DEFAULT now(),
    version            bigint      NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX verification_refs_account_idx ON verification_refs (account_id, verification_type, created_at DESC);
-- At most one open case per account, type and reference (mirrors the
-- verification-service open-case rule).
CREATE UNIQUE INDEX verification_refs_open_uniq ON verification_refs (account_id, verification_type, reference)
    WHERE status IN ('DRAFT','SUBMITTED','PROCESSING','MANUAL_REVIEW');
CREATE INDEX verification_refs_sync_idx ON verification_refs (last_synced_at)
    WHERE status IN ('SUBMITTED','PROCESSING','MANUAL_REVIEW','VERIFIED');

-- +goose Down
DROP TABLE verification_refs;
