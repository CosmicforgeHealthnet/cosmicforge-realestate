-- +goose Up
-- One canonical sign-in may open a source session for each company the same
-- person actively belongs to, and for a second identity they linked earlier.
-- Those sessions are managed: no client holds their source tokens and they end
-- with the canonical session. Bindings made from a client's own source token
-- keep the original rule of one per origin.
ALTER TABLE property_operations.sessions ADD COLUMN managed boolean NOT NULL DEFAULT false;
ALTER TABLE property_operations.origin_session_bindings
    ADD COLUMN managed boolean NOT NULL DEFAULT false,
    DROP CONSTRAINT origin_session_bindings_pkey;
CREATE UNIQUE INDEX po_attached_origin_binding
    ON property_operations.origin_session_bindings(session_id,origin) WHERE NOT managed;
CREATE UNIQUE INDEX po_managed_origin_binding
    ON property_operations.origin_session_bindings(session_id,origin,source_workspace_id) NULLS NOT DISTINCT WHERE managed;

-- A person who proved a password but still has to verify a contact, enrol a
-- second factor or agree to a canonical account continues with this token.
-- It reaches the listed set-up steps only and is never an access token.
CREATE TABLE property_operations.sign_in_setups (
    id uuid PRIMARY KEY,
    token_hash text NOT NULL UNIQUE CHECK (length(token_hash)=64),
    origin text NOT NULL CHECK (origin IN ('OWNER','BUSINESS')),
    source_account_id uuid NOT NULL,
    source_session_id uuid NOT NULL,
    created_at timestamptz NOT NULL DEFAULT statement_timestamp(),
    expires_at timestamptz NOT NULL,
    closed_at timestamptz,
    CHECK (expires_at>created_at)
);
CREATE INDEX po_sign_in_setups_expiry ON property_operations.sign_in_setups(expires_at);

-- +goose Down
-- +goose StatementBegin
DO $guard$
BEGIN
    IF EXISTS (SELECT FROM property_operations.sessions WHERE managed)
        OR EXISTS (SELECT FROM property_operations.origin_session_bindings WHERE managed) THEN
        RAISE EXCEPTION 'retain canonical sign-in records';
    END IF;
END
$guard$;
-- +goose StatementEnd
DROP TABLE property_operations.sign_in_setups;
DROP INDEX property_operations.po_managed_origin_binding,property_operations.po_attached_origin_binding;
ALTER TABLE property_operations.origin_session_bindings
    ADD CONSTRAINT origin_session_bindings_pkey PRIMARY KEY (session_id,origin),
    DROP COLUMN managed;
ALTER TABLE property_operations.sessions DROP COLUMN managed;
