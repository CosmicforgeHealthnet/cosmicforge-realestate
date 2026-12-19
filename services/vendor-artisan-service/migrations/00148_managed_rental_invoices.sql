-- +goose Up
CREATE TABLE managed_rental_invoices (
 request_id uuid PRIMARY KEY REFERENCES managed_supply_requests(id),
 rental_id uuid UNIQUE NOT NULL REFERENCES vendor_rentals(id),
 payer_ref uuid NOT NULL,
 source_domain text NOT NULL CHECK(source_domain IN ('individual-owner','business-operations')),
 wallet_ref uuid NOT NULL,
 verification_ref uuid NOT NULL,
 attestation_ref uuid NOT NULL,
 approved_by uuid NOT NULL REFERENCES domain_accounts(id),
 invoice jsonb NOT NULL,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 CHECK(request_id=rental_id AND invoice ?& ARRAY['order_id','rental','digest']
       AND request_id=(invoice->>'order_id')::uuid AND length(invoice->>'digest')=64)
);
CREATE TRIGGER managed_rental_invoice_immutable BEFORE UPDATE OR DELETE ON managed_rental_invoices
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
CREATE TABLE managed_rental_decisions (
 decision_id uuid PRIMARY KEY,
 rental_id uuid NOT NULL REFERENCES managed_rental_invoices(rental_id),
 version bigint NOT NULL CHECK(version>0),
 action text NOT NULL CHECK(action IN ('CONFIRM_RENTAL','RETURN_RENTAL')),
 approval_id uuid,
 intent_id uuid,
 allocation_id uuid,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 CHECK(action='RETURN_RENTAL' OR (approval_id IS NOT NULL AND intent_id IS NOT NULL AND allocation_id IS NOT NULL)),
 UNIQUE(rental_id,version)
);
CREATE TRIGGER managed_rental_decision_immutable BEFORE UPDATE OR DELETE ON managed_rental_decisions
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM managed_rental_invoices) THEN
 RAISE EXCEPTION 'retain managed rental payment and return evidence';
 END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE managed_rental_decisions;
DROP TABLE managed_rental_invoices;
