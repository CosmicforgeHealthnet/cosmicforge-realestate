-- +goose Up
-- A published time proposes named shifts. Only acceptance consumes them via
-- artisan_crew_assignments. Never expose these private IDs in public offers.
CREATE TABLE artisan_slot_rosters (
 slot_id uuid NOT NULL REFERENCES artisan_service_slots(id),
 position integer NOT NULL CHECK(position BETWEEN 1 AND 20),
 shift_id uuid NOT NULL REFERENCES artisan_worker_shifts(id),
 PRIMARY KEY(slot_id,position),
 UNIQUE(slot_id,shift_id)
);
CREATE TRIGGER immutable_slot_roster BEFORE UPDATE OR DELETE ON artisan_slot_rosters
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM artisan_slot_rosters) THEN RAISE EXCEPTION 'retain scheduled worker evidence'; END IF;
END $$;
-- +goose StatementEnd
DROP TABLE artisan_slot_rosters;
