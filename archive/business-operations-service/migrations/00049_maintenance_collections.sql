-- +goose Up
CREATE TABLE business_maintenance_collections (
 assignment_id uuid PRIMARY KEY,
 organisation_id uuid NOT NULL,
 work_order_id uuid NOT NULL UNIQUE,
 quote_id uuid NOT NULL UNIQUE,
 policy_id uuid NOT NULL,
 work_version bigint NOT NULL CHECK(work_version>0),
 artisan_account_id uuid NOT NULL,
 approved_by uuid NOT NULL REFERENCES business_accounts(id),
 amount_minor bigint NOT NULL CHECK(amount_minor>0),
 currency text NOT NULL CHECK(currency='NGN'),
 reason text NOT NULL,
 intent_id uuid UNIQUE,
 wallet_id uuid,
 created_at timestamptz NOT NULL DEFAULT now(),
 CHECK((wallet_id IS NULL)=(intent_id IS NULL)),
 FOREIGN KEY(organisation_id,assignment_id) REFERENCES provider_assignment_refs(organisation_id,id),
 FOREIGN KEY(organisation_id,work_order_id) REFERENCES work_orders(organisation_id,id)
);
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM business_maintenance_collections) THEN RAISE EXCEPTION 'retain maintenance payment bindings'; END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE business_maintenance_collections;
