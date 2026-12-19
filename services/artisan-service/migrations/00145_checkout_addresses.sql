-- +goose Up
-- These references are buyer declarations scoped to this hold only.
-- They confer no authority to look up an address outside the order.
CREATE TABLE vendor_checkout_addresses (
 hold_id uuid PRIMARY KEY REFERENCES vendor_checkout_holds(id),
 payer_ref uuid NOT NULL,
 recipient_ref uuid NOT NULL,
 region text NOT NULL CHECK(region ~ '^[A-Z]{2}(-[A-Z0-9]{1,3})?$'),
 selected_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE TRIGGER immutable_checkout_addresses BEFORE UPDATE OR DELETE ON vendor_checkout_addresses
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM vendor_checkout_addresses) THEN RAISE EXCEPTION 'retain buyer delivery agreements'; END IF;
END $$;
-- +goose StatementEnd
DROP TABLE vendor_checkout_addresses;
