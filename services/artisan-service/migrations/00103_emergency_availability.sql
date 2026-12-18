-- +goose Up
-- Timed dispatch is separate from signed listing revisions and booked work.
CREATE TABLE artisan_dispatch_windows (
 service_id uuid NOT NULL,
 version bigint NOT NULL CHECK(version>0),
 service_version bigint NOT NULL,
 created_by uuid NOT NULL REFERENCES domain_accounts(id),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 state text NOT NULL CHECK(state IN ('AVAILABLE','PAUSED')),
 regions text[] NOT NULL,
 starts_at timestamptz,
 ends_at timestamptz,
 PRIMARY KEY(service_id,version),
 FOREIGN KEY(service_id,service_version) REFERENCES artisan_service_versions(service_id,version),
 CHECK((state='PAUSED' AND cardinality(regions)=0 AND starts_at IS NULL AND ends_at IS NULL) OR
       (state='AVAILABLE' AND cardinality(regions) BETWEEN 1 AND 50 AND starts_at IS NOT NULL AND ends_at IS NOT NULL
        AND ends_at>starts_at AND ends_at<=starts_at+interval '168 hours'))
);
CREATE TRIGGER artisan_dispatch_fixed BEFORE UPDATE OR DELETE ON artisan_dispatch_windows
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
CREATE VIEW artisan_dispatch_current AS
 SELECT DISTINCT ON(service_id) service_id,version,service_version,state,regions,starts_at,ends_at
 FROM artisan_dispatch_windows ORDER BY service_id,version DESC;

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM artisan_dispatch_windows) THEN
  RAISE EXCEPTION 'retain dispatch controls to prevent reopening paused services';
 END IF;
END;
$$;
-- +goose StatementEnd
DROP VIEW artisan_dispatch_current;
DROP TABLE artisan_dispatch_windows;
