-- +goose Up
-- The approved slot owns the private roster. The mixed quote pins its
-- digest without replicating names or identifiers into customer data.
CREATE TABLE provider_package_crews (
 quote_id uuid PRIMARY KEY REFERENCES provider_mixed_checkouts(quote_id),
 slot_id uuid NOT NULL REFERENCES artisan_service_slots(id),
 crew_size int NOT NULL CHECK(crew_size BETWEEN 2 AND 20),
 roster_digest text NOT NULL CHECK(roster_digest ~ '^[0-9a-f]{64}$')
);
CREATE TRIGGER package_crews_fixed BEFORE UPDATE OR DELETE ON provider_package_crews
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM provider_package_crews) THEN
  RAISE EXCEPTION 'retain package crew commitments';
 END IF;
END $$;
-- +goose StatementEnd
DROP TABLE provider_package_crews;
