-- +goose Up
CREATE TABLE artisan_return_visits (
 booking_id uuid NOT NULL REFERENCES artisan_service_bookings(id),
 version bigint NOT NULL,
 prior_slot uuid NOT NULL REFERENCES artisan_service_slots(id),
 replacement_slot uuid UNIQUE REFERENCES artisan_service_slots(id),
 starts_at timestamptz NOT NULL,
 ends_at timestamptz NOT NULL CHECK(ends_at>starts_at),
 digest text UNIQUE NOT NULL,
 state text NOT NULL CHECK(state IN ('PENDING','ACCEPTED','DECLINED','SUPERSEDED')),
 PRIMARY KEY(booking_id,version),
 CHECK((state='ACCEPTED')=(replacement_slot IS NOT NULL))
);
CREATE UNIQUE INDEX artisan_return_pending ON artisan_return_visits(booking_id) WHERE state='PENDING';
ALTER TABLE artisan_arrival_reports ADD COLUMN slot_id uuid REFERENCES artisan_service_slots(id);
ALTER TABLE artisan_arrival_reports DISABLE TRIGGER artisan_arrival_guard;
UPDATE artisan_arrival_reports r SET slot_id=b.slot_id FROM artisan_service_bookings b WHERE b.id=r.booking_id;
ALTER TABLE artisan_arrival_reports ENABLE TRIGGER artisan_arrival_guard;
ALTER TABLE artisan_arrival_reports DROP CONSTRAINT artisan_arrival_reports_pkey,ADD PRIMARY KEY(booking_id,slot_id);
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM artisan_return_visits) THEN RAISE EXCEPTION 'retain service recovery history'; END IF;
END
$$;
-- +goose StatementEnd
ALTER TABLE artisan_arrival_reports DROP COLUMN slot_id,ADD PRIMARY KEY(booking_id);
DROP TABLE artisan_return_visits;
