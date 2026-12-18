-- +goose Up
ALTER TABLE managed_supply_requests ADD COLUMN tax_minor bigint NOT NULL DEFAULT 0
 CHECK(tax_minor>=0 AND (tax_minor=0 OR action='SUPPLY_PURCHASE'));
CREATE TABLE managed_supply_invoices (
 request_id uuid PRIMARY KEY REFERENCES managed_supply_requests(id),
 delivery_id uuid NOT NULL UNIQUE REFERENCES managed_supply_deliveries(id),
 wallet_ref uuid NOT NULL,
 verification_ref uuid NOT NULL,
 attestation_ref uuid NOT NULL,
 approved_by uuid NOT NULL REFERENCES domain_accounts(id),
 invoice jsonb NOT NULL,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 CHECK(request_id=(invoice->>'order_id')::uuid AND length(invoice->>'digest')=64)
);
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM managed_supply_invoices) OR EXISTS(SELECT FROM managed_supply_requests WHERE tax_minor>0) THEN
 RAISE EXCEPTION 'retain supplier invoices and tax approvals';
 END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE managed_supply_invoices;
ALTER TABLE managed_supply_requests DROP COLUMN tax_minor;
