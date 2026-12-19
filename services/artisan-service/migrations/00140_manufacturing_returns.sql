-- +goose Up
-- Receipt of a customer-owned custom item never makes it available for resale.
CREATE TABLE vendor_factory_returns (
 order_id uuid PRIMARY KEY REFERENCES vendor_factory_deliveries(order_id),
 lot_id uuid NOT NULL UNIQUE REFERENCES vendor_factory_deliveries(lot_id),
 buyer_version bigint NOT NULL,
 pending_version bigint NOT NULL CHECK(pending_version=buyer_version+1),
 received_by uuid NOT NULL,
 received_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 amount_minor bigint NOT NULL CHECK(amount_minor>0),
 installments smallint NOT NULL CHECK(installments IN (1,2)),
 FOREIGN KEY(order_id,buyer_version) REFERENCES vendor_manufacturing_history(order_id,version),
 FOREIGN KEY(order_id,pending_version) REFERENCES vendor_manufacturing_history(order_id,version) DEFERRABLE INITIALLY DEFERRED
);
CREATE TRIGGER immutable_custom_return BEFORE UPDATE OR DELETE ON vendor_factory_returns
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
ALTER TABLE vendor_factory_advances ADD COLUMN return_refunded_minor bigint
 CHECK(return_refunded_minor IS NULL OR (return_refunded_minor BETWEEN 0 AND refunded_minor AND refund_case IS NOT NULL));
ALTER TABLE vendor_custom_orders DROP CONSTRAINT vendor_custom_orders_state_check,
 ADD CONSTRAINT vendor_custom_orders_state_check CHECK(state IN ('REQUESTED','DESIGNED','APPROVED_DESIGN','QUOTED','AWAITING_DEPOSIT','DEPOSIT_READY','PAYMENT_PENDING','REFUND_PENDING','APPROVED','PLANNED','IN_PROGRESS','QUALITY_CHECK','REWORK','PASSED','FINISHED','ACCEPTED','BALANCE_READY','BALANCE_PENDING','PAID','DISPATCHED','DELIVERED','WARRANTY_CLAIM','REMEDY_PROPOSED','REMEDY_DISPUTED','CANCELLED','EXPIRED','RETURNED','RETURN_REVIEW'));
ALTER VIEW provider_open_commitments RENAME TO provider_before_factory_returns;
CREATE VIEW provider_open_commitments AS
 SELECT * FROM provider_before_factory_returns c
 WHERE c.kind<>'MANUFACTURING' OR NOT EXISTS(
 SELECT FROM vendor_custom_orders o JOIN vendor_factory_returns r ON r.order_id=o.id
 WHERE o.id=c.resource_id AND o.workspace_id=c.workspace_id AND o.state='RETURNED');
-- Keep the original issued invoice and require a separate credit note.
-- A fully reconciled return plus a matching credit clears the balance.
-- +goose StatementBegin
DO $$
BEGIN
 EXECUTE 'CREATE VIEW provider_before_factory_return_sources AS ' || pg_get_viewdef('provider_commercial_sources'::regclass);
END $$;
-- +goose StatementEnd
CREATE OR REPLACE VIEW provider_commercial_sources AS
 SELECT s.source,s.source_id,s.workspace_id,s.role,s.direction,s.warehouse_id,s.source_state,
 (s.eligible OR s.source='MANUFACTURING' AND s.source_state='RETURNED'
 AND s.verified_minor=s.amount_minor AND s.refunded_minor=s.amount_minor) eligible,
 s.lines,s.amount_minor,s.tax_minor,s.discount_minor,s.deposit_minor,s.fee_minor,s.verified_minor,s.cash_minor,
 s.refunded_minor,s.inventory_cost_minor,s.payment_ref
 FROM provider_before_factory_return_sources s;

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM vendor_factory_returns) THEN RAISE EXCEPTION 'retain custom return decisions and refunds'; END IF;
 EXECUTE 'CREATE OR REPLACE VIEW provider_commercial_sources AS ' || pg_get_viewdef('provider_before_factory_return_sources'::regclass);
END $$;
-- +goose StatementEnd
DROP VIEW provider_before_factory_return_sources;
DROP VIEW provider_open_commitments;
ALTER VIEW provider_before_factory_returns RENAME TO provider_open_commitments;
ALTER TABLE vendor_custom_orders DROP CONSTRAINT vendor_custom_orders_state_check,
 ADD CONSTRAINT vendor_custom_orders_state_check CHECK(state IN ('REQUESTED','DESIGNED','APPROVED_DESIGN','QUOTED','AWAITING_DEPOSIT','DEPOSIT_READY','PAYMENT_PENDING','REFUND_PENDING','APPROVED','PLANNED','IN_PROGRESS','QUALITY_CHECK','REWORK','PASSED','FINISHED','ACCEPTED','BALANCE_READY','BALANCE_PENDING','PAID','DISPATCHED','DELIVERED','WARRANTY_CLAIM','REMEDY_PROPOSED','REMEDY_DISPUTED','CANCELLED','EXPIRED'));
ALTER TABLE vendor_factory_advances DROP COLUMN return_refunded_minor;
DROP TABLE vendor_factory_returns;
