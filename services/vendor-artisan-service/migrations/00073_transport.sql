-- +goose Up
CREATE TABLE vendor_delivery_requests (
 shipment_id uuid PRIMARY KEY REFERENCES vendor_shipments(id),
 destination_ref uuid NOT NULL,
 region text NOT NULL,
 mode text NOT NULL CHECK(mode IN ('VENDOR','KARRYAM')),
 requested_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE TABLE vendor_transport_jobs (
 id uuid PRIMARY KEY,
 shipment_id uuid NOT NULL UNIQUE REFERENCES vendor_delivery_requests(shipment_id),
 terms jsonb NOT NULL,
 digest text UNIQUE NOT NULL,
 state text NOT NULL CHECK(state IN ('QUOTING','QUOTED','BOOKING','BOOKED','DISPATCHED','DELIVERED','CANCELLING','CANCELLED','FAILED')),
 fee_minor bigint CHECK(fee_minor>=0),
 quote_ref uuid UNIQUE,
 quote_expiry timestamptz,
 job_ref uuid UNIQUE,
 proof_ref uuid UNIQUE,
 explanation text,
 remote_version bigint NOT NULL DEFAULT 0,
 version bigint NOT NULL DEFAULT 1,
 next_attempt timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 CHECK(state<>'DELIVERED' OR proof_ref IS NOT NULL)
);
CREATE INDEX vendor_transport_poll ON vendor_transport_jobs(next_attempt) WHERE state IN ('QUOTING','BOOKING','BOOKED','DISPATCHED','CANCELLING');
CREATE TABLE vendor_transport_history (
 job_id uuid NOT NULL REFERENCES vendor_transport_jobs(id),
 version bigint NOT NULL,
 state text NOT NULL,
 recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(job_id,version)
);
CREATE TRIGGER transport_history_fixed BEFORE UPDATE OR DELETE ON vendor_transport_history FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM vendor_delivery_requests) THEN RAISE EXCEPTION 'retain buyer delivery authorizations'; END IF;
END $$;
-- +goose StatementEnd
DROP TABLE vendor_transport_history,vendor_transport_jobs,vendor_delivery_requests;
