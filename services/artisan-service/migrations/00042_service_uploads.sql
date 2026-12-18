-- +goose Up
ALTER TABLE vendor_product_uploads DROP CONSTRAINT vendor_product_uploads_purpose_check,
 ADD CHECK(purpose IN ('IMAGE','CERTIFICATION','SAFETY','SERVICE_QUALIFICATION','SERVICE_INSURANCE','SERVICE_SAFETY'));
-- +goose Down
ALTER TABLE vendor_product_uploads DROP CONSTRAINT vendor_product_uploads_purpose_check,
 ADD CHECK(purpose IN ('IMAGE','CERTIFICATION','SAFETY'));
