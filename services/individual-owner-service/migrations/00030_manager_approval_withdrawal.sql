-- +goose Up
-- A manager may withdraw its own approval request while it is pending
-- (property-manager-service POST /approval-requests/{id}/cancel).
ALTER TABLE manager_approval_requests DROP CONSTRAINT manager_approval_requests_state_check;
ALTER TABLE manager_approval_requests ADD CONSTRAINT manager_approval_requests_state_check
    CHECK (state IN ('PENDING','APPROVED','REJECTED','EXPIRED','USED','WITHDRAWN'));

-- +goose Down
UPDATE manager_approval_requests SET state='EXPIRED' WHERE state='WITHDRAWN';
ALTER TABLE manager_approval_requests DROP CONSTRAINT manager_approval_requests_state_check;
ALTER TABLE manager_approval_requests ADD CONSTRAINT manager_approval_requests_state_check
    CHECK (state IN ('PENDING','APPROVED','REJECTED','EXPIRED','USED'));
