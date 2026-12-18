-- +goose Up
-- The original transfer and return trail is lot based. Its serial and
-- acquisition cost must still identify the same item after handover.
CREATE TRIGGER vendor_lot_identity BEFORE UPDATE OF batch,serial,serial_origin,unit_cost_minor,cost_currency
 ON vendor_stock_lots FOR EACH ROW
 WHEN (ROW(OLD.batch,OLD.serial,OLD.serial_origin,OLD.unit_cost_minor,OLD.cost_currency)
 IS DISTINCT FROM ROW(NEW.batch,NEW.serial,NEW.serial_origin,NEW.unit_cost_minor,NEW.cost_currency))
 EXECUTE FUNCTION vendor_stock_immutable();

-- Physical adjustments affect stock but are never sales. A customer-owned
-- custom receipt leaves the ledger at handover, outside available inventory.
CREATE OR REPLACE VIEW provider_inventory_history AS
SELECT lot_id,created_at observed_at,CASE WHEN action='RECEIVE' THEN qty ELSE -qty END delta,
 CASE WHEN action='HANDOVER' THEN qty WHEN action='RECEIVE' AND return_id IS NOT NULL THEN -qty ELSE 0 END sold FROM vendor_stock_movements WHERE action IN ('RECEIVE','HANDOVER','CONSUME','REPLACE')
UNION ALL SELECT lot_id,recorded_at,CASE WHEN action='DISPATCH' THEN -qty ELSE qty END,0 FROM vendor_transfer_movements
UNION ALL SELECT m.lot_id,CASE WHEN m.action='SALE' THEN p.occurred_at ELSE a.created_at END,
 CASE WHEN m.action='SALE' THEN -m.qty ELSE m.qty END,CASE WHEN m.action='SALE' THEN m.qty ELSE -m.qty END
 FROM vendor_pos_movements m JOIN vendor_pos_receipts p ON p.id=m.receipt_id LEFT JOIN vendor_pos_adjustments a ON a.receipt_id=p.id
UNION ALL SELECT b.lot_id,o.dispatched_at,-b.qty,b.qty FROM project_supply_orders o JOIN project_supply_offers b ON o.offer_id=b.id WHERE o.dispatched_at IS NOT NULL
UNION ALL SELECT c.lot_id,a.reviewed_at,a.delta,0 FROM vendor_stock_adjustments a JOIN vendor_stock_counts c ON c.id=a.count_id WHERE a.decision='APPROVE'
UNION ALL SELECT lot_id,received_at,-qty,0 FROM vendor_factory_deliveries;

-- +goose Down
DROP TRIGGER vendor_lot_identity ON vendor_stock_lots;
CREATE OR REPLACE VIEW provider_inventory_history AS
SELECT lot_id,created_at observed_at,CASE WHEN action='RECEIVE' THEN qty ELSE -qty END delta,
 CASE WHEN action='HANDOVER' THEN qty WHEN action='RECEIVE' AND return_id IS NOT NULL THEN -qty ELSE 0 END sold FROM vendor_stock_movements WHERE action IN ('RECEIVE','HANDOVER','CONSUME','REPLACE')
UNION ALL SELECT lot_id,recorded_at,CASE WHEN action='DISPATCH' THEN -qty ELSE qty END,0 FROM vendor_transfer_movements
UNION ALL SELECT m.lot_id,CASE WHEN m.action='SALE' THEN p.occurred_at ELSE a.created_at END,
 CASE WHEN m.action='SALE' THEN -m.qty ELSE m.qty END,CASE WHEN m.action='SALE' THEN m.qty ELSE -m.qty END
 FROM vendor_pos_movements m JOIN vendor_pos_receipts p ON p.id=m.receipt_id LEFT JOIN vendor_pos_adjustments a ON a.receipt_id=p.id
UNION ALL SELECT b.lot_id,o.dispatched_at,-b.qty,b.qty FROM project_supply_orders o JOIN project_supply_offers b ON o.offer_id=b.id WHERE o.dispatched_at IS NOT NULL;
