-- +goose Up
-- The manager may cancel its pending approval request; the source records
-- the withdrawal first (WITHDRAWN at the owner or Business).
ALTER TABLE source_approval_refs DROP CONSTRAINT source_approval_refs_state_check;
ALTER TABLE source_approval_refs ADD CONSTRAINT source_approval_refs_state_check
    CHECK (state IN ('REQUESTED','PENDING','APPROVED','REJECTED','EXPIRED','UNKNOWN_PENDING_READBACK','WITHDRAWN'));

-- +goose Down
UPDATE source_approval_refs SET state='EXPIRED' WHERE state='WITHDRAWN';
ALTER TABLE source_approval_refs DROP CONSTRAINT source_approval_refs_state_check;
ALTER TABLE source_approval_refs ADD CONSTRAINT source_approval_refs_state_check
    CHECK (state IN ('REQUESTED','PENDING','APPROVED','REJECTED','EXPIRED','UNKNOWN_PENDING_READBACK'));
