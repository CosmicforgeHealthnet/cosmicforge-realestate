-- +goose Up
CREATE TABLE artisan_services (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL REFERENCES provider_workspaces(id),
 service_type_id uuid NOT NULL REFERENCES provider_taxonomy_nodes(id),
 version bigint NOT NULL CHECK(version>0),
 state text NOT NULL CHECK(state IN ('DRAFT','UNDER_REVIEW','PUBLISHED','PAUSED','REJECTED')),
 updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX artisan_service_owner ON artisan_services(workspace_id,id);
CREATE INDEX artisan_service_directory ON artisan_services(id) WHERE state='PUBLISHED';
CREATE TABLE artisan_service_versions (
 service_id uuid NOT NULL REFERENCES artisan_services(id),
 version bigint NOT NULL,
 schema_version integer NOT NULL,
 schema_snapshot jsonb NOT NULL,
 payload jsonb NOT NULL,
 created_by uuid NOT NULL REFERENCES domain_accounts(id),
 created_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(service_id,version)
);
CREATE TRIGGER artisan_service_version_guard BEFORE UPDATE OR DELETE ON artisan_service_versions
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
ALTER TABLE artisan_services ADD FOREIGN KEY(id,version) REFERENCES artisan_service_versions(service_id,version) DEFERRABLE INITIALLY DEFERRED;
CREATE TABLE artisan_service_reviews (
 service_id uuid NOT NULL,
 version bigint NOT NULL,
 policy_id uuid NOT NULL REFERENCES provider_publication_policies(id),
 category_case_id uuid NOT NULL REFERENCES provider_category_verification_cases(id),
 admin_case uuid NOT NULL UNIQUE,
 digest text NOT NULL,
 decision text CHECK(decision IN ('KEEP','REMOVE')),
 PRIMARY KEY(service_id,version),
 FOREIGN KEY(service_id,version) REFERENCES artisan_service_versions(service_id,version)
);
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM artisan_services) THEN RAISE EXCEPTION 'retain service offering history'; END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE artisan_service_reviews,artisan_services,artisan_service_versions;
