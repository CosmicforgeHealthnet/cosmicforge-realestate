-- +goose Up
CREATE TABLE vendor_order_authorities(
 order_id uuid PRIMARY KEY REFERENCES vendor_seller_orders(id),
 wallet_ref uuid NOT NULL,
 verification_ref uuid NOT NULL,
 attestation_ref uuid NOT NULL,
 approved_by uuid NOT NULL REFERENCES domain_accounts(id),
 recorded_at timestamptz NOT NULL DEFAULT now()
);
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM vendor_order_authorities) THEN
  RAISE EXCEPTION 'retain order beneficiary references';
 END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE vendor_order_authorities;
