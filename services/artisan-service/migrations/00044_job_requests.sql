-- +goose Up
CREATE TABLE artisan_job_requests (
 id uuid PRIMARY KEY,
 buyer_ref uuid NOT NULL,
 service_id uuid NOT NULL,
 service_version bigint NOT NULL,
 demand jsonb NOT NULL,
 state text NOT NULL CHECK(state IN ('OPEN','ASSESSED','QUOTED','CANCELLED','DECLINED','ACCEPTED','WITHDRAWN','EXPIRED')),
 version bigint NOT NULL DEFAULT 1,
 assessment text,
 reason text,
 booking_id uuid UNIQUE REFERENCES artisan_service_bookings(id),
 created_at timestamptz NOT NULL DEFAULT now(),
 FOREIGN KEY(service_id,service_version) REFERENCES artisan_service_versions(service_id,version),
 CHECK((state='ACCEPTED')=(booking_id IS NOT NULL))
);
CREATE INDEX artisan_request_owner ON artisan_job_requests(buyer_ref,id);
CREATE INDEX artisan_request_service ON artisan_job_requests(service_id,id);
CREATE TABLE artisan_job_quotes (
 id uuid PRIMARY KEY,
 request_id uuid NOT NULL REFERENCES artisan_job_requests(id),
 revision bigint NOT NULL,
 worker_id uuid NOT NULL REFERENCES domain_accounts(id),
 terms jsonb NOT NULL,
 digest text UNIQUE NOT NULL,
 valid_until timestamptz NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(request_id,revision)
);
CREATE INDEX artisan_quote_due ON artisan_job_quotes(valid_until);
CREATE TRIGGER artisan_quote_history_guard BEFORE UPDATE OR DELETE ON artisan_job_quotes
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM artisan_job_requests) THEN RAISE EXCEPTION 'retain service requests and quotes'; END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE artisan_job_quotes,artisan_job_requests;
