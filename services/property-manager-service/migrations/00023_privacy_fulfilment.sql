-- +goose Up
-- Privacy fulfilment (spec §16, S16-03): access and export requests are
-- answered with a PDF of the manager's own PM records stored in the Media
-- service; rectification, restriction and erasure are reviewed by Admin
-- (PRIVACY_REQUEST cases) and applied back through PM's admin-only route.
-- The consent register is append-only: the current consent per purpose is
-- the latest record.
ALTER TABLE privacy_requests
    ADD COLUMN document_state   text CHECK (document_state IS NULL OR document_state IN ('PENDING','UPLOADED','READY','FAILED')),
    ADD COLUMN document_media_id uuid,
    ADD COLUMN attempts         integer     NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    ADD COLUMN next_attempt_at  timestamptz NOT NULL DEFAULT now(),
    ADD COLUMN last_error       text,
    ADD COLUMN decided_by       text,
    ADD COLUMN decision_note    text CHECK (decision_note IS NULL OR length(decision_note) <= 2000),
    ADD COLUMN decided_at       timestamptz,
    ADD COLUMN fulfilled_at     timestamptz,
    ADD COLUMN version          bigint      NOT NULL DEFAULT 1 CHECK (version > 0);
CREATE INDEX privacy_requests_document_due_idx ON privacy_requests (next_attempt_at) WHERE document_state IN ('PENDING','UPLOADED');

ALTER TABLE admin_case_requests DROP CONSTRAINT admin_case_requests_kind_check;
ALTER TABLE admin_case_requests ADD CONSTRAINT admin_case_requests_kind_check
    CHECK (kind IN ('MANAGER_COMPLAINT','FEE_DISPUTE','PAYOUT_APPROVAL','MODERATION','APPEAL','PRIVACY_REQUEST'));

CREATE TABLE account_consents (
    id          uuid PRIMARY KEY CHECK (substring(id::text,15,1)='7'),
    account_id  uuid        NOT NULL REFERENCES domain_accounts(id),
    purpose     text        NOT NULL CHECK (purpose IN ('PROFILE_PUBLICATION','MARKETING_COMMUNICATIONS','PRODUCT_ANALYTICS')),
    granted     boolean     NOT NULL,
    source      text        NOT NULL CHECK (source IN ('ACCOUNT','PROFILE_PUBLISH')),
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX account_consents_current_idx ON account_consents (account_id, purpose, created_at DESC);
CREATE TRIGGER account_consents_no_update BEFORE UPDATE OR DELETE ON account_consents FOR EACH ROW EXECUTE FUNCTION append_only_guard();

-- +goose Down
DROP TABLE account_consents;
DELETE FROM admin_case_requests WHERE kind='PRIVACY_REQUEST';
ALTER TABLE admin_case_requests DROP CONSTRAINT admin_case_requests_kind_check;
ALTER TABLE admin_case_requests ADD CONSTRAINT admin_case_requests_kind_check
    CHECK (kind IN ('MANAGER_COMPLAINT','FEE_DISPUTE','PAYOUT_APPROVAL','MODERATION','APPEAL'));
DROP INDEX privacy_requests_document_due_idx;
ALTER TABLE privacy_requests
    DROP COLUMN document_state, DROP COLUMN document_media_id, DROP COLUMN attempts, DROP COLUMN next_attempt_at, DROP COLUMN last_error,
    DROP COLUMN decided_by, DROP COLUMN decision_note, DROP COLUMN decided_at, DROP COLUMN fulfilled_at, DROP COLUMN version;
