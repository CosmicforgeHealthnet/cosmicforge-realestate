-- +goose Up
ALTER TABLE vendor_product_uploads DROP CONSTRAINT vendor_product_uploads_purpose_check,DROP CONSTRAINT visit_photo_scope,
 ADD CHECK(purpose IN ('IMAGE','CERTIFICATION','SAFETY','SERVICE_QUALIFICATION','SERVICE_INSURANCE','SERVICE_SAFETY','SERVICE_BEFORE','SERVICE_AFTER','SERVICE_CHANGE')),
 ADD CONSTRAINT visit_photo_scope CHECK((booking_id IS NOT NULL)=(purpose IN ('SERVICE_BEFORE','SERVICE_AFTER','SERVICE_CHANGE')));
CREATE TABLE artisan_job_changes (
 id uuid PRIMARY KEY,
 booking_id uuid NOT NULL REFERENCES artisan_service_bookings(id),
 version bigint NOT NULL,
 description text NOT NULL,
 addition_minor bigint NOT NULL CHECK(addition_minor>0),
 revised_minor bigint NOT NULL CHECK(revised_minor>addition_minor),
 digest text UNIQUE NOT NULL,
 state text NOT NULL CHECK(state IN ('PENDING','APPROVED','DECLINED','WITHDRAWN')),
 created_at timestamptz NOT NULL DEFAULT now(),
 decision_at timestamptz,
 decision_note text,
 FOREIGN KEY(booking_id,version) REFERENCES artisan_visit_history(booking_id,version) DEFERRABLE INITIALLY DEFERRED,
 CHECK((state='PENDING')=(decision_at IS NULL))
);
CREATE UNIQUE INDEX artisan_change_open ON artisan_job_changes(booking_id) WHERE state='PENDING';
CREATE INDEX artisan_changes_history ON artisan_job_changes(booking_id,version);
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM artisan_job_changes) THEN RAISE EXCEPTION 'retain price amendments'; END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE artisan_job_changes;
ALTER TABLE vendor_product_uploads DROP CONSTRAINT vendor_product_uploads_purpose_check,DROP CONSTRAINT visit_photo_scope,
 ADD CHECK(purpose IN ('IMAGE','CERTIFICATION','SAFETY','SERVICE_QUALIFICATION','SERVICE_INSURANCE','SERVICE_SAFETY','SERVICE_BEFORE','SERVICE_AFTER')),
 ADD CONSTRAINT visit_photo_scope CHECK((booking_id IS NOT NULL)=(purpose IN ('SERVICE_BEFORE','SERVICE_AFTER')));
