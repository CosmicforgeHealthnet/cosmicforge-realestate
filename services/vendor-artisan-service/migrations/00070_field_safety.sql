-- +goose Up
CREATE TABLE artisan_safety_checks (
 id uuid PRIMARY KEY,
 booking_id uuid NOT NULL REFERENCES artisan_service_bookings(id),
 slot_id uuid NOT NULL REFERENCES artisan_service_slots(id),
 actor_id uuid NOT NULL REFERENCES domain_accounts(id),
 version bigint NOT NULL,
 ppe boolean NOT NULL,
 isolated boolean NOT NULL,
 permitted boolean NOT NULL,
 checked_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 CHECK(ppe AND isolated AND permitted),
 UNIQUE(booking_id,slot_id,actor_id,version)
);
CREATE TABLE artisan_work_stops (
 id uuid PRIMARY KEY,
 booking_id uuid NOT NULL REFERENCES artisan_service_bookings(id),
 incident_id uuid UNIQUE REFERENCES provider_incidents(id),
 actor_id uuid NOT NULL,
 reason text NOT NULL,
 reported_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 reviewed_by uuid REFERENCES domain_accounts(id),
 resolution text,
 cleared_at timestamptz,
 CHECK((cleared_at IS NULL)=(reviewed_by IS NULL) AND (cleared_at IS NULL)=(resolution IS NULL))
);
CREATE INDEX artisan_unresolved_stops ON artisan_work_stops(booking_id) WHERE cleared_at IS NULL;

CREATE TABLE artisan_field_grants (
 id uuid PRIMARY KEY,
 booking_id uuid NOT NULL REFERENCES artisan_service_bookings(id),
 slot_id uuid NOT NULL REFERENCES artisan_service_slots(id),
 actor_id uuid NOT NULL REFERENCES domain_accounts(id),
 assignment_id uuid REFERENCES artisan_crew_assignments(id),
 version bigint NOT NULL,
 device_id uuid NOT NULL,
 issued_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 expires_at timestamptz NOT NULL,
 revoked_at timestamptz,
 CHECK(expires_at>issued_at)
);
CREATE INDEX artisan_grant_expiry ON artisan_field_grants(expires_at) WHERE revoked_at IS NULL;
CREATE INDEX artisan_grant_booking ON artisan_field_grants(booking_id) WHERE revoked_at IS NULL;
CREATE TABLE artisan_field_records (
 id uuid PRIMARY KEY,
 grant_id uuid NOT NULL REFERENCES artisan_field_grants(id),
 device_id uuid NOT NULL,
 actor_id uuid NOT NULL REFERENCES domain_accounts(id),
 operation_id uuid NOT NULL,
 digest text NOT NULL,
 observed_at timestamptz NOT NULL,
 kind text NOT NULL CHECK(kind IN ('PROGRESS','TIME','CHECKLIST','EVIDENCE')),
 detail text NOT NULL,
 media_id uuid REFERENCES vendor_product_uploads(media_id),
 status text NOT NULL CHECK(status IN ('RECORDED','CONFLICT','ACKNOWLEDGED','DISMISSED')),
 reconciled_by uuid REFERENCES domain_accounts(id),
 reason text,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 UNIQUE(actor_id,device_id,operation_id),
 CHECK((kind='EVIDENCE')=(media_id IS NOT NULL))
);
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM artisan_field_grants) OR EXISTS(SELECT FROM artisan_work_stops) OR EXISTS(SELECT FROM artisan_safety_checks) THEN
 RAISE EXCEPTION 'retain safety and offline audit records'; END IF;
END $$;
-- +goose StatementEnd
DROP TABLE artisan_field_records,artisan_field_grants,artisan_work_stops,artisan_safety_checks;
