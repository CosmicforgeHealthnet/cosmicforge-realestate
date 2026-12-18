-- +goose Up
-- Store private references, never images, signatures or plaintext pickup codes.
CREATE TABLE vendor_inspection_media (
 shipment_id uuid NOT NULL REFERENCES vendor_shipments(id),
 kind text NOT NULL CHECK(kind IN ('PHOTO','SIGNATURE')),
 media_ref uuid UNIQUE NOT NULL,
 recipient_ref uuid NOT NULL,
 permit_id uuid REFERENCES vendor_pickup_delegations(id),
 outcome text NOT NULL CHECK(outcome IN ('ACCEPTED','SHORTAGE','DAMAGED')),
 digest text NOT NULL CHECK(length(digest)=64),
 recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(shipment_id,kind)
);
CREATE TRIGGER immutable_inspection_media BEFORE UPDATE OR DELETE ON vendor_inspection_media FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM vendor_inspection_media) THEN RAISE EXCEPTION 'retain handover evidence'; END IF;
END $$;
-- +goose StatementEnd
DROP TABLE vendor_inspection_media;
