-- +goose Up
CREATE TABLE vendor_shipments (
 id uuid PRIMARY KEY,
 order_id uuid NOT NULL REFERENCES vendor_seller_orders(id),
 line_id uuid NOT NULL REFERENCES vendor_order_lines(id),
 window_id uuid NOT NULL REFERENCES vendor_pickup_windows(id),
 qty numeric(30,6) NOT NULL CHECK(qty>0),
 state text NOT NULL CHECK(state IN ('PICKED','PACKED','READY','ACCEPTED','DAMAGED','SHORTAGE','CANCELLED')),
 created_by uuid NOT NULL REFERENCES domain_accounts(id),
 created_at timestamptz NOT NULL DEFAULT now(),
 proof_hash text UNIQUE,
 proof_until timestamptz,
 buyer_ref uuid,
 inspected_at timestamptz,
 CHECK((buyer_ref IS NOT NULL)=(state IN ('ACCEPTED','DAMAGED','SHORTAGE'))),
 CHECK((buyer_ref IS NULL)=(inspected_at IS NULL))
);
CREATE UNIQUE INDEX vendor_active_manifest ON vendor_shipments(order_id) WHERE state IN ('PICKED','PACKED','READY');
CREATE INDEX vendor_manifest_history ON vendor_shipments(order_id,id);
CREATE INDEX vendor_due_proofs ON vendor_shipments(proof_until) WHERE state='READY';
CREATE TABLE vendor_pickup_codes (
 digest text PRIMARY KEY,
 shipment_id uuid NOT NULL REFERENCES vendor_shipments(id),
 presented_by uuid NOT NULL REFERENCES domain_accounts(id),
 issued_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE vendor_manifest_lots (
 shipment_id uuid NOT NULL REFERENCES vendor_shipments(id),
 reservation_id uuid NOT NULL REFERENCES vendor_stock_reservations(id),
 qty numeric(30,6) NOT NULL CHECK(qty>0),
 PRIMARY KEY(shipment_id,reservation_id)
);
ALTER TABLE vendor_stock_reservations DROP CONSTRAINT vendor_stock_reservations_state_check,
 ADD CHECK(state IN ('HELD','RELEASED','EXPIRED','COLLECTED'));
ALTER TABLE vendor_stock_movements DROP CONSTRAINT vendor_stock_movements_action_check,
 DROP CONSTRAINT movement_authority,
 ADD COLUMN shipment_id uuid,
 ADD FOREIGN KEY(shipment_id,reservation_id) REFERENCES vendor_manifest_lots(shipment_id,reservation_id),
 ADD UNIQUE(shipment_id,reservation_id),
 ADD CHECK(action IN ('RECEIVE','HOLD','RELEASE','EXPIRE','HANDOVER')),
 ADD CONSTRAINT movement_shipment CHECK((shipment_id IS NOT NULL)=(action='HANDOVER')),
 ADD CONSTRAINT movement_authority CHECK (
   (commerce_hold IS NULL AND (action='EXPIRE')=(actor_id IS NULL) AND action<>'HANDOVER')
   OR (commerce_hold IS NOT NULL AND action IN ('HOLD','RELEASE','EXPIRE','HANDOVER') AND actor_id IS NULL)
 );
ALTER TABLE vendor_seller_orders DROP CONSTRAINT vendor_seller_orders_state_check,
 ADD CHECK(state IN ('AWAITING_SELLER','AWAITING_PAYMENT','CANCELLED','EXPIRED','PAYMENT_PENDING','PAID','PARTIAL','COLLECTED','EXCEPTION'));

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM vendor_shipments) THEN
  RAISE EXCEPTION 'retain handover evidence';
 END IF;
END
$$;
-- +goose StatementEnd
ALTER TABLE vendor_seller_orders DROP CONSTRAINT vendor_seller_orders_state_check,
 ADD CHECK(state IN ('AWAITING_SELLER','AWAITING_PAYMENT','CANCELLED','EXPIRED','PAYMENT_PENDING','PAID'));
ALTER TABLE vendor_stock_movements DROP CONSTRAINT movement_authority,
 DROP COLUMN shipment_id, DROP CONSTRAINT vendor_stock_movements_action_check,
 ADD CHECK(action IN ('RECEIVE','HOLD','RELEASE','EXPIRE')),
 ADD CONSTRAINT movement_authority CHECK (
   (commerce_hold IS NULL AND (action='EXPIRE')=(actor_id IS NULL))
   OR (commerce_hold IS NOT NULL AND action IN ('HOLD','RELEASE','EXPIRE') AND actor_id IS NULL)
 );
ALTER TABLE vendor_stock_reservations DROP CONSTRAINT vendor_stock_reservations_state_check,
 ADD CHECK(state IN ('HELD','RELEASED','EXPIRED'));
DROP TABLE vendor_pickup_codes,vendor_manifest_lots,vendor_shipments;
