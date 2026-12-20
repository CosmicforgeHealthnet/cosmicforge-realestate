-- +goose Up
-- PM-05: a manager may withdraw its own pending approval request
-- (property-manager-service POST /approval-requests/{id}/cancel). Additive.
ALTER TABLE manager_approval_requests DROP CONSTRAINT manager_approval_requests_state_check;
ALTER TABLE manager_approval_requests ADD CONSTRAINT manager_approval_requests_state_check
 CHECK(state IN ('PENDING','APPROVED','REJECTED','EXPIRED','USED','WITHDRAWN'));

-- +goose Down
UPDATE manager_approval_requests SET state='EXPIRED' WHERE state='WITHDRAWN';
ALTER TABLE manager_approval_requests DROP CONSTRAINT manager_approval_requests_state_check;
ALTER TABLE manager_approval_requests ADD CONSTRAINT manager_approval_requests_state_check
 CHECK(state IN ('PENDING','APPROVED','REJECTED','EXPIRED','USED'));
