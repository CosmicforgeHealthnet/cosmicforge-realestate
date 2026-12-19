-- +goose Up
-- Existing corporate supplier records have no inferred retention deadline.
-- Relationships may expire independently of statutory procurement records.
ALTER TABLE vendor_supplier_profiles
 ALTER COLUMN label DROP NOT NULL,ALTER COLUMN reference DROP NOT NULL,
 ADD COLUMN version bigint NOT NULL DEFAULT 1 CHECK(version>0),
 ADD COLUMN retain_until timestamptz,
 ADD COLUMN erased_at timestamptz,
 ADD COLUMN preservation_ref uuid,
 ADD CONSTRAINT supplier_privacy_consistent CHECK(
   (erased_at IS NULL AND label IS NOT NULL AND reference IS NOT NULL) OR
   (erased_at IS NOT NULL AND label IS NULL AND reference IS NULL AND preservation_ref IS NULL));
CREATE INDEX supplier_privacy_expiry ON vendor_supplier_profiles(retain_until,id)
 WHERE retain_until IS NOT NULL AND erased_at IS NULL AND preservation_ref IS NULL;
CREATE TABLE vendor_supplier_exports (
 id uuid PRIMARY KEY,
 supplier_id uuid NOT NULL REFERENCES vendor_supplier_profiles(id),
 version bigint NOT NULL,
 requested_by uuid NOT NULL REFERENCES domain_accounts(id),
 session_id uuid NOT NULL,
 valid_until timestamptz NOT NULL
);
CREATE INDEX supplier_exports_due ON vendor_supplier_exports(valid_until);
CREATE INDEX supplier_exports_profile ON vendor_supplier_exports(supplier_id);
CREATE INDEX supplier_orders_by_profile ON vendor_supplier_bids(supplier_id,id) WHERE supplier_id IS NOT NULL;
ALTER VIEW provider_open_commitments RENAME TO provider_before_supplier_privacy;
CREATE VIEW provider_open_commitments AS
 SELECT * FROM provider_before_supplier_privacy
 UNION SELECT workspace_id,'VENDOR','LEGAL_HOLD',id FROM vendor_supplier_profiles WHERE preservation_ref IS NOT NULL;
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM vendor_supplier_profiles WHERE version<>1 OR retain_until IS NOT NULL OR preservation_ref IS NOT NULL)
 OR EXISTS(SELECT FROM vendor_supplier_exports) THEN RAISE EXCEPTION 'retain supplier privacy history'; END IF;
END $$;
-- +goose StatementEnd
DROP VIEW provider_open_commitments;
ALTER VIEW provider_before_supplier_privacy RENAME TO provider_open_commitments;
DROP TABLE vendor_supplier_exports;
DROP INDEX supplier_orders_by_profile;
ALTER TABLE vendor_supplier_profiles DROP CONSTRAINT supplier_privacy_consistent,
 DROP COLUMN preservation_ref,DROP COLUMN erased_at,DROP COLUMN retain_until,DROP COLUMN version,
 ALTER COLUMN label SET NOT NULL,ALTER COLUMN reference SET NOT NULL;
