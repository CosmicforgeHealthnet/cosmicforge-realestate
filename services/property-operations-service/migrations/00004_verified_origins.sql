-- +goose Up
-- Origin proof establishes the natural person's login only. No routine here
-- creates a legal-party, workspace membership, property or payment authority.
CREATE UNIQUE INDEX po_one_link_per_origin ON property_operations.account_origins(account_id,origin)
    WHERE state='LINKED';

CREATE TABLE property_operations.origin_link_decisions (
    id uuid PRIMARY KEY,
    account_id uuid NOT NULL REFERENCES property_operations.accounts(id),
    origin text NOT NULL CHECK (origin IN ('OWNER','BUSINESS')),
    source_account_id uuid NOT NULL,
    source_session_id uuid NOT NULL,
    decision text NOT NULL CHECK (decision IN ('SELF_ENROLLED','BOTH_IDENTITIES_VERIFIED')),
    confirmed_at timestamptz NOT NULL DEFAULT statement_timestamp(),
    FOREIGN KEY (origin,source_account_id)
        REFERENCES property_operations.account_origins(origin,source_account_id)
);
CREATE TRIGGER origin_link_decisions_append_only BEFORE UPDATE OR DELETE
    ON property_operations.origin_link_decisions FOR EACH ROW EXECUTE FUNCTION public.audit_events_append_only();

CREATE TABLE property_operations.origin_session_bindings (
    session_id uuid NOT NULL REFERENCES property_operations.sessions(id),
    origin text NOT NULL,
    source_account_id uuid NOT NULL,
    source_session_id uuid NOT NULL,
    source_workspace_id uuid,
    PRIMARY KEY (session_id,origin),
    FOREIGN KEY (origin,source_account_id)
        REFERENCES property_operations.account_origins(origin,source_account_id),
    CHECK (origin='BUSINESS' OR source_workspace_id IS NULL)
);
ALTER TABLE property_operations.origin_exchange_receipts DROP CONSTRAINT origin_exchange_receipts_session_id_key;

-- +goose Down
-- +goose StatementBegin
DO $guard$
BEGIN
    IF EXISTS (SELECT FROM property_operations.origin_link_decisions)
        OR EXISTS (SELECT FROM property_operations.origin_session_bindings)
        OR EXISTS (SELECT session_id FROM property_operations.origin_exchange_receipts GROUP BY session_id HAVING count(*)>1) THEN
        RAISE EXCEPTION 'retain verified origin identity decisions and bindings';
    END IF;
END
$guard$;
-- +goose StatementEnd
ALTER TABLE property_operations.origin_exchange_receipts ADD UNIQUE (session_id);
DROP TABLE property_operations.origin_session_bindings,property_operations.origin_link_decisions;
DROP INDEX property_operations.po_one_link_per_origin;
