-- +goose Up
ALTER TABLE vendor_checkout_holds DROP CONSTRAINT vendor_checkout_holds_state_check,
 ADD CONSTRAINT vendor_checkout_holds_state_check CHECK(state IN ('HELD','CANCELLED','EXPIRED'));
ALTER TABLE vendor_stock_movements DROP CONSTRAINT movement_authority,
 ADD CONSTRAINT movement_authority CHECK (
   (commerce_hold IS NULL AND (action='EXPIRE')=(actor_id IS NULL))
   OR (commerce_hold IS NOT NULL AND action IN ('HOLD','RELEASE','EXPIRE') AND actor_id IS NULL)
 );
CREATE INDEX vendor_quote_expiry ON vendor_commerce_quotes(expires_at,id);
CREATE UNIQUE INDEX vendor_checkout_lot ON vendor_stock_reservations(commerce_hold,lot_id) WHERE commerce_hold IS NOT NULL;

-- +goose Down
DROP INDEX vendor_checkout_lot;
DROP INDEX vendor_quote_expiry;
ALTER TABLE vendor_stock_movements DROP CONSTRAINT movement_authority,
 ADD CONSTRAINT movement_authority CHECK (
   (commerce_hold IS NULL AND (action='EXPIRE')=(actor_id IS NULL))
   OR (commerce_hold IS NOT NULL AND action IN ('HOLD','RELEASE') AND actor_id IS NULL)
 );
ALTER TABLE vendor_checkout_holds DROP CONSTRAINT vendor_checkout_holds_state_check,
 ADD CONSTRAINT vendor_checkout_holds_state_check CHECK(state IN ('HELD','CANCELLED'));
