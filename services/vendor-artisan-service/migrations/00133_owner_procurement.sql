-- +goose Up
ALTER TABLE vendor_rfqs DROP CONSTRAINT vendor_rfqs_origin,
 ADD COLUMN owner_account_id uuid,
 ADD CONSTRAINT vendor_rfqs_origin CHECK (
 (num_nonnulls(business_id,marketplace_buyer_id,owner_account_id,source_digest,source_region)=0
 AND num_nonnulls(workspace_id,warehouse_id,created_by)=3)
 OR (num_nonnulls(business_id,marketplace_buyer_id,owner_account_id)=1 AND source_digest IS NOT NULL AND length(source_digest)=64
 AND source_region IS NOT NULL AND access IN ('LIMITED','PRIVATE') AND num_nonnulls(workspace_id,warehouse_id,created_by)=0));
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM vendor_rfqs WHERE owner_account_id IS NOT NULL) THEN RAISE EXCEPTION 'retain owner procurement history'; END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE vendor_rfqs DROP CONSTRAINT vendor_rfqs_origin,DROP COLUMN owner_account_id,
 ADD CONSTRAINT vendor_rfqs_origin CHECK (
 (num_nonnulls(business_id,marketplace_buyer_id,source_digest,source_region)=0
 AND num_nonnulls(workspace_id,warehouse_id,created_by)=3)
 OR (num_nonnulls(business_id,marketplace_buyer_id)=1 AND source_digest IS NOT NULL AND length(source_digest)=64
 AND source_region IS NOT NULL AND access IN ('LIMITED','PRIVATE') AND num_nonnulls(workspace_id,warehouse_id,created_by)=0));
