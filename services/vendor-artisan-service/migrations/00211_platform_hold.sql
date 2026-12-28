-- +goose Up
-- Platform administration can suspend an account. held_status is what the
-- account returns to; only administration ends the hold.
ALTER TABLE domain_accounts
    ADD COLUMN held_status text,
    ADD CONSTRAINT domain_accounts_held CHECK (held_status IS NULL OR status <> 'ACTIVE');
CREATE TABLE account_platform_decisions (
    id          uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    account_id  uuid        NOT NULL REFERENCES domain_accounts(id),
    decision    text        NOT NULL CHECK (decision IN ('SUSPEND','REINSTATE','SIGN_OUT')),
    reason      text        NOT NULL CHECK (length(reason) BETWEEN 5 AND 1000),
    reference   text        NOT NULL UNIQUE CHECK (length(reference) BETWEEN 3 AND 200),
    decided_by  uuid        NOT NULL,
    decided_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX account_platform_decisions_account ON account_platform_decisions (account_id, id);
-- +goose StatementBegin
CREATE FUNCTION account_platform_decisions_fixed() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION 'platform decisions are append-only' USING ERRCODE='23514'; END $$;
-- +goose StatementEnd
CREATE TRIGGER account_platform_decisions_fixed BEFORE UPDATE OR DELETE OR TRUNCATE ON account_platform_decisions
    FOR EACH STATEMENT EXECUTE FUNCTION account_platform_decisions_fixed();

-- +goose Down
DROP TABLE account_platform_decisions;
DROP FUNCTION account_platform_decisions_fixed();
ALTER TABLE domain_accounts DROP CONSTRAINT domain_accounts_held, DROP COLUMN held_status;
