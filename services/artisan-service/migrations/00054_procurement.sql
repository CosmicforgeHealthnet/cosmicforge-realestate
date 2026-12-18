-- +goose Up
-- Purchased material and customer sales have separate commitments. No supplier
-- profile carries a provider, verification, payment or inventory grant.
CREATE TABLE vendor_supplier_profiles (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL REFERENCES provider_workspaces(id),
 label text NOT NULL CHECK(length(label) BETWEEN 2 AND 160),
 reference text NOT NULL CHECK(length(reference) BETWEEN 2 AND 100),
 created_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(workspace_id,reference),
 UNIQUE(workspace_id,id)
);
CREATE TABLE vendor_rfqs (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL REFERENCES provider_workspaces(id),
 warehouse_id uuid NOT NULL,
 created_by uuid NOT NULL,
 access text NOT NULL CHECK(access IN ('OPEN','LIMITED','PRIVATE','DIRECT')),
 deadline timestamptz NOT NULL CHECK(deadline>created_at),
 currency text NOT NULL CHECK(currency='NGN'),
 budget bigint NOT NULL CHECK(budget BETWEEN 1 AND 9000000000000000),
 committed bigint NOT NULL DEFAULT 0 CHECK(committed BETWEEN 0 AND budget),
 version bigint NOT NULL DEFAULT 1,
 state text NOT NULL DEFAULT 'OPEN' CHECK(state IN ('OPEN','PARTIALLY_AWARDED','AWARDED','CANCELLED','EXPIRED')),
 created_at timestamptz NOT NULL DEFAULT now(),
 FOREIGN KEY(workspace_id,warehouse_id) REFERENCES vendor_warehouses(workspace_id,id),
 FOREIGN KEY(workspace_id,created_by) REFERENCES provider_workspace_memberships(workspace_id,account_id)
);
CREATE INDEX vendor_rfq_expiry ON vendor_rfqs(deadline) WHERE state IN ('OPEN','PARTIALLY_AWARDED');
CREATE TABLE vendor_rfq_lines (
 id uuid PRIMARY KEY,
 rfq_id uuid NOT NULL REFERENCES vendor_rfqs(id),
 type_id uuid NOT NULL REFERENCES provider_taxonomy_nodes(id),
 specification text NOT NULL,
 allowed_brands text[] NOT NULL,
 allowed_grades text[] NOT NULL,
 qty numeric(30,6) NOT NULL CHECK(qty>0),
 awarded numeric(30,6) NOT NULL DEFAULT 0 CHECK(awarded BETWEEN 0 AND qty),
 unit text NOT NULL REFERENCES provider_taxonomy_seed_units(code),
 due_at timestamptz NOT NULL,
 replenishment_id uuid REFERENCES vendor_replenishment_rules(id),
 replenishment_version bigint,
 CHECK((replenishment_id IS NULL)=(replenishment_version IS NULL)),
 UNIQUE(rfq_id,id)
);
CREATE TABLE vendor_rfq_invitations (
 rfq_id uuid NOT NULL REFERENCES vendor_rfqs(id),
 seller_id uuid NOT NULL REFERENCES provider_workspaces(id),
 PRIMARY KEY(rfq_id,seller_id)
);
CREATE TABLE vendor_supplier_bids (
 id uuid PRIMARY KEY,
 rfq_id uuid NOT NULL,
 line_id uuid NOT NULL,
 seller_id uuid REFERENCES provider_workspaces(id),
 supplier_id uuid REFERENCES vendor_supplier_profiles(id),
 submitted_by uuid NOT NULL REFERENCES domain_accounts(id),
 version bigint NOT NULL,
 state text NOT NULL DEFAULT 'SUBMITTED' CHECK(state IN ('SUBMITTED','WITHDRAWN','AWARDED')),
 CHECK((seller_id IS NULL)<>(supplier_id IS NULL)),
 FOREIGN KEY(rfq_id,line_id) REFERENCES vendor_rfq_lines(rfq_id,id),
 UNIQUE(line_id,seller_id),
 UNIQUE(line_id,supplier_id)
);
CREATE TABLE vendor_bid_versions (
 bid_id uuid NOT NULL REFERENCES vendor_supplier_bids(id),
 version bigint NOT NULL,
 terms jsonb NOT NULL,
 expires_at timestamptz NOT NULL,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(bid_id,version)
);
CREATE TRIGGER fixed_vendor_bid BEFORE UPDATE OR DELETE ON vendor_bid_versions
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
CREATE TABLE vendor_bid_clarifications (
 id uuid PRIMARY KEY,
 bid_id uuid NOT NULL,
 bid_version bigint NOT NULL,
 from_buyer boolean NOT NULL,
 detail text NOT NULL,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 FOREIGN KEY(bid_id,bid_version) REFERENCES vendor_bid_versions(bid_id,version)
);
CREATE INDEX vendor_bid_notes ON vendor_bid_clarifications(bid_id,id);
CREATE TABLE vendor_purchase_orders (
 id uuid PRIMARY KEY,
 bid_id uuid NOT NULL,
 UNIQUE(bid_id,bid_version),
 bid_version bigint NOT NULL,
 approved_by uuid NOT NULL REFERENCES domain_accounts(id),
 approved_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 qty numeric(30,6) NOT NULL CHECK(qty>0),
 accepted numeric(30,6) NOT NULL DEFAULT 0 CHECK(accepted BETWEEN 0 AND qty),
 amount_minor bigint NOT NULL CHECK(amount_minor>0),
 due_at timestamptz NOT NULL,
 overdue_at timestamptz,
 state text NOT NULL DEFAULT 'APPROVED' CHECK(state IN ('APPROVED','PARTIALLY_RECEIVED','RECEIVED','MATCHED','CANCELLED')),
 reason text NOT NULL,
 cancellation_reason text,
 CHECK((state='CANCELLED')=(cancellation_reason IS NOT NULL)),
 version bigint NOT NULL DEFAULT 1,
 CHECK((accepted=qty)=(state IN ('RECEIVED','MATCHED'))),
 FOREIGN KEY(bid_id,bid_version) REFERENCES vendor_bid_versions(bid_id,version)
);
CREATE INDEX vendor_purchase_due ON vendor_purchase_orders(due_at) WHERE overdue_at IS NULL AND state IN ('APPROVED','PARTIALLY_RECEIVED');
CREATE TABLE vendor_goods_receipts (
 id uuid PRIMARY KEY,
 order_id uuid NOT NULL REFERENCES vendor_purchase_orders(id),
 reference text NOT NULL,
 action text NOT NULL CHECK(action IN ('RECEIVE','RETURN')),
 accepted numeric(30,6) NOT NULL CHECK(accepted>=0),
 rejected numeric(30,6) NOT NULL CHECK(rejected>=0),
 CHECK(accepted+rejected>0),
 note text NOT NULL,
 recorded_by uuid NOT NULL REFERENCES domain_accounts(id),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 UNIQUE(order_id,reference)
);
CREATE TRIGGER fixed_vendor_goods_receipt BEFORE UPDATE OR DELETE ON vendor_goods_receipts
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
-- The unique match is the payable obligation. No payment state is inferred.
CREATE TABLE vendor_invoice_matches (
 order_id uuid PRIMARY KEY REFERENCES vendor_purchase_orders(id),
 workspace_id uuid NOT NULL REFERENCES provider_workspaces(id),
 reference text NOT NULL,
 qty numeric(30,6) NOT NULL CHECK(qty>0),
 amount_minor bigint NOT NULL CHECK(amount_minor>0),
 matched_by uuid NOT NULL REFERENCES domain_accounts(id),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 UNIQUE(workspace_id,reference)
);
CREATE TRIGGER fixed_vendor_invoice_match BEFORE UPDATE OR DELETE ON vendor_invoice_matches
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
CREATE TABLE vendor_supply_agreements (
 id uuid PRIMARY KEY,
 order_id uuid NOT NULL REFERENCES vendor_purchase_orders(id),
 order_version bigint NOT NULL CHECK(order_version>0),
 proposer uuid NOT NULL REFERENCES domain_accounts(id),
 terms text NOT NULL,
 proposed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 state text NOT NULL DEFAULT 'PROPOSED' CHECK(state IN ('PROPOSED','AGREED','DECLINED','SUPERSEDED')),
 decided_at timestamptz,
 decided_by uuid REFERENCES domain_accounts(id) CHECK(decided_by<>proposer),
 reason text,
 CHECK((state='PROPOSED')=(decided_at IS NULL)),
 CHECK((decided_at IS NULL)=(decided_by IS NULL))
);
CREATE INDEX vendor_supply_order ON vendor_supply_agreements(order_id,id);
CREATE UNIQUE INDEX vendor_pending_agreement ON vendor_supply_agreements(order_id,order_version) WHERE state='PROPOSED';
CREATE UNIQUE INDEX vendor_agreed_supply ON vendor_supply_agreements(order_id) WHERE state='AGREED';
CREATE TABLE vendor_scheduled_deliveries (
 agreement_id uuid NOT NULL REFERENCES vendor_supply_agreements(id),
 due_at timestamptz NOT NULL,
 qty numeric(30,6) NOT NULL CHECK(qty>0),
 PRIMARY KEY(agreement_id,due_at)
);
CREATE TRIGGER fixed_vendor_schedule BEFORE UPDATE OR DELETE ON vendor_scheduled_deliveries
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM vendor_rfqs) OR EXISTS(SELECT FROM vendor_supplier_profiles) THEN
 RAISE EXCEPTION 'retain supplier, tender and order records'; END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE vendor_scheduled_deliveries,vendor_supply_agreements,vendor_invoice_matches,vendor_goods_receipts,vendor_purchase_orders,vendor_bid_clarifications,
 vendor_bid_versions,vendor_supplier_bids,vendor_rfq_invitations,vendor_rfq_lines,vendor_rfqs,vendor_supplier_profiles;
