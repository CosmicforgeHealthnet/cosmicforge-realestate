-- +goose Up
-- Source approval is fetched from the signed Owner or Business receipt.
-- A manager never gets a domain account, operator credential or payment role here.
CREATE TABLE managed_supply_requests (
 id uuid PRIMARY KEY,
 command_id uuid NOT NULL UNIQUE,
 mandate_source text NOT NULL CHECK(mandate_source IN ('OWNER','BUSINESS')),
 assignment_id uuid NOT NULL,
 actor_id uuid NOT NULL,
 approval_id uuid NOT NULL UNIQUE,
 digest text NOT NULL CHECK(length(digest)=64),
 action text NOT NULL CHECK(action IN ('SUPPLY_PURCHASE','SUPPLY_SERVICE','SUPPLY_RENTAL','SUPPLY_RETURN')),
 workspace_id uuid NOT NULL REFERENCES provider_workspaces(id),
 reservation_id uuid UNIQUE REFERENCES vendor_stock_reservations(id),
 rental_id uuid UNIQUE REFERENCES vendor_rentals(id),
 job_id uuid UNIQUE REFERENCES artisan_job_requests(id),
 original_id uuid UNIQUE REFERENCES managed_supply_requests(id),
 snapshot jsonb NOT NULL,
 state text NOT NULL CHECK(state IN ('RESERVED','REQUESTED','CANCELLED','RETURN_REQUESTED')),
 version bigint NOT NULL DEFAULT 1,
 created_at timestamptz NOT NULL DEFAULT now(),
 CHECK((action='SUPPLY_PURCHASE')=(reservation_id IS NOT NULL)),
 CHECK((action='SUPPLY_RENTAL')=(rental_id IS NOT NULL)),
 CHECK((action='SUPPLY_SERVICE')=(job_id IS NOT NULL)),
 CHECK((action='SUPPLY_RETURN')=(original_id IS NOT NULL))
);
CREATE INDEX managed_supply_seller ON managed_supply_requests(workspace_id,id);
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM managed_supply_requests) THEN RAISE EXCEPTION 'retain managed supply records'; END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE managed_supply_requests;
