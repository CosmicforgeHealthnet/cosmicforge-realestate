-- +goose Up
CREATE TABLE vendor_checkout_holds (
 quote_id uuid PRIMARY KEY REFERENCES vendor_commerce_quotes(id),
 id uuid NOT NULL UNIQUE,
 state text NOT NULL CHECK(state IN ('HELD','CANCELLED')),
 created_at timestamptz NOT NULL DEFAULT now()
);
ALTER TABLE vendor_stock_reservations
 ADD COLUMN commerce_hold uuid REFERENCES vendor_checkout_holds(id),
 ALTER COLUMN created_by DROP NOT NULL,
 ADD CHECK ((commerce_hold IS NULL)=(created_by IS NOT NULL));
CREATE INDEX vendor_commerce_reservations ON vendor_stock_reservations(commerce_hold) WHERE commerce_hold IS NOT NULL;
ALTER TABLE vendor_stock_movements
 ADD COLUMN commerce_hold uuid REFERENCES vendor_checkout_holds(id),
 DROP CONSTRAINT vendor_stock_movements_check,
 ADD CONSTRAINT movement_authority CHECK (
   (commerce_hold IS NULL AND (action='EXPIRE')=(actor_id IS NULL))
   OR (commerce_hold IS NOT NULL AND action IN ('HOLD','RELEASE') AND actor_id IS NULL)
 );
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT 1 FROM vendor_checkout_holds) THEN
  RAISE EXCEPTION 'retain checkout hold records';
 END IF;
END
$$;
-- +goose StatementEnd
ALTER TABLE vendor_stock_movements DROP CONSTRAINT movement_authority,DROP COLUMN commerce_hold,
 ADD CONSTRAINT vendor_stock_movements_check CHECK ((action='EXPIRE')=(actor_id IS NULL));
ALTER TABLE vendor_stock_reservations DROP COLUMN commerce_hold,ALTER COLUMN created_by SET NOT NULL;
DROP TABLE vendor_checkout_holds;
