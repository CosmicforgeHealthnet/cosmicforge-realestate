-- +goose Up
CREATE TABLE vendor_custom_orders (
 id uuid PRIMARY KEY,
 buyer_ref uuid,
 balance_id uuid UNIQUE NOT NULL,
 workspace_id uuid NOT NULL,
 product_id uuid NOT NULL,
 product_version bigint NOT NULL,
 sku_id uuid NOT NULL,
 qty numeric(30,6) NOT NULL CHECK(qty>0),
 unit text NOT NULL,
 state text NOT NULL CHECK(state IN ('REQUESTED','DESIGNED','APPROVED_DESIGN','QUOTED','AWAITING_DEPOSIT','DEPOSIT_READY','PAYMENT_PENDING','REFUND_PENDING','APPROVED','PLANNED','IN_PROGRESS','QUALITY_CHECK','REWORK','PASSED','FINISHED','ACCEPTED','BALANCE_READY','BALANCE_PENDING','PAID','DISPATCHED','DELIVERED','WARRANTY_CLAIM','REMEDY_PROPOSED','REMEDY_DISPUTED','CANCELLED','EXPIRED')),
 version bigint NOT NULL DEFAULT 1,
 design_version bigint,
 quote_version bigint,
 quote_until timestamptz,
 created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now(),
 FOREIGN KEY(workspace_id,product_id) REFERENCES vendor_products(workspace_id,id),
 FOREIGN KEY(product_id,product_version) REFERENCES vendor_product_versions(product_id,version),
 FOREIGN KEY(workspace_id,sku_id) REFERENCES vendor_product_skus(workspace_id,variant_id)
);
CREATE INDEX vendor_custom_buyer ON vendor_custom_orders(buyer_ref,id DESC);
CREATE INDEX vendor_custom_seller ON vendor_custom_orders(workspace_id,id DESC);
CREATE INDEX vendor_quote_lapse ON vendor_custom_orders(quote_until) WHERE state='QUOTED';
CREATE TABLE vendor_manufacturing_history (
 order_id uuid NOT NULL REFERENCES vendor_custom_orders(id),
 version bigint NOT NULL,
 actor_ref uuid,
 audience text NOT NULL CHECK(audience IN ('PARTIES','FACTORY')),
 action text NOT NULL,
 state text NOT NULL,
 snapshot jsonb NOT NULL,
 digest text NOT NULL CHECK(length(digest)=64),
 recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(order_id,version)
);
CREATE TRIGGER immutable_factory_history BEFORE UPDATE OR DELETE ON vendor_manufacturing_history
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
ALTER TABLE vendor_custom_orders
 ADD FOREIGN KEY(id,design_version) REFERENCES vendor_manufacturing_history(order_id,version) DEFERRABLE INITIALLY DEFERRED,
 ADD FOREIGN KEY(id,quote_version) REFERENCES vendor_manufacturing_history(order_id,version) DEFERRABLE INITIALLY DEFERRED;

