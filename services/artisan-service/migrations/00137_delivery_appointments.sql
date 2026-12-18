-- +goose Up
-- Responsibility and time commitments stay with the immutable request.
-- Site access instructions have a shorter lifetime and separate authority.
ALTER TABLE vendor_delivery_requests ADD COLUMN appointment jsonb,
 ADD CONSTRAINT delivery_appointment_terms CHECK (appointment IS NULL OR
 (appointment ?& ARRAY['starts_at','ends_at','loading_by','unloading_by','fee_payer']
 AND appointment->>'fee_payer'='VENDOR' AND NOT (appointment ? 'instructions')
 AND (appointment->>'starts_at')::timestamptz < (appointment->>'ends_at')::timestamptz));
CREATE TABLE vendor_delivery_instructions (
 shipment_id uuid PRIMARY KEY REFERENCES vendor_delivery_requests(shipment_id),
 instructions text NOT NULL CHECK(length(instructions) BETWEEN 3 AND 500),
 consent_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 expires_at timestamptz NOT NULL CHECK(expires_at>consent_at AND expires_at<=consent_at+interval '30 days')
);
CREATE INDEX vendor_delivery_instructions_expiry ON vendor_delivery_instructions(expires_at);
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM vendor_delivery_requests WHERE appointment IS NOT NULL) THEN RAISE EXCEPTION 'retain delivery appointment commitments'; END IF;
END $$;
-- +goose StatementEnd
DROP TABLE vendor_delivery_instructions;
ALTER TABLE vendor_delivery_requests DROP COLUMN appointment;
