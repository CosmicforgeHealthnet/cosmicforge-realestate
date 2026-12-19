-- +goose Up
CREATE TABLE provider_category_requests(
 id uuid PRIMARY KEY,
 account_id uuid NOT NULL REFERENCES domain_accounts(id),
 parent_id uuid NOT NULL REFERENCES provider_taxonomy_nodes(id),
 label text NOT NULL CHECK(length(label) BETWEEN 2 AND 100),
 reason text NOT NULL CHECK(length(reason) BETWEEN 3 AND 1000),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 resolution_id uuid UNIQUE REFERENCES provider_publication_policies(id)
);
CREATE UNIQUE INDEX provider_category_open_request ON provider_category_requests(account_id,parent_id,lower(label)) WHERE resolution_id IS NULL;
CREATE INDEX provider_category_queue ON provider_category_requests(id) WHERE resolution_id IS NULL;

-- Only new Admin publications queue an event. No historical publications
-- or test fixtures should be replayed as new effective decisions.
CREATE TABLE provider_policy_activations(
 policy_id uuid PRIMARY KEY REFERENCES provider_publication_policies(id),
 due_at timestamptz NOT NULL,
 delivered_at timestamptz
);
CREATE INDEX provider_policy_due ON provider_policy_activations(due_at,policy_id) WHERE delivered_at IS NULL;
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM provider_category_requests) OR EXISTS(SELECT FROM provider_policy_activations) THEN
 RAISE EXCEPTION 'retain category request and activation history';
 END IF;
END $$;
-- +goose StatementEnd
DROP TABLE provider_category_requests,provider_policy_activations;
