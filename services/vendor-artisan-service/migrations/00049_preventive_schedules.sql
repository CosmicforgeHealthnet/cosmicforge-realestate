-- +goose Up
ALTER TABLE artisan_service_slots
 ADD COLUMN series_id uuid REFERENCES artisan_service_slots(id),
 ADD COLUMN occurrence integer,
 ADD COLUMN schedule jsonb,
 ADD CHECK ((series_id IS NULL AND occurrence IS NULL AND schedule IS NULL) OR
 (series_id IS NOT NULL AND occurrence IS NOT NULL AND occurrence BETWEEN 1 AND 52 AND schedule IS NOT NULL AND (occurrence=1)=(series_id=id))),
 ADD UNIQUE(series_id,occurrence);
ALTER TABLE artisan_service_bookings ADD COLUMN contract_id uuid REFERENCES artisan_service_bookings(id);
CREATE INDEX artisan_contract_visits ON artisan_service_bookings(contract_id) WHERE contract_id IS NOT NULL;
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM artisan_service_slots WHERE series_id IS NOT NULL) THEN RAISE EXCEPTION 'retain scheduled occurrences'; END IF;
END
$$;
-- +goose StatementEnd
ALTER TABLE artisan_service_bookings DROP COLUMN contract_id;
ALTER TABLE artisan_service_slots DROP COLUMN series_id,DROP COLUMN occurrence,DROP COLUMN schedule;
