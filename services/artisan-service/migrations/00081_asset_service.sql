-- +goose Up
CREATE TABLE artisan_asset_service_refs(
 id uuid PRIMARY KEY,
 owner_work_id uuid UNIQUE REFERENCES owner_work_requests(id),
 business_work_id uuid UNIQUE REFERENCES work_requests(id),
 account_id uuid NOT NULL REFERENCES domain_accounts(id),
 asset_id uuid NOT NULL,
 source_job uuid NOT NULL,
 report_digest text NOT NULL CHECK(length(report_digest)=64),
 next_due timestamptz,
 due_sent_at timestamptz,
 recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 CHECK(num_nonnulls(owner_work_id,business_work_id)=1),
 CHECK(id=coalesce(owner_work_id,business_work_id))
);
CREATE INDEX artisan_asset_due ON artisan_asset_service_refs(next_due) WHERE due_sent_at IS NULL;
CREATE TABLE artisan_claim_revisits(
 claim_id uuid NOT NULL,
 version bigint NOT NULL,
 media_id uuid NOT NULL UNIQUE,
 occurred_at timestamptz NOT NULL,
 PRIMARY KEY(claim_id,version),
 FOREIGN KEY(claim_id,version) REFERENCES vendor_claim_history(claim_id,version)
);
CREATE TRIGGER claim_revisits_immutable BEFORE UPDATE OR DELETE ON artisan_claim_revisits FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM artisan_asset_service_refs) OR EXISTS(SELECT FROM artisan_claim_revisits) THEN RAISE EXCEPTION 'retain asset work references'; END IF;
END $$;
-- +goose StatementEnd
DROP TABLE artisan_asset_service_refs, artisan_claim_revisits;
