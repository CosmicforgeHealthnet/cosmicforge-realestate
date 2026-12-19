-- +goose Up
CREATE TABLE vendor_pickup_delegations(
 id uuid PRIMARY KEY,
 shipment_id uuid NOT NULL REFERENCES vendor_shipments(id),
 buyer_ref uuid NOT NULL,
 delegate_ref uuid NOT NULL CHECK(delegate_ref<>buyer_ref),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 expires_at timestamptz NOT NULL,
 revoked_at timestamptz,
 used_at timestamptz,
 CHECK(expires_at>created_at),
 CHECK(num_nonnulls(revoked_at,used_at)<=1)
);
CREATE UNIQUE INDEX one_pickup_delegate ON vendor_pickup_delegations(shipment_id) WHERE revoked_at IS NULL AND used_at IS NULL;
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM vendor_pickup_delegations) THEN RAISE EXCEPTION 'retain handover authorizations'; END IF;
END $$;
-- +goose StatementEnd
DROP TABLE vendor_pickup_delegations;
