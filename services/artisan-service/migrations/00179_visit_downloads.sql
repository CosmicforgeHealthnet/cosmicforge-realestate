-- +goose Up
-- Record the source grant and immutable media reference. No storage keys
-- or bearer links belong in provider-side history.
CREATE TABLE artisan_visit_downloads (
 id uuid PRIMARY KEY,
 booking_id uuid NOT NULL REFERENCES artisan_service_bookings(id),
 media_id uuid NOT NULL,
 access_scope text NOT NULL CHECK(access_scope IN ('BUYER','TRIAGE','MANAGED','INSPECTOR','PROJECT_SOURCE')),
 caller_service text NOT NULL CHECK(length(caller_service)>0),
 actor_ref uuid,
 grant_ref uuid,
 evidence_version bigint NOT NULL CHECK(evidence_version>0),
 report_digest text CHECK(report_digest ~ '^[0-9a-f]{64}$'),
 file_index int NOT NULL CHECK(file_index>=0),
 granted_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 expires_at timestamptz NOT NULL CHECK(expires_at>granted_at),
 CHECK (actor_ref IS NOT NULL OR (access_scope='PROJECT_SOURCE' AND grant_ref IS NOT NULL)),
 CHECK ((access_scope IN ('MANAGED','INSPECTOR','PROJECT_SOURCE'))=(grant_ref IS NOT NULL AND report_digest IS NOT NULL))
);
CREATE INDEX artisan_visit_download_history ON artisan_visit_downloads(booking_id,evidence_version,granted_at);
CREATE TRIGGER visit_download_history BEFORE UPDATE OR DELETE ON artisan_visit_downloads
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM artisan_visit_downloads) THEN RAISE EXCEPTION 'retain visit access history'; END IF;
END $$;
-- +goose StatementEnd
DROP TABLE artisan_visit_downloads;
