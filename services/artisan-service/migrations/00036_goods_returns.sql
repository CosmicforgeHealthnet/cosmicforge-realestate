-- +goose Up
CREATE TABLE vendor_returns (
 id uuid PRIMARY KEY,
 shipment_id uuid NOT NULL,
 reservation_id uuid NOT NULL,
 line_id uuid NOT NULL REFERENCES vendor_order_lines(id),
 qty numeric(30,6) NOT NULL CHECK(qty>0),
 reason text NOT NULL CHECK(reason IN ('DAMAGED','INCORRECT','DEFECTIVE','INCOMPLETE','CHANGE_OF_MIND')),
 terms jsonb NOT NULL,
 amount_minor bigint NOT NULL CHECK(amount_minor>=0),
 state text NOT NULL CHECK(state IN ('REQUESTED','AUTHORIZED','RECEIVED','INSPECTED','DECLINED','PENDING_PAYMENT','REFUNDED','FAILED')),
 disposition text CHECK(disposition IN ('RESTOCK','QUARANTINE','DISPOSE')),
 version bigint NOT NULL DEFAULT 1,
 created_at timestamptz NOT NULL DEFAULT now(),
 FOREIGN KEY(shipment_id,reservation_id) REFERENCES vendor_manifest_lots(shipment_id,reservation_id)
);
CREATE INDEX vendor_return_qty ON vendor_returns(line_id,shipment_id,reservation_id);
CREATE TABLE vendor_return_actions (
 return_id uuid NOT NULL REFERENCES vendor_returns(id),
 version bigint NOT NULL,
 actor_ref uuid,
 state text NOT NULL,
 evidence jsonb NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(return_id,version)
);
CREATE TABLE vendor_refund_requests(
 return_id uuid PRIMARY KEY REFERENCES vendor_returns(id),
 request jsonb NOT NULL,
 requested_by uuid NOT NULL REFERENCES domain_accounts(id),
 amount_minor bigint NOT NULL CHECK(amount_minor>0),
 refunded_minor bigint NOT NULL DEFAULT 0 CHECK(refunded_minor>=0 AND refunded_minor<=amount_minor),
 acknowledged_at timestamptz,
 reconcile_at timestamptz NOT NULL DEFAULT now(),
 observation bigint NOT NULL DEFAULT 0
);
CREATE INDEX vendor_refund_due ON vendor_refund_requests(reconcile_at);
CREATE TRIGGER vendor_return_action_guard BEFORE UPDATE OR DELETE ON vendor_return_actions
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
ALTER TABLE vendor_stock_movements ADD COLUMN return_id uuid UNIQUE REFERENCES vendor_returns(id),
 ADD CHECK(return_id IS NULL OR action='RECEIVE');
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM vendor_returns) THEN
  RAISE EXCEPTION 'retain goods return history';
 END IF;
END
$$;
-- +goose StatementEnd
ALTER TABLE vendor_stock_movements DROP COLUMN return_id;
DROP TABLE vendor_refund_requests,vendor_return_actions,vendor_returns;
