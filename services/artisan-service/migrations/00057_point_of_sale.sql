-- +goose Up
CREATE TABLE vendor_pos_registers (
 id uuid PRIMARY KEY,
 warehouse_id uuid NOT NULL REFERENCES vendor_warehouses(id),
 label text NOT NULL CHECK(length(label) BETWEEN 2 AND 80),
 next_number bigint NOT NULL DEFAULT 1,
 created_by uuid NOT NULL REFERENCES domain_accounts(id),
 UNIQUE(warehouse_id,label)
);
CREATE TABLE vendor_pos_shifts (
 id uuid PRIMARY KEY,
 register_id uuid NOT NULL REFERENCES vendor_pos_registers(id),
 cashier uuid NOT NULL REFERENCES domain_accounts(id),
 membership_id uuid REFERENCES provider_staff(id),
 device_id uuid NOT NULL,
 opened_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 opening_minor bigint NOT NULL CHECK(opening_minor BETWEEN 0 AND 9000000000000000),
 state text NOT NULL DEFAULT 'OPEN' CHECK(state IN ('OPEN','VARIANCE','CLOSED')),
 counted_minor bigint CHECK(counted_minor>=0),
 expected_minor bigint,
 counted_by uuid REFERENCES domain_accounts(id),
 counted_at timestamptz,
 reviewed_by uuid REFERENCES domain_accounts(id) CHECK(reviewed_by<>counted_by),
 reviewed_at timestamptz,
 reason text,
 CHECK((state='OPEN')=(counted_at IS NULL)),
 CHECK((state='OPEN')=(counted_minor IS NULL)),
 CHECK((state='OPEN')=(expected_minor IS NULL)),
 CHECK(state<>'CLOSED' OR expected_minor=counted_minor OR reviewed_by IS NOT NULL)
);
CREATE UNIQUE INDEX vendor_pos_register_open ON vendor_pos_shifts(register_id) WHERE state<>'CLOSED';
CREATE UNIQUE INDEX vendor_pos_cashier_open ON vendor_pos_shifts(cashier) WHERE state='OPEN';
CREATE UNIQUE INDEX vendor_pos_device_open ON vendor_pos_shifts(device_id) WHERE state='OPEN';
CREATE TABLE vendor_pos_supervisors (
 register_id uuid NOT NULL REFERENCES vendor_pos_registers(id),
 membership_id uuid NOT NULL REFERENCES provider_staff(id),
 enabled boolean NOT NULL,
 PRIMARY KEY(register_id,membership_id)
);
CREATE TABLE vendor_pos_approvals (
 id uuid PRIMARY KEY,
 shift_id uuid NOT NULL REFERENCES vendor_pos_shifts(id),
 local_id uuid NOT NULL,
 digest text NOT NULL,
 approved_by uuid NOT NULL REFERENCES domain_accounts(id),
 expires_at timestamptz NOT NULL,
 UNIQUE(shift_id,local_id,digest)
);
CREATE TABLE vendor_pos_receipts (
 id uuid PRIMARY KEY,
 shift_id uuid NOT NULL REFERENCES vendor_pos_shifts(id),
 register_id uuid NOT NULL REFERENCES vendor_pos_registers(id),
 device_id uuid NOT NULL,
 local_id uuid NOT NULL,
 digest text NOT NULL,
 number bigint,
 mode text NOT NULL CHECK(mode IN ('CASH','OFFLINE_CASH')),
 occurred_at timestamptz NOT NULL,
 synced_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 amount_minor bigint NOT NULL CHECK(amount_minor BETWEEN 1 AND 9000000000000000),
 currency text NOT NULL CHECK(currency='NGN'),
 lines jsonb NOT NULL,
 discount_minor bigint NOT NULL CHECK(discount_minor>=0),
 tax_minor bigint CHECK(tax_minor>=0 AND tax_minor<=amount_minor),
 tax_basis text,
 approval_id uuid UNIQUE REFERENCES vendor_pos_approvals(id),
 CHECK((tax_minor IS NULL)=(tax_basis IS NULL)),
 CHECK((discount_minor>0 OR tax_minor IS NOT NULL)=(approval_id IS NOT NULL)),
 conflict text,
 UNIQUE(device_id,local_id),
 UNIQUE(register_id,number),
 CHECK((number IS NULL)=(conflict IS NOT NULL))
);
CREATE INDEX vendor_pos_shift_sales ON vendor_pos_receipts(shift_id);
CREATE TABLE vendor_pos_adjustments (
 shift_id uuid NOT NULL REFERENCES vendor_pos_shifts(id),
 receipt_id uuid PRIMARY KEY REFERENCES vendor_pos_receipts(id),
 action text NOT NULL CHECK(action IN ('VOID','RETURN','DISMISS')),
 reason text NOT NULL,
 approved_by uuid NOT NULL REFERENCES domain_accounts(id),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX vendor_pos_adjustment_shift ON vendor_pos_adjustments(shift_id);
CREATE TABLE vendor_pos_movements (
 receipt_id uuid NOT NULL REFERENCES vendor_pos_receipts(id),
 lot_id uuid NOT NULL REFERENCES vendor_stock_lots(id),
 action text NOT NULL CHECK(action IN ('SALE','RESTOCK')),
 qty numeric(30,6) NOT NULL CHECK(qty>0),
 PRIMARY KEY(receipt_id,lot_id,action)
);
CREATE INDEX vendor_pos_lot ON vendor_pos_movements(lot_id);
CREATE TRIGGER pos_fixed_receipt BEFORE UPDATE OR DELETE ON vendor_pos_receipts FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
CREATE TRIGGER pos_fixed_adjustment BEFORE UPDATE OR DELETE ON vendor_pos_adjustments FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
CREATE TRIGGER pos_fixed_movement BEFORE UPDATE OR DELETE ON vendor_pos_movements FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM vendor_pos_registers) THEN RAISE EXCEPTION 'retain point of sale history'; END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE vendor_pos_movements,vendor_pos_adjustments,vendor_pos_receipts,vendor_pos_approvals,vendor_pos_supervisors,vendor_pos_shifts,vendor_pos_registers;
