-- +goose Up
-- Queue reminders are operational only. A reminder cannot authorize a refund,
-- expire customer rights or modify a financial or inspection decision.
CREATE TABLE vendor_return_followups (
 return_id uuid NOT NULL,
 version bigint NOT NULL,
 due_at timestamptz NOT NULL,
 escalated_at timestamptz,
 PRIMARY KEY(return_id,version),
 FOREIGN KEY(return_id,version) REFERENCES vendor_return_actions(return_id,version),
 CHECK(escalated_at IS NULL OR escalated_at >= due_at)
);
CREATE INDEX vendor_pending_return_followups ON vendor_return_followups(due_at,return_id) WHERE escalated_at IS NULL;
INSERT INTO vendor_return_followups(return_id,version,due_at)
 SELECT r.id,r.version,a.created_at+interval '24 hours' FROM vendor_returns r
 JOIN vendor_return_actions a ON a.return_id=r.id AND a.version=r.version
 WHERE r.state IN ('REQUESTED','AUTHORIZED','RECEIVED','INSPECTED','PENDING_PAYMENT','FAILED');

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM vendor_return_followups WHERE escalated_at IS NOT NULL) THEN
  RAISE EXCEPTION 'retain escalated return evidence';
 END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE vendor_return_followups;
