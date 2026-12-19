-- +goose Up
-- These references invalidate displays only. Admin owns lifecycle and
-- Payment is the only authority for effective pricing and quote locks.
CREATE TABLE provider_commercial_policy_refs (
 policy_id uuid PRIMARY KEY,
 policy_key text NOT NULL,
 currency text NOT NULL,
 jurisdiction text NOT NULL,
 contract_type text NOT NULL,
 product text NOT NULL,
 version_label text NOT NULL,
 admin_version bigint NOT NULL CHECK(admin_version>0),
 state text NOT NULL CHECK(state IN ('ACTIVE','REVOKED','SUPERSEDED')),
 event_id uuid NOT NULL UNIQUE,
 observed_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX provider_commercial_family ON provider_commercial_policy_refs(policy_key,product,contract_type,currency,jurisdiction);
CREATE TABLE provider_fee_previews (
 id uuid PRIMARY KEY,
 created_by uuid NOT NULL REFERENCES domain_accounts(id),
 price_preview_id uuid REFERENCES vendor_price_previews(id),
 job_quote_id uuid REFERENCES artisan_job_quotes(id),
 policy_id uuid NOT NULL,
 policy_key text NOT NULL,
 policy_version text NOT NULL,
 payload jsonb NOT NULL,
 digest text NOT NULL CHECK(length(digest)=64),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 expires_at timestamptz NOT NULL,
 invalidated_at timestamptz,
 CHECK (num_nonnulls(price_preview_id,job_quote_id)=1),
 CHECK ((price_preview_id IS NOT NULL AND policy_key='VENDOR_GOODS') OR (job_quote_id IS NOT NULL AND policy_key='ARTISAN_SERVICE'))
);
CREATE UNIQUE INDEX provider_fee_observation ON provider_fee_previews(created_by,digest) WHERE invalidated_at IS NULL;
CREATE INDEX provider_fee_current ON provider_fee_previews(policy_key,policy_id) WHERE invalidated_at IS NULL;

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM provider_fee_previews) OR EXISTS(SELECT FROM provider_commercial_policy_refs) THEN
 RAISE EXCEPTION 'retain commercial policy and fee observations';
 END IF;
END $$;
-- +goose StatementEnd
DROP TABLE provider_fee_previews,provider_commercial_policy_refs;
