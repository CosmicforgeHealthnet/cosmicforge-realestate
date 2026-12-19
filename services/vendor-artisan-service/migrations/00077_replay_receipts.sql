-- +goose Up
CREATE TABLE provider_replay_receipts (
 command_id uuid PRIMARY KEY,
 event_id uuid NOT NULL,
 dead_at timestamptz NOT NULL,
 attempts integer NOT NULL CHECK(attempts>0),
 reason_code text NOT NULL CHECK(reason_code IN ('BROKER_RECOVERED','CONTRACT_REPAIRED','ACL_RESTORED')),
 maker uuid NOT NULL,
 checker uuid NOT NULL CHECK(checker<>maker),
 applied_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 UNIQUE(event_id,dead_at)
);
CREATE TRIGGER replay_receipt_fixed BEFORE UPDATE OR DELETE ON provider_replay_receipts
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM provider_replay_receipts) THEN RAISE EXCEPTION 'retain replay history'; END IF;
END $$;
-- +goose StatementEnd
DROP TABLE provider_replay_receipts;
