-- +goose Up
-- A person who lost a sign-in contact or the second factor gets the account
-- back by proving who they are (ADR-0018). account_id is empty when nothing
-- matched: the applicant is never told. The lost contact is kept only as a
-- keyed digest, codes and tokens only as digests.
CREATE TABLE account_recoveries (
    id               uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    account_id       uuid        REFERENCES owner_accounts(account_id),
    lost_key         text        NOT NULL CHECK (lost_key ~ '^[0-9a-f]{64}$'),
    channel          text        NOT NULL CHECK (channel IN ('EMAIL','SMS')),
    address          text        NOT NULL CHECK (length(address) BETWEEN 3 AND 254),
    code_digest      text        NOT NULL,
    code_attempts    integer     NOT NULL DEFAULT 0 CHECK (code_attempts BETWEEN 0 AND 5),
    code_expires_at  timestamptz NOT NULL,
    token_hash       text        UNIQUE,
    cancel_hash      text        UNIQUE,
    claimed_name     text        CHECK (length(claimed_name) BETWEEN 2 AND 120),
    evidence         jsonb       NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(evidence)='object' AND length(evidence::text)<=1000),
    uploads          integer     NOT NULL DEFAULT 0 CHECK (uploads BETWEEN 0 AND 10),
    verification_id  uuid        UNIQUE,
    state            text        NOT NULL CHECK (state IN ('STARTED','PROVED','SUBMITTED','IN_REVIEW','WAITING','COMPLETED','REFUSED','CANCELLED','EXPIRED')),
    reason           text        CHECK (reason ~ '^[A-Z][A-Z0-9_]{1,63}$'),
    attempts         integer     NOT NULL DEFAULT 0,
    next_attempt_at  timestamptz,
    completes_at     timestamptz,
    created_at       timestamptz NOT NULL,
    updated_at       timestamptz NOT NULL,
    expires_at       timestamptz NOT NULL,
    closed_at        timestamptz,
    CONSTRAINT account_recoveries_proved CHECK (state IN ('STARTED','EXPIRED') OR token_hash IS NOT NULL),
    CONSTRAINT account_recoveries_decided CHECK (state NOT IN ('IN_REVIEW','WAITING','COMPLETED') OR account_id IS NOT NULL AND verification_id IS NOT NULL),
    CONSTRAINT account_recoveries_waited CHECK (state NOT IN ('WAITING','COMPLETED') OR completes_at IS NOT NULL),
    CONSTRAINT account_recoveries_closed CHECK ((state IN ('COMPLETED','REFUSED','CANCELLED','EXPIRED'))=(closed_at IS NOT NULL))
);
CREATE INDEX account_recoveries_address ON account_recoveries (address, created_at);
CREATE INDEX account_recoveries_lost ON account_recoveries (lost_key, created_at);
CREATE INDEX account_recoveries_account ON account_recoveries (account_id, created_at) WHERE account_id IS NOT NULL;
CREATE INDEX account_recoveries_due ON account_recoveries (next_attempt_at) WHERE next_attempt_at IS NOT NULL;
CREATE INDEX account_recoveries_expiry ON account_recoveries (expires_at) WHERE state IN ('STARTED','PROVED');

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT FROM account_recoveries WHERE verification_id IS NOT NULL) THEN
        RAISE EXCEPTION 'account recoveries are part of the security history';
    END IF;
END $$;
-- +goose StatementEnd
DROP TABLE account_recoveries;
