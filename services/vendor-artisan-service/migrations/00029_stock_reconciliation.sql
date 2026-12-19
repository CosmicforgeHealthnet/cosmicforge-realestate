-- +goose Up
CREATE INDEX vendor_movement_lot ON vendor_stock_movements(lot_id,reservation_id);
CREATE INDEX vendor_transfer_movement_lot ON vendor_transfer_movements(lot_id);
CREATE INDEX vendor_all_lot_reservations ON vendor_stock_reservations(lot_id,id);

-- +goose Down
DROP INDEX vendor_all_lot_reservations;
DROP INDEX vendor_transfer_movement_lot;
DROP INDEX vendor_movement_lot;
