-- +goose Up
-- These references link two contracts only. Each component keeps its own
-- payment, evidence, cancellation and reconciliation history.
CREATE TABLE provider_operator_hires(
 rental_id uuid PRIMARY KEY REFERENCES vendor_rentals,
 package_id uuid NOT NULL REFERENCES provider_mixed_packages,
 booking_id uuid NOT NULL REFERENCES artisan_service_bookings,
 booking_digest text NOT NULL CHECK(length(booking_digest)=64)
);
CREATE INDEX provider_operator_package_history ON provider_operator_hires(package_id,rental_id);
CREATE TRIGGER operator_hire_immutable BEFORE UPDATE OR DELETE ON provider_operator_hires
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM provider_operator_hires) OR EXISTS(SELECT FROM provider_mixed_packages WHERE snapshot ? 'equipment') THEN
 RAISE EXCEPTION 'retain equipment and operator package agreements';
 END IF;
END $$;
-- +goose StatementEnd
DROP TABLE provider_operator_hires;
