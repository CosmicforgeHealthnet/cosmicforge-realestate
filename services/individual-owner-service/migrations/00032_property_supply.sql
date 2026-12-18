-- +goose Up
ALTER TABLE ownership_consents DROP CONSTRAINT ownership_consents_action_type_check,
 ADD CHECK(action_type IN ('LISTING_PUBLISH','SALE','MANAGER_ASSIGNMENT','OWNERSHIP_TRANSFER','PRICE_CHANGE','LEASE','PROJECT_SUPPLY','PROPERTY_SUPPLY'));
CREATE TABLE property_supply_orders (
 id uuid PRIMARY KEY,
 principal_id uuid NOT NULL REFERENCES owner_accounts(account_id),
 property_id uuid NOT NULL REFERENCES properties(id),
 authority_id uuid NOT NULL,
 created_by uuid NOT NULL,
 approval_id uuid UNIQUE,
 budget_id uuid,
 budget_line_no integer,
 amount_minor bigint NOT NULL CHECK(amount_minor>=0),
 grant_data jsonb NOT NULL,
 projection jsonb NOT NULL,
 version bigint NOT NULL CHECK(version>0),
 state text NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now(),
 CHECK((state='PENDING')=(approval_id IS NULL)),
 CHECK(id=(grant_data->>'command_id')::uuid AND property_id=(grant_data->>'property_id')::uuid AND amount_minor=(grant_data->'terms'->>'amount_minor')::bigint),
 CHECK(id=(projection->>'id')::uuid AND version=(projection->>'version')::bigint AND state=projection->>'state'),
 CHECK((budget_id IS NULL)=(budget_line_no IS NULL))
);
CREATE INDEX property_supply_scope ON property_supply_orders(principal_id,property_id,id DESC);
CREATE INDEX property_supply_budget ON property_supply_orders(budget_id,budget_line_no) WHERE budget_id IS NOT NULL;
CREATE TABLE property_supply_history (
 order_id uuid NOT NULL REFERENCES property_supply_orders(id),
 version bigint NOT NULL,
 actor_id uuid NOT NULL,
 state text NOT NULL,
 projection jsonb NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(order_id,version)
);
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM property_supply_orders) THEN RAISE EXCEPTION 'retain property supply orders and decisions'; END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE property_supply_history,property_supply_orders;
ALTER TABLE ownership_consents DROP CONSTRAINT ownership_consents_action_type_check,
 ADD CHECK(action_type IN ('LISTING_PUBLISH','SALE','MANAGER_ASSIGNMENT','OWNERSHIP_TRANSFER','PRICE_CHANGE','LEASE','PROJECT_SUPPLY'));
