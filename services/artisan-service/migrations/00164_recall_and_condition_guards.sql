-- +goose Up
-- Preserve verified evidence receipts across worker retries.
-- +goose StatementBegin
CREATE FUNCTION enforce_recall_receipt() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF TG_OP='DELETE' OR OLD.released_at IS NOT NULL OR
    (NEW.recall_id,NEW.media_id,NEW.purpose) IS DISTINCT FROM (OLD.recall_id,OLD.media_id,OLD.purpose) OR
    (OLD.retained_at IS NOT NULL AND NEW.retained_at IS DISTINCT FROM OLD.retained_at) OR
    NEW.attempts<OLD.attempts OR (NEW.released_at IS NOT NULL AND
       (OLD.retained_at IS NULL OR NOT EXISTS(SELECT FROM vendor_recall_cases WHERE id=OLD.recall_id AND state='CLEARED'))) THEN
  RAISE EXCEPTION 'immutable recall receipt';
 END IF;
 RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER recall_receipt_guard BEFORE UPDATE OR DELETE ON vendor_recall_evidence
 FOR EACH ROW EXECUTE FUNCTION enforce_recall_receipt();
CREATE TRIGGER recall_decision_guard BEFORE UPDATE OR DELETE ON vendor_recall_cases
 FOR EACH ROW WHEN(OLD.decision_event IS NOT NULL) EXECUTE FUNCTION vendor_stock_immutable();

-- Clearing requires a matching inspection and a release movement in the
-- same committed transaction. No generic reservation path may bypass it.
-- +goose StatementBegin
CREATE FUNCTION enforce_condition_release() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NOT EXISTS(SELECT FROM vendor_condition_holds WHERE reservation_id=OLD.id) THEN RETURN NULL; END IF;
 IF (OLD.lot_id,OLD.qty,OLD.created_by,OLD.expires_at) IS DISTINCT FROM
    (NEW.lot_id,NEW.qty,NEW.created_by,NEW.expires_at) OR
    OLD.state<>'HELD' OR NEW.state<>'RELEASED' OR NOT EXISTS(
     SELECT FROM vendor_condition_clearances c JOIN vendor_stock_movements m
     ON m.reservation_id=c.reservation_id AND m.actor_id=c.approved_by AND m.action='RELEASE'
     WHERE c.reservation_id=NEW.id AND m.lot_id=NEW.lot_id AND m.qty=NEW.qty) THEN
  RAISE EXCEPTION 'missing inventory inspection or movement';
 END IF;
 RETURN NULL;
END $$;
-- +goose StatementEnd
CREATE CONSTRAINT TRIGGER condition_release_guard AFTER UPDATE ON vendor_stock_reservations
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW WHEN(OLD.expires_at='infinity'::timestamptz)
 EXECUTE FUNCTION enforce_condition_release();
-- +goose Down
DROP TRIGGER condition_release_guard ON vendor_stock_reservations;
DROP FUNCTION enforce_condition_release();
DROP TRIGGER recall_decision_guard ON vendor_recall_cases;
DROP TRIGGER recall_receipt_guard ON vendor_recall_evidence;
DROP FUNCTION enforce_recall_receipt();
