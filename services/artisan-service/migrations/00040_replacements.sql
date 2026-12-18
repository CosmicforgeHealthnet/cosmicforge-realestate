-- +goose Up
ALTER TABLE vendor_returns DROP CONSTRAINT vendor_returns_state_check,
 ADD CHECK(state IN ('REQUESTED','AUTHORIZED','RECEIVED','INSPECTED','DECLINED','PENDING_PAYMENT','REFUNDED','FAILED','REPLACED'));
CREATE TABLE vendor_replacements (
 reservation_id uuid PRIMARY KEY REFERENCES vendor_stock_reservations(id),
 return_id uuid NOT NULL REFERENCES vendor_returns(id),
 proof_hash text UNIQUE NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 collected_at timestamptz,
 buyer_ref uuid,
 CHECK((buyer_ref IS NULL)=(collected_at IS NULL))
);
CREATE INDEX vendor_replacement_returns ON vendor_replacements(return_id);
CREATE UNIQUE INDEX vendor_replacement_once ON vendor_replacements(return_id) WHERE collected_at IS NOT NULL;
ALTER TABLE vendor_stock_movements DROP CONSTRAINT vendor_stock_movements_action_check,
 ADD CHECK(action IN ('RECEIVE','HOLD','RELEASE','EXPIRE','HANDOVER','REPLACE')),
 ADD COLUMN replacement_id uuid UNIQUE REFERENCES vendor_replacements(reservation_id),
 ADD CONSTRAINT replacement_link CHECK((replacement_id IS NOT NULL)=(action='REPLACE') AND (replacement_id IS NULL OR reservation_id=replacement_id));
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM vendor_replacements) THEN
  RAISE EXCEPTION 'retain replacement evidence';
 END IF;
END
$$;
-- +goose StatementEnd
ALTER TABLE vendor_stock_movements DROP COLUMN replacement_id,DROP CONSTRAINT vendor_stock_movements_action_check,
 ADD CHECK(action IN ('RECEIVE','HOLD','RELEASE','EXPIRE','HANDOVER'));
DROP TABLE vendor_replacements;
ALTER TABLE vendor_returns DROP CONSTRAINT vendor_returns_state_check,
 ADD CHECK(state IN ('REQUESTED','AUTHORIZED','RECEIVED','INSPECTED','DECLINED','PENDING_PAYMENT','REFUNDED','FAILED'));
