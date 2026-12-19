-- +goose Up
CREATE TABLE artisan_service_slots (
 id uuid PRIMARY KEY,
 service_id uuid NOT NULL,
 service_version bigint NOT NULL,
 worker_id uuid NOT NULL REFERENCES domain_accounts(id),
 region text NOT NULL,
 zone text NOT NULL,
 starts_at timestamptz NOT NULL,
 ends_at timestamptz NOT NULL CHECK(ends_at>starts_at),
 closed_at timestamptz,
 FOREIGN KEY(service_id,service_version) REFERENCES artisan_service_versions(service_id,version)
);
CREATE INDEX artisan_worker_calendar ON artisan_service_slots(worker_id,starts_at,ends_at) WHERE closed_at IS NULL;
CREATE INDEX artisan_service_calendar ON artisan_service_slots(service_id,service_version,starts_at) WHERE closed_at IS NULL;
CREATE TABLE artisan_service_bookings (
 id uuid PRIMARY KEY,
 slot_id uuid NOT NULL REFERENCES artisan_service_slots(id),
 buyer_ref uuid NOT NULL,
 snapshot jsonb NOT NULL,
 digest text NOT NULL CHECK(length(digest)=64),
 state text NOT NULL CHECK(state IN ('HELD','EXPIRED','CANCELLED','CONFIRMED')),
 expires_at timestamptz NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 accepted_at timestamptz,
 version bigint NOT NULL DEFAULT 1
);
CREATE UNIQUE INDEX artisan_booking_capacity ON artisan_service_bookings(slot_id) WHERE state IN ('HELD','CONFIRMED');
CREATE INDEX artisan_booking_due ON artisan_service_bookings(expires_at) WHERE state='HELD';
CREATE INDEX artisan_buyer_bookings ON artisan_service_bookings(buyer_ref,id);
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM artisan_service_bookings) THEN RAISE EXCEPTION 'retain service booking commitments'; END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE artisan_service_bookings,artisan_service_slots;
