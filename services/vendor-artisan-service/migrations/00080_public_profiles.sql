-- +goose Up
CREATE TABLE provider_public_profiles (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL REFERENCES provider_workspaces(id),
 role text NOT NULL CHECK(role IN ('VENDOR','ARTISAN')),
 version bigint NOT NULL CHECK(version>0),
 state text NOT NULL DEFAULT 'DRAFT' CHECK(state IN ('DRAFT','UNDER_REVIEW','PUBLISHED','PAUSED','REJECTED','ARCHIVED')),
 UNIQUE(workspace_id,role)
);
CREATE TABLE provider_profile_revisions (
 profile_id uuid NOT NULL REFERENCES provider_public_profiles(id),
 version bigint NOT NULL CHECK(version>0),
 listing_id uuid NOT NULL,
 listing_version bigint NOT NULL,
 category_case_id uuid NOT NULL REFERENCES provider_category_verification_cases(id),
 policy_id uuid NOT NULL REFERENCES provider_publication_policies(id),
 attributes jsonb NOT NULL,
 digest text NOT NULL CHECK(length(digest)=64),
 created_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(profile_id,version)
);
CREATE TRIGGER profile_revision_fixed BEFORE UPDATE OR DELETE ON provider_profile_revisions
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
CREATE TABLE provider_profile_reviews (
 profile_id uuid NOT NULL,
 version bigint NOT NULL,
 admin_case uuid NOT NULL UNIQUE,
 decision text CHECK(decision IN ('KEEP','REMOVE')),
 published_at timestamptz,
 PRIMARY KEY(profile_id,version),
 FOREIGN KEY(profile_id,version) REFERENCES provider_profile_revisions(profile_id,version)
);
CREATE INDEX profiles_directory ON provider_public_profiles(role,id) WHERE state='PUBLISHED';
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM provider_public_profiles) THEN RAISE EXCEPTION 'retain profile history'; END IF;
END $$;
-- +goose StatementEnd
DROP TABLE provider_profile_reviews,provider_profile_revisions,provider_public_profiles;
