-- +goose Up
-- The root booking remains the signed agreement. Never regenerate the
-- original schedule or derive new dates from a mutable account time zone.
CREATE TABLE artisan_service_contracts (
 id uuid PRIMARY KEY REFERENCES artisan_service_bookings(id),
 state text NOT NULL CHECK(state IN ('ACTIVE','PAUSED','TERMINATED')),
 version bigint NOT NULL DEFAULT 1 CHECK(version>0),
 previous_id uuid UNIQUE REFERENCES artisan_service_contracts(id) CHECK(previous_id<>id),
 updated_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
INSERT INTO artisan_service_contracts(id,state)
 SELECT b.id,CASE WHEN EXISTS(SELECT FROM artisan_service_bookings v WHERE v.contract_id=b.id AND v.state='CANCELLED')
 THEN 'TERMINATED' ELSE 'ACTIVE' END FROM artisan_service_bookings b
 WHERE b.contract_id=b.id AND b.accepted_at IS NOT NULL;
CREATE TABLE artisan_contract_history (
 contract_id uuid REFERENCES artisan_service_contracts(id),
 version bigint NOT NULL,
 action text NOT NULL CHECK(action IN ('ACCEPT','PAUSE','RESUME','TERMINATE','RENEW')),
 actor_ref uuid NOT NULL,
 detail text NOT NULL,
 recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(contract_id,version)
);
CREATE TRIGGER contract_history_fixed BEFORE UPDATE OR DELETE ON artisan_contract_history FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
CREATE TABLE artisan_occurrence_alerts (
 booking_id uuid NOT NULL REFERENCES artisan_service_bookings(id),
 slot_id uuid NOT NULL REFERENCES artisan_service_slots(id),
 kind text NOT NULL CHECK(kind IN ('DUE','MISSED','SUSPENDED')),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(booking_id,slot_id,kind)
);
CREATE INDEX artisan_schedule_alerts ON artisan_service_bookings(slot_id,contract_id) WHERE contract_id IS NOT NULL AND state='CONFIRMED' AND visit_state='SCHEDULED';
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM artisan_contract_history) OR EXISTS(SELECT FROM artisan_occurrence_alerts) THEN RAISE EXCEPTION 'retain service schedule records'; END IF;
END $$;
-- +goose StatementEnd
DROP INDEX artisan_schedule_alerts;
DROP TABLE artisan_occurrence_alerts,artisan_contract_history,artisan_service_contracts;
