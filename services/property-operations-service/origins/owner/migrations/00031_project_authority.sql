-- +goose Up
ALTER TABLE ownership_consents DROP CONSTRAINT ownership_consents_action_type_check,
 ADD CHECK(action_type IN ('LISTING_PUBLISH','SALE','MANAGER_ASSIGNMENT','OWNERSHIP_TRANSFER','PRICE_CHANGE','LEASE','PROJECT_SUPPLY'));
CREATE TABLE owner_project_authorizations (
 id uuid PRIMARY KEY,
 owner_id uuid NOT NULL REFERENCES owner_accounts(account_id),
 property_id uuid NOT NULL REFERENCES properties(id),
 authority_id uuid NOT NULL REFERENCES ownership_records(id),
 authority_version bigint NOT NULL,
 project_id uuid NOT NULL UNIQUE,
 contract_id uuid NOT NULL UNIQUE,
 approval_id uuid NOT NULL UNIQUE,
 grant_data jsonb NOT NULL,
 state text NOT NULL CHECK(state IN ('PENDING','APPROVED','REVOKED')),
 schedule jsonb,
 created_at timestamptz NOT NULL,
 revoked_reason text,
 CHECK((state='REVOKED')=(revoked_reason IS NOT NULL)),
 CHECK(id=(grant_data->>'id')::uuid AND state=grant_data->>'state' AND property_id=(grant_data->>'property_id')::uuid)
);
CREATE INDEX owner_project_property ON owner_project_authorizations(property_id,id);
CREATE TABLE owner_project_commitments (
 grant_id uuid PRIMARY KEY REFERENCES owner_project_authorizations(id),
 digest text NOT NULL UNIQUE CHECK(length(digest)=64),
 amount_minor bigint NOT NULL CHECK(amount_minor>0),
 currency text NOT NULL CHECK(currency='NGN'),
 committed_at timestamptz NOT NULL
);
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM owner_project_authorizations) THEN RAISE EXCEPTION 'retain project commitments'; END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE owner_project_commitments,owner_project_authorizations;
ALTER TABLE ownership_consents DROP CONSTRAINT ownership_consents_action_type_check,
 ADD CHECK(action_type IN ('LISTING_PUBLISH','SALE','MANAGER_ASSIGNMENT','OWNERSHIP_TRANSFER','PRICE_CHANGE','LEASE'));
