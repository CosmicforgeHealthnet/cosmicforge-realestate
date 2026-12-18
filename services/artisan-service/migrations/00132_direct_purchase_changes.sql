-- +goose Up
-- Reductions preserve the original bid and immutable commercial commitment.
CREATE TABLE vendor_purchase_changes (
 id uuid PRIMARY KEY,
 order_id uuid NOT NULL REFERENCES vendor_purchase_orders(id),
 order_version bigint NOT NULL CHECK(order_version>0),
 previous_qty numeric(30,6) NOT NULL,
 previous_minor bigint NOT NULL,
 quantity numeric(30,6) NOT NULL CHECK(quantity>0 AND quantity<previous_qty),
 amount_minor bigint NOT NULL CHECK(amount_minor>0 AND amount_minor<previous_minor),
 reason text NOT NULL,
 proposed_by uuid NOT NULL REFERENCES domain_accounts(id),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 UNIQUE(order_id,order_version),
 UNIQUE(id,proposed_by)
);
CREATE TABLE vendor_purchase_change_decisions (
 change_id uuid PRIMARY KEY,
 proposed_by uuid NOT NULL,
 decided_by uuid NOT NULL REFERENCES domain_accounts(id) CHECK(decided_by<>proposed_by),
 approved boolean NOT NULL,
 reason text NOT NULL,
 decided_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 FOREIGN KEY(change_id,proposed_by) REFERENCES vendor_purchase_changes(id,proposed_by)
);
CREATE TABLE vendor_purchase_reorders (
 order_id uuid PRIMARY KEY REFERENCES vendor_purchase_orders(id),
 order_version bigint NOT NULL CHECK(order_version>0),
 rfq_id uuid NOT NULL UNIQUE REFERENCES vendor_rfqs(id),
 supplier_id uuid NOT NULL REFERENCES vendor_supplier_profiles(id)
);
CREATE TRIGGER fixed_purchase_change BEFORE UPDATE OR DELETE ON vendor_purchase_changes
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
CREATE TRIGGER fixed_purchase_change_decision BEFORE UPDATE OR DELETE ON vendor_purchase_change_decisions
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
CREATE TRIGGER fixed_purchase_reorder BEFORE UPDATE OR DELETE ON vendor_purchase_reorders
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
CREATE TABLE vendor_schedule_alerts (
 agreement_id uuid NOT NULL,
 due_at timestamptz NOT NULL,
 expected_qty numeric(30,6) NOT NULL,
 observed_qty numeric(30,6) NOT NULL CHECK(observed_qty>=0 AND observed_qty<expected_qty),
 observed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(agreement_id,due_at),
 FOREIGN KEY(agreement_id,due_at) REFERENCES vendor_scheduled_deliveries(agreement_id,due_at)
);
CREATE TRIGGER fixed_schedule_alert BEFORE UPDATE OR DELETE ON vendor_schedule_alerts
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
CREATE INDEX scheduled_deliveries_due ON vendor_scheduled_deliveries(due_at,agreement_id);
CREATE TABLE vendor_invoice_requests (
 id uuid PRIMARY KEY,
 order_id uuid NOT NULL REFERENCES vendor_purchase_orders(id),
 order_version bigint NOT NULL CHECK(order_version>0),
 workspace_id uuid NOT NULL REFERENCES provider_workspaces(id),
 approved_by uuid NOT NULL REFERENCES domain_accounts(id),
 reference text NOT NULL CHECK(length(reference) BETWEEN 2 AND 120),
 qty numeric(30,6) NOT NULL CHECK(qty>0),
 amount_minor bigint NOT NULL CHECK(amount_minor>0),
 state text NOT NULL DEFAULT 'PENDING' CHECK(state IN ('PENDING','CANCELLED','BLOCKED','EXPIRED','MATCHED')),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 valid_until timestamptz NOT NULL CHECK(valid_until>created_at),
 completed_at timestamptz,
 CHECK((state='PENDING')=(completed_at IS NULL)),
 UNIQUE(order_id,order_version)
);
CREATE UNIQUE INDEX one_pending_match ON vendor_invoice_requests(order_id) WHERE state='PENDING';
CREATE UNIQUE INDEX one_pending_reference ON vendor_invoice_requests(workspace_id,reference) WHERE state='PENDING';
CREATE INDEX pending_invoice_deadline ON vendor_invoice_requests(valid_until,id) WHERE state='PENDING';
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM vendor_schedule_alerts) OR EXISTS(SELECT FROM vendor_invoice_requests) OR EXISTS(SELECT FROM vendor_purchase_changes) OR EXISTS(SELECT FROM vendor_purchase_reorders) THEN RAISE EXCEPTION 'retain supplier purchase decisions'; END IF;
END $$;
-- +goose StatementEnd
DROP INDEX scheduled_deliveries_due;
DROP TABLE vendor_invoice_requests,vendor_schedule_alerts,vendor_purchase_reorders,vendor_purchase_change_decisions,vendor_purchase_changes;
