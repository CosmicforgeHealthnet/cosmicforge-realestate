-- +goose Up
-- Both authority services return USED after consuming an exact approval.
ALTER TABLE source_approval_refs DROP CONSTRAINT source_approval_refs_state_check;
ALTER TABLE source_approval_refs ADD CONSTRAINT source_approval_refs_state_check
    CHECK (state IN ('REQUESTED','PENDING','APPROVED','REJECTED','EXPIRED','UNKNOWN_PENDING_READBACK','WITHDRAWN','USED'));

-- +goose Down
-- Older releases must never offer a consumed approval again.
UPDATE source_approval_refs SET state='EXPIRED' WHERE state='USED';
ALTER TABLE source_approval_refs DROP CONSTRAINT source_approval_refs_state_check;
ALTER TABLE source_approval_refs ADD CONSTRAINT source_approval_refs_state_check
    CHECK (state IN ('REQUESTED','PENDING','APPROVED','REJECTED','EXPIRED','UNKNOWN_PENDING_READBACK','WITHDRAWN'));
