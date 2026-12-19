-- +goose Up
-- JobDemand contains only the scope summary and evidence digest. Do not
-- copy the serial, upload references or a signed URL to the inbox.
CREATE TABLE artisan_job_triage (
 request_id uuid PRIMARY KEY REFERENCES artisan_job_requests(id),
 digest text NOT NULL CHECK(digest ~ '^[0-9a-f]{64}$'),
 asset_serial text CHECK(length(asset_serial) BETWEEN 2 AND 80),
 share_with_lead boolean NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 CHECK(asset_serial IS NULL OR share_with_lead)
);
CREATE TABLE artisan_job_triage_files (
 request_id uuid NOT NULL REFERENCES artisan_job_triage(request_id),
 file_index integer NOT NULL CHECK(file_index BETWEEN 0 AND 3),
 media_id uuid UNIQUE NOT NULL,
 PRIMARY KEY(request_id,file_index)
);
CREATE TRIGGER job_triage_immutable BEFORE UPDATE OR DELETE ON artisan_job_triage
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
CREATE TRIGGER job_triage_file_immutable BEFORE UPDATE OR DELETE ON artisan_job_triage_files
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM artisan_job_triage) THEN
  RAISE EXCEPTION 'retain customer triage and consent evidence';
 END IF;
END $$;
-- +goose StatementEnd
DROP TABLE artisan_job_triage_files,artisan_job_triage;
