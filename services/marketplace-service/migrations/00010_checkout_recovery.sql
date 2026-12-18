-- +goose Up
ALTER TABLE commerce_checkouts DROP CONSTRAINT commerce_checkouts_state_check,
 ADD CONSTRAINT commerce_checkouts_state_check CHECK(state IN ('DRAFT','QUOTED','HELD','CANCELLED','EXPIRED')),
 ADD COLUMN pending_action text,
 ADD COLUMN reconcile_at timestamptz,
 ADD CONSTRAINT commerce_pending CHECK(pending_action IS NULL OR
   (pending_action='hold' AND state='QUOTED') OR (pending_action='cancel' AND state IN ('QUOTED','HELD')));
UPDATE commerce_checkouts SET reconcile_at=(quote->>'expires_at')::timestamptz WHERE state IN ('QUOTED','HELD');
CREATE INDEX commerce_due ON commerce_checkouts(reconcile_at,id) WHERE reconcile_at IS NOT NULL;
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT 1 FROM commerce_checkouts WHERE pending_action IS NOT NULL OR state='EXPIRED') THEN
   RAISE EXCEPTION 'retain checkout reconciliation history';
 END IF;
END
$$;
-- +goose StatementEnd
ALTER TABLE commerce_checkouts DROP CONSTRAINT commerce_checkouts_state_check,
 DROP COLUMN pending_action, DROP COLUMN reconcile_at,
 ADD CONSTRAINT commerce_checkouts_state_check CHECK(state IN ('DRAFT','QUOTED','HELD','CANCELLED'));
