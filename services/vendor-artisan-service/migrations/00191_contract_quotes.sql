-- +goose Up
-- Explicit recurring quotes bind the complete existing held schedule.
-- A statement never creates an additional charge for any occurrence.
CREATE TABLE artisan_contract_quotes (
 contract_id uuid PRIMARY KEY REFERENCES artisan_service_bookings(id),
 issuer_id uuid NOT NULL REFERENCES domain_accounts(id),
 quoted_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 expires_at timestamptz NOT NULL CHECK(expires_at>quoted_at),
 terms jsonb NOT NULL CHECK(jsonb_typeof(terms)='object'),
 digest text UNIQUE NOT NULL CHECK(digest ~ '^[0-9a-f]{64}$'),
 CHECK (terms->>'booking_id'=contract_id::text AND terms->>'invoice_cycle' IN ('PER_VISIT','WEEKLY','MONTHLY')),
 UNIQUE(contract_id,digest)
);
CREATE TRIGGER contract_quote_fixed BEFORE UPDATE OR DELETE ON artisan_contract_quotes
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
CREATE TABLE artisan_contract_approvals (
 contract_id uuid PRIMARY KEY REFERENCES artisan_service_contracts(id),
 digest text NOT NULL,
 accepted_by uuid NOT NULL,
 accepted_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 FOREIGN KEY(contract_id,digest) REFERENCES artisan_contract_quotes(contract_id,digest)
);
CREATE TRIGGER contract_approval_fixed BEFORE UPDATE OR DELETE ON artisan_contract_approvals
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM artisan_contract_quotes) THEN RAISE EXCEPTION 'retain service offers and acceptance proofs'; END IF;
END $$;
-- +goose StatementEnd
DROP TABLE artisan_contract_approvals;
DROP TABLE artisan_contract_quotes;