CREATE TABLE vendor_factory_advances (
 order_id uuid NOT NULL REFERENCES vendor_custom_orders(id),
 payment_id uuid PRIMARY KEY,
 phase text NOT NULL CHECK(phase IN ('DEPOSIT','BALANCE')),
 valid_until timestamptz NOT NULL,
 retired_at timestamptz,
 refund_case uuid UNIQUE,
 CHECK((phase='DEPOSIT')=(order_id=payment_id)),
 quote_digest text NOT NULL,
 deposit_minor bigint NOT NULL CHECK(deposit_minor>0),
 wallet_ref uuid NOT NULL,
 attestation_ref uuid NOT NULL,
 amount_minor bigint CHECK(amount_minor>=deposit_minor),
 terms_digest text CHECK(length(terms_digest)=64),
 intent_ref uuid UNIQUE,
 allocation_ref uuid UNIQUE,
 next_check timestamptz,
 attempts integer NOT NULL DEFAULT 0,
 CHECK((amount_minor IS NULL)=(terms_digest IS NULL)),
 CHECK((intent_ref IS NULL)=(allocation_ref IS NULL))
);
CREATE UNIQUE INDEX vendor_installment_once ON vendor_factory_advances(order_id,phase) WHERE retired_at IS NULL;
CREATE INDEX vendor_factory_poll ON vendor_factory_advances(next_check) WHERE next_check IS NOT NULL;
CREATE TABLE vendor_production_orders (
 order_id uuid PRIMARY KEY REFERENCES vendor_custom_orders(id),
 warehouse_id uuid NOT NULL REFERENCES vendor_warehouses(id),
 batch text NOT NULL CHECK(length(batch) BETWEEN 1 AND 100),
 route text[] NOT NULL CHECK(cardinality(route) BETWEEN 1 AND 100),
 steps_done integer NOT NULL DEFAULT 0 CHECK(steps_done BETWEEN 0 AND cardinality(route)),
 starts_at timestamptz NOT NULL,
 due_at timestamptz NOT NULL CHECK(due_at>starts_at),
 overdue_at timestamptz,
 labour_cost_minor bigint NOT NULL DEFAULT 0 CHECK(labour_cost_minor>=0),
 equipment_cost_minor bigint NOT NULL DEFAULT 0 CHECK(equipment_cost_minor>=0),
 UNIQUE(warehouse_id,batch)
);
CREATE INDEX vendor_factory_due ON vendor_production_orders(due_at) WHERE overdue_at IS NULL;
CREATE TABLE vendor_production_materials (
 order_id uuid NOT NULL REFERENCES vendor_production_orders(order_id),
 lot_id uuid NOT NULL REFERENCES vendor_stock_lots(id),
 reservation_id uuid NOT NULL UNIQUE REFERENCES vendor_stock_reservations(id),
 cost_minor bigint NOT NULL CHECK(cost_minor>=0),
 consumed_id uuid UNIQUE REFERENCES vendor_stock_movements(id),
 waste numeric(30,6) CHECK(waste>=0),
 CHECK((consumed_id IS NULL)=(waste IS NULL)),
 PRIMARY KEY(order_id,lot_id)
);
CREATE TABLE vendor_production_receipts (
 order_id uuid PRIMARY KEY REFERENCES vendor_production_orders(order_id),
 lot_id uuid UNIQUE NOT NULL REFERENCES vendor_stock_lots(id),
 movement_id uuid UNIQUE NOT NULL REFERENCES vendor_stock_movements(id),
 total_cost_minor bigint NOT NULL CHECK(total_cost_minor>=0),
 received_at timestamptz NOT NULL DEFAULT now()
);
CREATE TRIGGER immutable_factory_receipt BEFORE UPDATE OR DELETE ON vendor_production_receipts
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
ALTER TABLE vendor_stock_movements DROP CONSTRAINT vendor_stock_movements_action_check,
 ADD CHECK(action IN ('RECEIVE','HOLD','RELEASE','EXPIRE','HANDOVER','REPLACE','CONSUME')),
 ADD COLUMN production_reservation uuid UNIQUE REFERENCES vendor_production_materials(reservation_id),
 ADD CONSTRAINT production_movement CHECK((production_reservation IS NOT NULL)=(action='CONSUME') AND (production_reservation IS NULL OR reservation_id=production_reservation));

CREATE TABLE vendor_factory_dispatches (
 order_id uuid PRIMARY KEY REFERENCES vendor_production_receipts(order_id),
 tracking_reference text NOT NULL,
 proof_hash text UNIQUE NOT NULL,
 proof_until timestamptz NOT NULL,
 dispatched_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE TABLE vendor_factory_deliveries (
 order_id uuid PRIMARY KEY REFERENCES vendor_factory_dispatches(order_id),
 lot_id uuid UNIQUE NOT NULL REFERENCES vendor_production_receipts(lot_id),
 qty numeric(30,6) NOT NULL CHECK(qty>0),
 received_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 warranty_until timestamptz,
 return_until timestamptz
);
CREATE TRIGGER immutable_custom_delivery BEFORE UPDATE OR DELETE ON vendor_factory_deliveries
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
CREATE TABLE vendor_factory_installations (
 order_id uuid PRIMARY KEY REFERENCES vendor_factory_deliveries(order_id),
 booking_id uuid UNIQUE NOT NULL REFERENCES artisan_service_bookings(id),
 linked_at timestamptz NOT NULL DEFAULT now()
);
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM vendor_custom_orders) THEN RAISE EXCEPTION 'retain manufacturing and stock history'; END IF;
END
$$;
-- +goose StatementEnd
ALTER TABLE vendor_stock_movements DROP COLUMN production_reservation,DROP CONSTRAINT vendor_stock_movements_action_check,
 ADD CHECK(action IN ('RECEIVE','HOLD','RELEASE','EXPIRE','HANDOVER','REPLACE'));
DROP TABLE vendor_factory_installations,vendor_factory_deliveries,vendor_factory_dispatches,vendor_factory_advances,vendor_production_receipts,vendor_production_materials,vendor_production_orders,vendor_manufacturing_history,vendor_custom_orders;
