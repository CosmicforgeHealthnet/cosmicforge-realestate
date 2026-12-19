-- +goose Up
-- Association only. The original labour and every dated follow-up keep
-- their own acceptance, invoice, release and refund evidence.
CREATE TABLE provider_package_maintenance(
 quote_id uuid PRIMARY KEY REFERENCES provider_mixed_checkouts,
 contract_id uuid NOT NULL UNIQUE REFERENCES artisan_contract_approvals,
 accepted_by uuid NOT NULL,
 accepted_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE TRIGGER package_maintenance_fixed BEFORE UPDATE OR DELETE ON provider_package_maintenance
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM provider_package_maintenance) OR EXISTS(SELECT FROM provider_mixed_packages WHERE snapshot->>'dependency'='COLLECT_BEFORE_MAINTENANCE') THEN
 RAISE EXCEPTION 'retain maintenance agreements';
 END IF;
END $$;
-- +goose StatementEnd
DROP TABLE provider_package_maintenance;
