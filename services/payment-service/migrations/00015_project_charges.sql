-- +goose Up
-- Charge reservations are conservative. Expiry or a provider timeout alone
-- never frees a payable for a second, potentially duplicate collection.
CREATE TABLE project_charge_bindings (
 quote_id uuid PRIMARY KEY REFERENCES locked_quotes(quote_id),
 approval_id uuid UNIQUE NOT NULL,
 business_ref text NOT NULL,
 binding_digest text NOT NULL CHECK(length(binding_digest)=64),
 receipt_digest text NOT NULL CHECK(length(receipt_digest) IN (0,64)),
 mode text NOT NULL CHECK(mode IN ('IN_APP','EXTERNAL')),
 phase text NOT NULL CHECK(phase IN ('DEPOSIT','INSTALLMENT','MILESTONE','FINAL')),
 amount_minor bigint NOT NULL CHECK(amount_minor>0),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX project_payable ON project_charge_bindings(business_ref);
CREATE TRIGGER project_binding_immutable BEFORE UPDATE OR DELETE ON project_charge_bindings FOR EACH ROW EXECUTE FUNCTION immutable_financial_history();
CREATE TRIGGER project_binding_no_truncate BEFORE TRUNCATE ON project_charge_bindings FOR EACH STATEMENT EXECUTE FUNCTION immutable_financial_history();

-- Direct external payments never fund a payment intent or custody pool.
CREATE TABLE project_external_records (
 record_id uuid PRIMARY KEY,
 quote_id uuid UNIQUE NOT NULL REFERENCES project_charge_bindings(quote_id),
 provider_account_id uuid NOT NULL REFERENCES provider_accounts(provider_account_id),
 reference_digest text NOT NULL CHECK(length(reference_digest)=64),
 statement_digest text NOT NULL CHECK(length(statement_digest)=64),
 settled_at timestamptz NOT NULL,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 UNIQUE(provider_account_id,reference_digest)
);
CREATE TRIGGER project_record_immutable BEFORE UPDATE OR DELETE ON project_external_records FOR EACH ROW EXECUTE FUNCTION immutable_financial_history();
CREATE TRIGGER project_record_no_truncate BEFORE TRUNCATE ON project_external_records FOR EACH STATEMENT EXECUTE FUNCTION immutable_financial_history();

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM project_charge_bindings) THEN RAISE EXCEPTION 'retain project charge history'; END IF;
END $$;
-- +goose StatementEnd
DROP TABLE project_external_records, project_charge_bindings;
