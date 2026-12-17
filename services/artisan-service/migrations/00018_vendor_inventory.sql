-- +goose Up
CREATE TABLE vendor_warehouses (
    id uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES provider_workspaces(id),
    name text NOT NULL CHECK (length(name) BETWEEN 2 AND 120),
    region text NOT NULL,
    address text NOT NULL CHECK (length(address) BETWEEN 3 AND 500),
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE(workspace_id,id),
    UNIQUE(workspace_id,name)
);

ALTER TABLE vendor_product_skus ADD UNIQUE (workspace_id,variant_id);
CREATE TABLE vendor_stock_lots (
    id uuid PRIMARY KEY,
    workspace_id uuid NOT NULL,
    warehouse_id uuid NOT NULL,
    sku_id uuid NOT NULL,
    batch text NOT NULL CHECK (length(batch) BETWEEN 1 AND 100),
    unit text NOT NULL,
    owner_ref text NOT NULL CHECK (owner_ref IN ('VENDOR','CUSTOMER')),
    expires_at timestamptz,
    on_hand numeric(30,6) NOT NULL CHECK (on_hand>=0),
    version bigint NOT NULL DEFAULT 1,
    UNIQUE(warehouse_id,sku_id,batch,owner_ref),
    FOREIGN KEY (workspace_id,warehouse_id) REFERENCES vendor_warehouses(workspace_id,id),
    FOREIGN KEY (workspace_id,sku_id) REFERENCES vendor_product_skus(workspace_id,variant_id)
);
CREATE INDEX vendor_inventory_workspace ON vendor_stock_lots(workspace_id,sku_id);
CREATE TABLE vendor_stock_reservations (
    id uuid PRIMARY KEY,
    lot_id uuid NOT NULL REFERENCES vendor_stock_lots(id),
    qty numeric(30,6) NOT NULL CHECK (qty>0),
    created_by uuid NOT NULL REFERENCES domain_accounts(id),
    expires_at timestamptz NOT NULL,
    state text NOT NULL CHECK (state IN ('HELD','RELEASED','EXPIRED')),
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX vendor_held_stock ON vendor_stock_reservations(lot_id,expires_at) WHERE state='HELD';
CREATE TABLE vendor_stock_movements (
    id uuid PRIMARY KEY,
    lot_id uuid NOT NULL REFERENCES vendor_stock_lots(id),
    reservation_id uuid REFERENCES vendor_stock_reservations(id),
    action text NOT NULL CHECK (action IN ('RECEIVE','HOLD','RELEASE','EXPIRE')),
    qty numeric(30,6) NOT NULL CHECK (qty>0),
    actor_id uuid REFERENCES domain_accounts(id),
    CHECK ((action='EXPIRE')=(actor_id IS NULL)),
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK ((action='RECEIVE')=(reservation_id IS NULL))
);
CREATE UNIQUE INDEX vendor_reservation_closed ON vendor_stock_movements(reservation_id) WHERE action IN ('RELEASE','EXPIRE');
CREATE UNIQUE INDEX vendor_reservation_opened ON vendor_stock_movements(reservation_id) WHERE action='HOLD';
-- +goose StatementBegin
CREATE FUNCTION vendor_stock_immutable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'stock movements are append-only';
END
$$;
-- +goose StatementEnd
CREATE TRIGGER vendor_movement_guard BEFORE UPDATE OR DELETE ON vendor_stock_movements
    FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM vendor_warehouses) THEN
        RAISE EXCEPTION 'warehouse history exists; retain the additive schema';
    END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE vendor_stock_movements,vendor_stock_reservations,vendor_stock_lots,vendor_warehouses;
DROP FUNCTION vendor_stock_immutable();
ALTER TABLE vendor_product_skus DROP CONSTRAINT vendor_product_skus_workspace_id_variant_id_key;
