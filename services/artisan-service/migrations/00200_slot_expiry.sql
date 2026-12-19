-- +goose Up
CREATE INDEX artisan_slot_expiry ON artisan_service_slots(ends_at,id) WHERE closed_at IS NULL;

-- +goose Down
DROP INDEX artisan_slot_expiry;
