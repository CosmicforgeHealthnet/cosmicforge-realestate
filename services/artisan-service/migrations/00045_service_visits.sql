-- +goose Up
ALTER TABLE artisan_service_bookings
 ADD COLUMN visit_state text NOT NULL DEFAULT 'SCHEDULED' CHECK(visit_state IN ('SCHEDULED','CHECKED_IN','WORKING','PAUSED','SUBMITTED','REWORK','COMPLETED','ACCESS_DENIED','NO_SHOW')),
 ADD COLUMN report_digest text;
CREATE TABLE artisan_visit_codes (
 digest text PRIMARY KEY,
 booking_id uuid NOT NULL REFERENCES artisan_service_bookings(id),
 expires_at timestamptz NOT NULL,
 revoked_at timestamptz,
 used_at timestamptz,
 CHECK(revoked_at IS NULL OR used_at IS NULL)
);
CREATE UNIQUE INDEX artisan_visit_active_code ON artisan_visit_codes(booking_id) WHERE revoked_at IS NULL AND used_at IS NULL;
CREATE TABLE artisan_visit_history (
 booking_id uuid NOT NULL REFERENCES artisan_service_bookings(id),
 version bigint NOT NULL,
 state text NOT NULL,
 action text NOT NULL,
 detail text NOT NULL,
 actor_domain text NOT NULL,
 actor_ref uuid NOT NULL,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 digest text,
 PRIMARY KEY(booking_id,version)
);
CREATE TRIGGER artisan_visit_history_guard BEFORE UPDATE OR DELETE ON artisan_visit_history
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
ALTER TABLE vendor_product_uploads DROP CONSTRAINT vendor_product_uploads_purpose_check,
 ADD COLUMN booking_id uuid REFERENCES artisan_service_bookings(id),
 ADD CHECK(purpose IN ('IMAGE','CERTIFICATION','SAFETY','SERVICE_QUALIFICATION','SERVICE_INSURANCE','SERVICE_SAFETY','SERVICE_BEFORE','SERVICE_AFTER')),
 ADD CONSTRAINT visit_photo_scope CHECK((booking_id IS NOT NULL)=(purpose IN ('SERVICE_BEFORE','SERVICE_AFTER')));
CREATE TABLE artisan_visit_evidence (
 media_id uuid PRIMARY KEY REFERENCES vendor_product_uploads(media_id),
 booking_id uuid NOT NULL,
 version bigint NOT NULL,
 FOREIGN KEY(booking_id,version) REFERENCES artisan_visit_history(booking_id,version)
);
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM artisan_visit_history) THEN RAISE EXCEPTION 'retain work evidence'; END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE artisan_visit_evidence,artisan_visit_history,artisan_visit_codes;
ALTER TABLE artisan_service_bookings DROP COLUMN visit_state,DROP COLUMN report_digest;
ALTER TABLE vendor_product_uploads DROP COLUMN booking_id,DROP CONSTRAINT vendor_product_uploads_purpose_check,
 ADD CHECK(purpose IN ('IMAGE','CERTIFICATION','SAFETY','SERVICE_QUALIFICATION','SERVICE_INSURANCE','SERVICE_SAFETY'));
