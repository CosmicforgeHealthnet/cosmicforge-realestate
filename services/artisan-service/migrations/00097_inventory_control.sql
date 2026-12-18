-- +goose Up
ALTER TABLE vendor_stock_lots
 DROP CONSTRAINT vendor_stock_lots_owner_ref_check,
 ADD CHECK(owner_ref IN ('VENDOR','CUSTOMER','CONSIGNMENT','PROJECT')),
 ADD COLUMN custody_ref uuid,
 ADD COLUMN serial text CHECK(length(serial) BETWEEN 2 AND 100),
 ADD COLUMN serial_origin boolean NOT NULL DEFAULT false,
 ADD COLUMN unit_cost_minor bigint CHECK(unit_cost_minor BETWEEN 0 AND 9000000000000000),
 ADD COLUMN cost_currency text CHECK(cost_currency ~ '^[A-Z]{3}$'),
 ADD CHECK((unit_cost_minor IS NULL)=(cost_currency IS NULL)),
 ADD CHECK (serial IS NOT NULL OR NOT serial_origin),
 ADD CHECK (serial IS NULL OR on_hand IN (0,1)),
 ADD CHECK (owner_ref NOT IN ('CONSIGNMENT','PROJECT') OR custody_ref IS NOT NULL);
CREATE UNIQUE INDEX vendor_serial_root ON vendor_stock_lots(workspace_id,upper(serial)) WHERE serial_origin;
CREATE UNIQUE INDEX vendor_serial_present ON vendor_stock_lots(workspace_id,upper(serial)) WHERE serial IS NOT NULL AND on_hand>0;

CREATE TABLE vendor_stock_counts(
 id uuid PRIMARY KEY,
 lot_id uuid NOT NULL REFERENCES vendor_stock_lots(id),
 version bigint NOT NULL CHECK(version>0),
 expected numeric(30,6) NOT NULL CHECK(expected>=0),
 counted numeric(30,6) NOT NULL CHECK(counted>=0),
 reason text NOT NULL CHECK(length(reason) BETWEEN 3 AND 500),
 counted_by uuid NOT NULL REFERENCES domain_accounts(id),
 membership_id uuid NOT NULL REFERENCES provider_staff(id),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX vendor_pending_counts ON vendor_stock_counts(lot_id,version);
CREATE TABLE vendor_stock_adjustments(
 count_id uuid PRIMARY KEY REFERENCES vendor_stock_counts(id),
 reviewer uuid NOT NULL REFERENCES domain_accounts(id),
 decision text NOT NULL CHECK(decision IN ('APPROVE','DECLINE')),
 reason text NOT NULL CHECK(length(reason) BETWEEN 3 AND 500),
 delta numeric(30,6) NOT NULL,
 reviewed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 CHECK(decision='APPROVE' OR delta=0)
);
CREATE TRIGGER vendor_count_history BEFORE UPDATE OR DELETE ON vendor_stock_counts
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
CREATE TRIGGER vendor_adjustment_history BEFORE UPDATE OR DELETE ON vendor_stock_adjustments
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();

ALTER TABLE vendor_transfers
 ADD COLUMN due_at timestamptz,
 ADD COLUMN overdue_at timestamptz,
 ADD COLUMN loss_review text,
 ADD COLUMN reviewed_at timestamptz,
 ADD COLUMN reviewed_by uuid REFERENCES domain_accounts(id),
 ADD CHECK((reviewed_at IS NULL)=(loss_review IS NULL) AND (reviewed_at IS NULL)=(reviewed_by IS NULL)),
 ADD CHECK(reviewed_at IS NULL OR state='DISCREPANCY');
CREATE INDEX vendor_transfer_due ON vendor_transfers(due_at) WHERE state='IN_TRANSIT' AND overdue_at IS NULL;

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM vendor_transfers WHERE due_at IS NOT NULL OR reviewed_at IS NOT NULL) OR EXISTS(SELECT FROM vendor_stock_counts) OR EXISTS(SELECT FROM vendor_stock_lots WHERE serial IS NOT NULL OR custody_ref IS NOT NULL OR unit_cost_minor IS NOT NULL) THEN
  RAISE EXCEPTION 'retain inventory controls and traceability';
 END IF;
END
$$;
-- +goose StatementEnd
ALTER TABLE vendor_transfers DROP COLUMN due_at,DROP COLUMN overdue_at,DROP COLUMN loss_review,DROP COLUMN reviewed_at,DROP COLUMN reviewed_by;
DROP TABLE vendor_stock_adjustments,vendor_stock_counts;
ALTER TABLE vendor_stock_lots DROP CONSTRAINT vendor_stock_lots_owner_ref_check,
 ADD CHECK(owner_ref IN ('VENDOR','CUSTOMER')), DROP COLUMN custody_ref,DROP COLUMN serial,DROP COLUMN serial_origin,DROP COLUMN unit_cost_minor,DROP COLUMN cost_currency;
