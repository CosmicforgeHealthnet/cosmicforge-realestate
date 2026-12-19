-- +goose Up
ALTER TABLE vendor_product_uploads DROP CONSTRAINT vendor_product_uploads_purpose_check, DROP CONSTRAINT visit_photo_scope,
 ADD CHECK(purpose IN ('IMAGE','CERTIFICATION','SAFETY','SERVICE_QUALIFICATION','SERVICE_INSURANCE','SERVICE_SAFETY','SERVICE_BEFORE','SERVICE_DURING','SERVICE_AFTER','SERVICE_CHANGE','PROFILE_IMAGE','SERVICE_PROFILE_IMAGE')),
 ADD CONSTRAINT visit_photo_scope CHECK((booking_id IS NOT NULL)=(purpose IN ('SERVICE_BEFORE','SERVICE_DURING','SERVICE_AFTER','SERVICE_CHANGE')));

CREATE TABLE artisan_visit_work (
 booking_id uuid NOT NULL,
 version bigint NOT NULL,
 report jsonb NOT NULL CHECK(jsonb_typeof(report)='object'),
 PRIMARY KEY(booking_id,version),
 FOREIGN KEY(booking_id,version) REFERENCES artisan_visit_history(booking_id,version)
);
CREATE TRIGGER artisan_visit_work_fixed BEFORE UPDATE OR DELETE ON artisan_visit_work
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();

CREATE TABLE artisan_job_certificates (
 id uuid PRIMARY KEY,
 booking_id uuid UNIQUE NOT NULL,
 acceptance_version bigint NOT NULL,
 booking_digest text NOT NULL CHECK(length(booking_digest)=64),
 report_digest text NOT NULL CHECK(length(report_digest)=64),
 accepted_by_domain text NOT NULL,
 issued_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 FOREIGN KEY(booking_id,acceptance_version) REFERENCES artisan_visit_history(booking_id,version)
);
CREATE TRIGGER artisan_job_certificate_fixed BEFORE UPDATE OR DELETE ON artisan_job_certificates
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM artisan_visit_work) OR EXISTS(SELECT FROM artisan_job_certificates)
 THEN RAISE EXCEPTION 'retain work reports and completion records'; END IF;
END $$;
-- +goose StatementEnd
DROP TABLE artisan_job_certificates, artisan_visit_work;
ALTER TABLE vendor_product_uploads DROP CONSTRAINT vendor_product_uploads_purpose_check, DROP CONSTRAINT visit_photo_scope,
 ADD CHECK(purpose IN ('IMAGE','CERTIFICATION','SAFETY','SERVICE_QUALIFICATION','SERVICE_INSURANCE','SERVICE_SAFETY','SERVICE_BEFORE','SERVICE_AFTER','SERVICE_CHANGE','PROFILE_IMAGE','SERVICE_PROFILE_IMAGE')),
 ADD CONSTRAINT visit_photo_scope CHECK((booking_id IS NOT NULL)=(purpose IN ('SERVICE_BEFORE','SERVICE_AFTER','SERVICE_CHANGE')));
