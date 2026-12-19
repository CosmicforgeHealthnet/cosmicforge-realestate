-- +goose Up
-- Delays are observations about the current booking version, never a new
-- schedule, extended access grant, amended scope or extra charge.
CREATE TABLE artisan_visit_delays (
 id uuid PRIMARY KEY,
 booking_id uuid NOT NULL REFERENCES artisan_service_bookings(id),
 slot_id uuid NOT NULL REFERENCES artisan_service_slots(id),
 booking_version bigint NOT NULL CHECK(booking_version>0),
 revision bigint NOT NULL CHECK(revision>0),
 reported_by uuid NOT NULL REFERENCES domain_accounts(id),
 assignment_id uuid REFERENCES artisan_crew_assignments(id),
 reason text NOT NULL CHECK(reason IN ('TRAFFIC','PREVIOUS_JOB','WEATHER','TRANSPORT')),
 estimated_arrival timestamptz NOT NULL,
 reported_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 CHECK(estimated_arrival>reported_at),
 UNIQUE(booking_id,slot_id,booking_version,revision)
);
CREATE TRIGGER immutable_visit_delay BEFORE UPDATE OR DELETE ON artisan_visit_delays
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM artisan_visit_delays) THEN
  RAISE EXCEPTION 'retain service delay history';
 END IF;
END $$;
-- +goose StatementEnd
DROP TABLE artisan_visit_delays;
