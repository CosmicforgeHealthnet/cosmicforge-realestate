-- +goose Up
ALTER TABLE vendor_product_uploads DROP CONSTRAINT vendor_product_uploads_purpose_check,
 ADD CHECK(purpose IN ('IMAGE','CERTIFICATION','SAFETY','SERVICE_QUALIFICATION','SERVICE_INSURANCE','SERVICE_SAFETY','SERVICE_BEFORE','SERVICE_AFTER','SERVICE_CHANGE','PROFILE_IMAGE','SERVICE_PROFILE_IMAGE'));

-- +goose Down
-- A populated upload prevents loss of its purpose and requires the newer schema.
ALTER TABLE vendor_product_uploads DROP CONSTRAINT vendor_product_uploads_purpose_check,
 ADD CHECK(purpose IN ('IMAGE','CERTIFICATION','SAFETY','SERVICE_QUALIFICATION','SERVICE_INSURANCE','SERVICE_SAFETY','SERVICE_BEFORE','SERVICE_AFTER','SERVICE_CHANGE'));
