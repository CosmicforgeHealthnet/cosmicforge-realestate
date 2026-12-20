-- +goose Up
CREATE TABLE owner_supply_rfqs (
 id uuid PRIMARY KEY,
 principal_id uuid NOT NULL REFERENCES owner_accounts(account_id),
 property_id uuid NOT NULL REFERENCES properties(id),
 authority_id uuid NOT NULL REFERENCES ownership_records(id),
 approval_id uuid UNIQUE,
 grant_data jsonb NOT NULL,
 state text NOT NULL CHECK(state IN ('PROPOSED','APPROVED','PUBLISHED')),
 version bigint NOT NULL CHECK(version>0),
 supplier_status jsonb,
 observed_at timestamptz,
 sync_after timestamptz NOT NULL DEFAULT clock_timestamp()+interval '2 minutes',
 failures integer NOT NULL DEFAULT 0 CHECK(failures>=0),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 CHECK((state='PROPOSED')=(approval_id IS NULL)),
 CHECK(id=(grant_data->>'id')::uuid AND principal_id=(grant_data->>'owner_account_id')::uuid AND property_id=(grant_data->>'property_id')::uuid),
 CHECK((state='PUBLISHED')=(supplier_status IS NOT NULL)),
 CHECK((supplier_status IS NULL)=(observed_at IS NULL))
);
CREATE INDEX owner_rfq_scope ON owner_supply_rfqs(principal_id,property_id,id DESC);
CREATE INDEX owner_rfq_retry ON owner_supply_rfqs(sync_after,id) WHERE state='APPROVED';
CREATE UNIQUE INDEX one_approved_supply_bid ON property_supply_orders(principal_id,(grant_data#>>'{terms,rfq,bid_id}'))
 WHERE approval_id IS NOT NULL AND grant_data->'terms' ? 'rfq';
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM owner_supply_rfqs) THEN RAISE EXCEPTION 'retain owner procurement history'; END IF;
END $$;
-- +goose StatementEnd
DROP INDEX one_approved_supply_bid;
DROP TABLE owner_supply_rfqs;
