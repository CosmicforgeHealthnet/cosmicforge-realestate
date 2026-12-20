-- +goose Up
CREATE TABLE business_supply_rfqs (
 id uuid PRIMARY KEY,
 organisation_id uuid NOT NULL REFERENCES organisations(id),
 property_id uuid NOT NULL REFERENCES inventory_nodes(id),
 budget_id uuid NOT NULL REFERENCES budgets(id),
 line_no int NOT NULL,
 created_by uuid NOT NULL,
 approval_id uuid UNIQUE,
 version bigint NOT NULL CHECK(version>0),
 state text NOT NULL CHECK(state IN ('PROPOSED','APPROVED','PUBLISHED','CANCELLED')),
 grant_data jsonb NOT NULL,
 supplier_status jsonb,
 observed_at timestamptz,
 sync_after timestamptz NOT NULL DEFAULT clock_timestamp()+interval '2 minutes',
 sync_failures integer NOT NULL DEFAULT 0 CHECK(sync_failures>=0),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 CHECK(id=(grant_data->>'id')::uuid AND organisation_id=(grant_data->>'organisation_id')::uuid),
 CHECK(state NOT IN ('APPROVED','PUBLISHED') OR approval_id IS NOT NULL),
 CHECK((supplier_status IS NULL)=(observed_at IS NULL))
);
CREATE INDEX business_supply_rfqs_retry ON business_supply_rfqs(sync_after,id) WHERE state='APPROVED';
CREATE INDEX business_supply_rfqs_scope ON business_supply_rfqs(organisation_id,property_id,id DESC);
CREATE UNIQUE INDEX one_approved_supply_bid ON property_supply_orders(principal_id,(grant_data#>>'{terms,rfq,bid_id}'))
 WHERE approval_id IS NOT NULL AND grant_data->'terms' ? 'rfq';
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM business_supply_rfqs) THEN RAISE EXCEPTION 'retain business procurement authority'; END IF;
END $$;
-- +goose StatementEnd
DROP INDEX one_approved_supply_bid;
DROP TABLE business_supply_rfqs;
