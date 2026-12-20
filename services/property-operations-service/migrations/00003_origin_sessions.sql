-- +goose Up
ALTER TABLE property_operations.sessions
    ADD COLUMN source_origin text CHECK (source_origin IN ('OWNER','BUSINESS')),
    ADD COLUMN source_account_id uuid,
    ADD COLUMN source_session_id uuid,
    ADD COLUMN source_workspace_id uuid,
    ADD COLUMN revoke_reason text,
    ADD CONSTRAINT po_session_source CHECK (
        (source_origin IS NULL AND source_account_id IS NULL AND source_session_id IS NULL AND source_workspace_id IS NULL)
        OR (source_origin IS NOT NULL AND source_account_id IS NOT NULL AND source_session_id IS NOT NULL
            AND (source_origin='BUSINESS' OR source_workspace_id IS NULL))
    ),
    ADD FOREIGN KEY (source_origin,source_account_id)
        REFERENCES property_operations.account_origins(origin,source_account_id);

CREATE TABLE property_operations.refresh_tokens (
    id uuid PRIMARY KEY,
    session_id uuid NOT NULL REFERENCES property_operations.sessions(id),
    token_hash text NOT NULL UNIQUE CHECK(length(token_hash)=64),
    issued_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL,
    consumed_at timestamptz,
    replaced_by uuid,
    CHECK(expires_at>issued_at)
);
CREATE INDEX po_refresh_family ON property_operations.refresh_tokens(session_id);

CREATE TABLE property_operations.origin_exchange_receipts (
    origin text NOT NULL CHECK(origin IN ('OWNER','BUSINESS')),
    access_token_id uuid NOT NULL,
    session_id uuid NOT NULL UNIQUE REFERENCES property_operations.sessions(id),
    PRIMARY KEY (origin,access_token_id)
);

-- +goose StatementBegin
CREATE FUNCTION property_operations.source_session_expiry(
    source text, actor_id uuid, proof_session_id uuid, source_workspace_id uuid, fresh boolean
) RETURNS timestamptz LANGUAGE plpgsql STABLE SET search_path=pg_catalog AS $fn$
DECLARE expires timestamptz;
BEGIN
    IF source='OWNER' THEN
        IF source_workspace_id IS NOT NULL OR to_regclass('po_owner.auth_sessions') IS NULL
            OR to_regclass('po_owner.owner_accounts') IS NULL THEN
            RETURN NULL;
        END IF;
        SELECT s.expires_at INTO expires
        FROM po_owner.auth_sessions s JOIN po_owner.owner_accounts a ON a.account_id=s.account_id
        WHERE s.id=proof_session_id AND s.account_id=actor_id AND s.revoked_at IS NULL
            AND s.expires_at>statement_timestamp() AND a.status='ACTIVE' AND a.email_verified_at IS NOT NULL
            AND (NOT a.mfa_enabled OR s.mfa_method IS NOT NULL)
            AND (NOT fresh OR (a.mfa_enabled AND s.mfa_method IS NOT NULL AND
                greatest(s.authenticated_at,CASE WHEN s.step_up_method IN ('TOTP','RECOVERY_CODE','SMS','EMAIL') THEN s.step_up_at END)
                >statement_timestamp()-interval '10 minutes'));
    ELSIF source='BUSINESS' THEN
        IF to_regclass('po_business.business_sessions') IS NULL
            OR to_regclass('po_business.business_accounts') IS NULL
            OR to_regclass('po_business.business_mfa_methods') IS NULL THEN
            RETURN NULL;
        END IF;
        SELECT s.expires_at INTO expires
        FROM po_business.business_sessions s JOIN po_business.business_accounts a ON a.id=s.account_id
        WHERE s.id=proof_session_id AND s.account_id=actor_id AND s.revoked_at IS NULL
            AND s.expires_at>statement_timestamp() AND a.status='ACTIVE'
            AND s.organisation_id IS NOT DISTINCT FROM source_workspace_id
            AND ((s.mfa_at IS NOT NULL AND s.mfa_at<=statement_timestamp()) OR NOT EXISTS (
                SELECT FROM po_business.business_mfa_methods m WHERE m.account_id=a.id AND m.status='ACTIVE'))
            AND (NOT fresh OR (s.mfa_at>statement_timestamp()-interval '10 minutes' AND
                s.mfa_at<=statement_timestamp()));
    END IF;
    RETURN expires;
END
$fn$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DO $guard$
BEGIN
    IF EXISTS (SELECT FROM property_operations.origin_exchange_receipts)
        OR EXISTS (SELECT FROM property_operations.refresh_tokens)
        OR EXISTS (SELECT FROM property_operations.sessions WHERE source_origin IS NOT NULL) THEN
        RAISE EXCEPTION 'retain exchanged session records';
    END IF;
END
$guard$;
-- +goose StatementEnd
DROP FUNCTION property_operations.source_session_expiry(text,uuid,uuid,uuid,boolean);
DROP TABLE property_operations.origin_exchange_receipts,property_operations.refresh_tokens;
ALTER TABLE property_operations.sessions
    DROP CONSTRAINT po_session_source,
    DROP COLUMN source_origin,
    DROP COLUMN source_account_id,
    DROP COLUMN source_session_id,
    DROP COLUMN source_workspace_id,
    DROP COLUMN revoke_reason;
