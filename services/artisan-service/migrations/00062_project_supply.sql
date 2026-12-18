-- +goose Up
-- These are supply projections. The signed property source owns approval and
-- Professional Services owns the contract and bill of quantities.
CREATE TABLE project_supply_requests (
 id uuid PRIMARY KEY,
 contract_id uuid NOT NULL,
 job_id uuid UNIQUE REFERENCES artisan_job_requests(id),
 line_id uuid NOT NULL,
 source_domain text NOT NULL CHECK(source_domain IN ('individual-owner','business-operations')),
 grant_id uuid NOT NULL,
 contractor uuid NOT NULL,
 inspector uuid NOT NULL CHECK(inspector<>contractor),
 digest text NOT NULL,
 boq_version bigint NOT NULL,
 item jsonb NOT NULL,
 kind text NOT NULL CHECK(kind IN ('MATERIAL','TRADE')),
 type_id uuid NOT NULL REFERENCES provider_taxonomy_nodes(id),
 unit text NOT NULL REFERENCES provider_taxonomy_seed_units(code),
 qty numeric(30,6) NOT NULL CHECK(qty>0),
 ceiling bigint NOT NULL CHECK(ceiling>0),
 committed bigint NOT NULL DEFAULT 0 CHECK(committed BETWEEN 0 AND ceiling),
 allocated numeric(30,6) NOT NULL DEFAULT 0 CHECK(allocated BETWEEN 0 AND qty),
 deadline timestamptz NOT NULL,
 version bigint NOT NULL DEFAULT 1,
 CHECK((kind='TRADE')=(job_id IS NOT NULL)),
 UNIQUE(contract_id,line_id),
 UNIQUE(source_domain,grant_id,line_id)
);
CREATE TABLE project_supply_invites (
 request_id uuid NOT NULL REFERENCES project_supply_requests(id),
 listing_id uuid NOT NULL,
 workspace_id uuid NOT NULL REFERENCES provider_workspaces(id),
 listing_version bigint NOT NULL,
 PRIMARY KEY(request_id,listing_id)
);
CREATE TABLE project_supply_offers (
 id uuid PRIMARY KEY,
 request_id uuid NOT NULL,
 listing_id uuid NOT NULL,
 seller uuid NOT NULL REFERENCES domain_accounts(id),
 lot_id uuid REFERENCES vendor_stock_lots(id),
 terms jsonb NOT NULL,
 amount bigint NOT NULL CHECK(amount>0),
 qty numeric(30,6) NOT NULL CHECK(qty>0),
 expires_at timestamptz NOT NULL,
 FOREIGN KEY(request_id,listing_id) REFERENCES project_supply_invites(request_id,listing_id),
 UNIQUE(request_id,listing_id)
);
CREATE TABLE project_supply_orders (
 id uuid PRIMARY KEY,
 offer_id uuid NOT NULL UNIQUE REFERENCES project_supply_offers(id),
 reservation_id uuid NOT NULL UNIQUE REFERENCES vendor_stock_reservations(id),
 expired_at timestamptz,
 CHECK(expired_at IS NULL OR dispatched_at IS NULL),
 accepted_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 dispatched_at timestamptz,
 received numeric(30,6) NOT NULL DEFAULT 0 CHECK(received>=0),
 used numeric(30,6) NOT NULL DEFAULT 0 CHECK(used BETWEEN 0 AND received),
 version bigint NOT NULL DEFAULT 1
);
CREATE TABLE project_site_entries (
 id uuid PRIMARY KEY,
 order_id uuid NOT NULL REFERENCES project_supply_orders(id),
 reference uuid NOT NULL,
 actor_id uuid NOT NULL,
 action text NOT NULL CHECK(action IN ('RECEIVE','CONSUME','WASTE','LOSS','RETURN')),
 qty numeric(30,6) NOT NULL CHECK(qty>0),
 reason text NOT NULL,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 UNIQUE(order_id,reference)
);
CREATE TRIGGER project_site_fixed BEFORE UPDATE OR DELETE ON project_site_entries FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
CREATE TRIGGER project_offer_fixed BEFORE UPDATE OR DELETE ON project_supply_offers FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM project_supply_requests) THEN RAISE EXCEPTION 'retain approved site records'; END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE project_site_entries,project_supply_orders,project_supply_offers,project_supply_invites,project_supply_requests;
