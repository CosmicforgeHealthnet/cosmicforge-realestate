-- +goose Up
-- Media records signed grants. This receipt binds them to the exact review.
CREATE TABLE vendor_moderation_downloads (
 id uuid PRIMARY KEY,
 admin_case_id uuid NOT NULL REFERENCES vendor_publication_reviews(admin_case_id),
 case_version bigint NOT NULL CHECK(case_version>0),
 reviewer_id uuid NOT NULL,
 media_id uuid NOT NULL REFERENCES vendor_product_uploads(media_id),
 purpose text NOT NULL CHECK(purpose IN ('SAFETY','CERTIFICATION','INSPECTION')),
 product_id uuid NOT NULL,
 revision bigint NOT NULL,
 review_digest text NOT NULL CHECK(length(review_digest)=64),
 granted_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 expires_at timestamptz NOT NULL,
 FOREIGN KEY(product_id,revision) REFERENCES vendor_publication_reviews(product_id,version),
 CHECK(expires_at>granted_at)
);
CREATE INDEX vendor_moderation_download_case ON vendor_moderation_downloads(admin_case_id,case_version);
CREATE TRIGGER moderation_download_history BEFORE UPDATE OR DELETE ON vendor_moderation_downloads
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM vendor_moderation_downloads) THEN RAISE EXCEPTION 'retain review receipts'; END IF;
END $$;
-- +goose StatementEnd
DROP TABLE vendor_moderation_downloads;
