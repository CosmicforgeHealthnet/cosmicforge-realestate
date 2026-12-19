-- +goose Up
-- An external RFQ has a signed source authority instead of a fabricated
-- local buyer membership. All existing local buyer constraints remain intact.
ALTER TABLE vendor_rfqs ALTER COLUMN workspace_id DROP NOT NULL,ALTER COLUMN warehouse_id DROP NOT NULL,ALTER COLUMN created_by DROP NOT NULL,
 ADD COLUMN business_id uuid,
 ADD COLUMN source_digest text,
 ADD COLUMN source_region text,
 ADD CHECK(
 (business_id IS NULL AND source_digest IS NULL AND source_region IS NULL AND num_nonnulls(workspace_id,warehouse_id,created_by)=3)
 OR (business_id IS NOT NULL AND source_digest IS NOT NULL AND length(source_digest)=64 AND source_region IS NOT NULL
 AND access IN ('LIMITED','PRIVATE') AND num_nonnulls(workspace_id,warehouse_id,created_by)=0));
CREATE TABLE vendor_business_awards (
 order_id uuid PRIMARY KEY REFERENCES managed_supply_requests(id),
 line_id uuid NOT NULL REFERENCES vendor_rfq_lines(id),
 bid_id uuid NOT NULL UNIQUE,
 bid_version bigint NOT NULL,
 approved_digest text NOT NULL CHECK(length(approved_digest)=64),
 qty numeric(30,6) NOT NULL CHECK(qty>0),
 amount_minor bigint NOT NULL CHECK(amount_minor>0),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 FOREIGN KEY(bid_id,bid_version) REFERENCES vendor_bid_versions(bid_id,version)
);
CREATE TRIGGER fixed_business_award BEFORE UPDATE OR DELETE ON vendor_business_awards
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM vendor_rfqs WHERE business_id IS NOT NULL) THEN RAISE EXCEPTION 'retain signed procurement approvals'; END IF;
END $$;
-- +goose StatementEnd
DROP TABLE vendor_business_awards;
ALTER TABLE vendor_rfqs DROP COLUMN business_id,DROP COLUMN source_digest,DROP COLUMN source_region,
 ALTER COLUMN workspace_id SET NOT NULL,ALTER COLUMN warehouse_id SET NOT NULL,ALTER COLUMN created_by SET NOT NULL;
