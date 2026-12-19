-- +goose Up
-- Condition holds are physical stock but never ATP. They use the same
-- reservation ledger as all checkout, production and transfer checks.
CREATE TABLE vendor_condition_holds (
 reservation_id uuid PRIMARY KEY REFERENCES vendor_stock_reservations(id),
 condition text NOT NULL CHECK (condition IN ('QUARANTINE','DAMAGED')),
 reason text NOT NULL CHECK (length(reason) BETWEEN 3 AND 500),
 lot_version bigint NOT NULL CHECK (lot_version>0),
 recorded_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE TABLE vendor_condition_clearances (
 reservation_id uuid PRIMARY KEY REFERENCES vendor_condition_holds(reservation_id),
 approved_by uuid NOT NULL REFERENCES domain_accounts(id),
 inspection_ref uuid NOT NULL UNIQUE,
 findings text NOT NULL CHECK (length(findings) BETWEEN 3 AND 500),
 lot_version bigint NOT NULL CHECK (lot_version>0),
 approved_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE TRIGGER condition_hold_guard BEFORE UPDATE OR DELETE ON vendor_condition_holds
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
CREATE TRIGGER condition_clearance_guard BEFORE UPDATE OR DELETE ON vendor_condition_clearances
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
CREATE INDEX vendor_condition_returns ON vendor_returns(reservation_id)
 WHERE state='RECEIVED' OR disposition='QUARANTINE';
CREATE INDEX vendor_condition_transfers ON vendor_transfers(source_lot) WHERE state='IN_TRANSIT';

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
 IF EXISTS(SELECT FROM vendor_condition_holds) THEN
  RAISE EXCEPTION 'retain stock inspection history';
 END IF;
END $$;
-- +goose StatementEnd
DROP INDEX vendor_condition_returns, vendor_condition_transfers;
DROP TABLE vendor_condition_clearances,vendor_condition_holds;
