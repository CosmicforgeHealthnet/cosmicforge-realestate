-- +goose Up
ALTER TABLE vendor_checkout_holds DROP CONSTRAINT vendor_checkout_holds_state_check,
 ADD CHECK(state IN ('HELD','CANCELLED','EXPIRED','PAYMENT_PENDING','PAID'));
ALTER TABLE vendor_seller_orders DROP CONSTRAINT vendor_seller_orders_state_check,
 ADD CHECK(state IN ('AWAITING_SELLER','AWAITING_PAYMENT','CANCELLED','EXPIRED','PAYMENT_PENDING','PAID'));
CREATE TABLE vendor_payment_operations(
 hold_id uuid PRIMARY KEY REFERENCES vendor_checkout_holds(id),
 quote_ref uuid NOT NULL UNIQUE,
 terms_digest text NOT NULL,
 amount_minor bigint NOT NULL CHECK(amount_minor>0),
 expires_at timestamptz NOT NULL,
 intent_ref uuid UNIQUE,
 allocation_ref uuid UNIQUE,
 payment_state text NOT NULL,
 reconcile_at timestamptz DEFAULT now()
);
CREATE INDEX vendor_payment_due ON vendor_payment_operations(reconcile_at) WHERE reconcile_at IS NOT NULL;
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM vendor_payment_operations) THEN
  RAISE EXCEPTION 'retain payment readback history';
 END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE vendor_payment_operations;
ALTER TABLE vendor_seller_orders DROP CONSTRAINT vendor_seller_orders_state_check,
 ADD CHECK(state IN ('AWAITING_SELLER','AWAITING_PAYMENT','CANCELLED','EXPIRED'));
ALTER TABLE vendor_checkout_holds DROP CONSTRAINT vendor_checkout_holds_state_check,
 ADD CHECK(state IN ('HELD','CANCELLED','EXPIRED'));
