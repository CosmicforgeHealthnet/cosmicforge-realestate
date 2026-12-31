-- +goose Up
-- Existing receipts cannot reconstruct an original checklist or evidence body.
ALTER TABLE offline_operation_receipts ADD COLUMN payload_digest bytea
    CHECK (payload_digest IS NULL OR octet_length(payload_digest)=32);

-- +goose Down
ALTER TABLE offline_operation_receipts DROP COLUMN payload_digest;
