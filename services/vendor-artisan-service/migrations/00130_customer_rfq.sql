-- +goose Up
-- Preserve the local and Business paths. Only a Marketplace delegation can
-- establish the third origin. A buyer cannot exercise staff or award powers.
ALTER TABLE vendor_rfqs DROP CONSTRAINT vendor_rfqs_check2,
 ADD COLUMN marketplace_buyer_id uuid,
 ADD CONSTRAINT vendor_rfqs_origin CHECK (
 (num_nonnulls(business_id,marketplace_buyer_id,source_digest,source_region)=0
 AND num_nonnulls(workspace_id,warehouse_id,created_by)=3)
 OR (num_nonnulls(business_id,marketplace_buyer_id)=1 AND source_digest IS NOT NULL AND length(source_digest)=64
 AND source_region IS NOT NULL AND access IN ('LIMITED','PRIVATE') AND num_nonnulls(workspace_id,warehouse_id,created_by)=0));
CREATE INDEX vendor_customer_requests ON vendor_rfqs(marketplace_buyer_id,id DESC) WHERE marketplace_buyer_id IS NOT NULL;
ALTER TABLE vendor_rfq_invitations ADD COLUMN product_id uuid, ADD COLUMN product_version bigint,
 ADD CHECK ((product_id IS NULL)=(product_version IS NULL)),
 ADD FOREIGN KEY (product_id,product_version) REFERENCES vendor_product_versions(product_id,version);
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM vendor_rfqs WHERE marketplace_buyer_id IS NOT NULL) THEN
   RAISE EXCEPTION 'retain customer request and bid history';
 END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE vendor_rfq_invitations DROP COLUMN product_id,DROP COLUMN product_version;
ALTER TABLE vendor_rfqs DROP CONSTRAINT vendor_rfqs_origin,DROP COLUMN marketplace_buyer_id,
 ADD CONSTRAINT vendor_rfqs_check2 CHECK(
 (business_id IS NULL AND source_digest IS NULL AND source_region IS NULL AND num_nonnulls(workspace_id,warehouse_id,created_by)=3)
 OR (business_id IS NOT NULL AND source_digest IS NOT NULL AND length(source_digest)=64 AND source_region IS NOT NULL
 AND access IN ('LIMITED','PRIVATE') AND num_nonnulls(workspace_id,warehouse_id,created_by)=0));
