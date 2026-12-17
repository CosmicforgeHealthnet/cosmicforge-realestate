-- +goose Up
ALTER TABLE vendor_stock_lots ADD UNIQUE (workspace_id,id);
CREATE TABLE vendor_transfers (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL,
 source_lot uuid NOT NULL,
 destination_id uuid NOT NULL,
 destination_lot uuid,
 quantity numeric(30,6) NOT NULL CHECK(quantity>0),
 received numeric(30,6) CHECK(received>=0 AND received<=quantity),
 state text NOT NULL CHECK(state IN ('REQUESTED','IN_TRANSIT','RECEIVED','DISCREPANCY','CANCELLED')),
 reason text,
 version bigint NOT NULL DEFAULT 1,
 created_at timestamptz NOT NULL DEFAULT now(),
 dispatched_at timestamptz,
 received_at timestamptz,
 FOREIGN KEY(workspace_id,source_lot) REFERENCES vendor_stock_lots(workspace_id,id),
 FOREIGN KEY(workspace_id,destination_lot) REFERENCES vendor_stock_lots(workspace_id,id),
 FOREIGN KEY(workspace_id,destination_id) REFERENCES vendor_warehouses(workspace_id,id),
 CHECK((state IN ('RECEIVED','DISCREPANCY'))=(received IS NOT NULL)),
 CHECK(state<>'RECEIVED' OR received=quantity),
 CHECK(state<>'DISCREPANCY' OR (received<quantity AND reason IS NOT NULL))
);
CREATE INDEX vendor_open_transfers ON vendor_transfers(workspace_id,created_at);
CREATE TABLE vendor_transfer_movements (
 transfer_id uuid NOT NULL REFERENCES vendor_transfers(id),
 action text NOT NULL CHECK(action IN ('DISPATCH','RECEIVE')),
 lot_id uuid NOT NULL REFERENCES vendor_stock_lots(id),
 qty numeric(30,6) NOT NULL CHECK(qty>0),
 actor_id uuid NOT NULL REFERENCES domain_accounts(id),
 recorded_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(transfer_id,action)
);
CREATE TRIGGER vendor_transfer_movement_guard BEFORE UPDATE OR DELETE ON vendor_transfer_movements
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT 1 FROM vendor_transfers) THEN
  RAISE EXCEPTION 'retain warehouse transfers';
 END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE vendor_transfer_movements,vendor_transfers;
ALTER TABLE vendor_stock_lots DROP CONSTRAINT vendor_stock_lots_workspace_id_id_key;
