-- +goose Up
CREATE TABLE vendor_purchase_dispatches (
 id uuid PRIMARY KEY REFERENCES vendor_stock_reservations(id),
 order_id uuid NOT NULL REFERENCES vendor_purchase_orders(id),
 reference text CHECK(length(reference) BETWEEN 2 AND 120),
 dispatched_at timestamptz,
 CHECK((reference IS NULL)=(dispatched_at IS NULL)),
 UNIQUE(order_id,reference)
);
CREATE UNIQUE INDEX one_held_purchase_dispatch ON vendor_purchase_dispatches(order_id) WHERE dispatched_at IS NULL;
ALTER TABLE vendor_stock_movements DROP CONSTRAINT movement_authority,DROP CONSTRAINT movement_shipment,
 ADD COLUMN purchase_dispatch_id uuid UNIQUE REFERENCES vendor_purchase_dispatches(id),
 ADD CONSTRAINT movement_shipment CHECK(num_nonnulls(shipment_id,delivery_id,purchase_dispatch_id)=CASE WHEN action='HANDOVER' THEN 1 ELSE 0 END),
 ADD CONSTRAINT movement_purchase CHECK(purchase_dispatch_id IS NULL OR reservation_id IS NOT DISTINCT FROM purchase_dispatch_id),
 ADD CONSTRAINT movement_authority CHECK (
   (commerce_hold IS NULL AND (action='EXPIRE')=(actor_id IS NULL) AND (action='HANDOVER')=(delivery_id IS NOT NULL OR purchase_dispatch_id IS NOT NULL))
   OR (commerce_hold IS NOT NULL AND action IN ('HOLD','RELEASE','EXPIRE','HANDOVER') AND actor_id IS NULL AND delivery_id IS NULL AND purchase_dispatch_id IS NULL)
 );
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM vendor_purchase_dispatches) THEN
  RAISE EXCEPTION 'retain supplier dispatch reservations and delivery evidence';
 END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE vendor_stock_movements DROP CONSTRAINT movement_authority,DROP CONSTRAINT movement_shipment,DROP CONSTRAINT movement_purchase,DROP COLUMN purchase_dispatch_id,
 ADD CONSTRAINT movement_shipment CHECK(num_nonnulls(shipment_id,delivery_id)=CASE WHEN action='HANDOVER' THEN 1 ELSE 0 END),
 ADD CONSTRAINT movement_authority CHECK (
   (commerce_hold IS NULL AND (action='EXPIRE')=(actor_id IS NULL) AND (action='HANDOVER')=(delivery_id IS NOT NULL))
   OR (commerce_hold IS NOT NULL AND action IN ('HOLD','RELEASE','EXPIRE','HANDOVER') AND actor_id IS NULL AND delivery_id IS NULL)
 );
DROP TABLE vendor_purchase_dispatches;
