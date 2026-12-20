-- +goose Up
CREATE TABLE provider_asset_service_records(
 job_id uuid PRIMARY KEY REFERENCES maintenance_jobs(id),
 asset_id uuid NOT NULL REFERENCES property_assets(id),
 provider_ref uuid NOT NULL,
 source_version bigint NOT NULL CHECK(source_version>0),
 source_evidence jsonb NOT NULL CHECK(jsonb_typeof(source_evidence)='array' AND jsonb_array_length(source_evidence)>0),
 report jsonb NOT NULL,
 recorded_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX provider_asset_service_history ON provider_asset_service_records(asset_id,recorded_at DESC,job_id);
CREATE TRIGGER asset_report_append_only BEFORE UPDATE OR DELETE ON provider_asset_service_records FOR EACH ROW EXECUTE FUNCTION forbid_mutation();
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM provider_asset_service_records) THEN RAISE EXCEPTION 'retain asset service history'; END IF;
END $$;
-- +goose StatementEnd
DROP TABLE provider_asset_service_records;
