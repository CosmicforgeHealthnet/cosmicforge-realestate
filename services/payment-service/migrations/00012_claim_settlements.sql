-- +goose Up
-- Read-only proof of direct insurer-to-claimant payment. No custody pool,
-- customer balance or journal is funded by this record.
CREATE TABLE insurer_settlement_receipts (
 receipt_id uuid PRIMARY KEY,
 claim_id uuid NOT NULL UNIQUE,
 provider_account_id uuid NOT NULL REFERENCES provider_accounts,
 award_digest text NOT NULL CHECK(length(award_digest)=64),
 settlement_digest text NOT NULL UNIQUE CHECK(length(settlement_digest)=64),
 external_digest text NOT NULL UNIQUE CHECK(length(external_digest)=64),
 evidence_digest text NOT NULL UNIQUE CHECK(length(evidence_digest)=64),
 amount_minor bigint NOT NULL CHECK(amount_minor>0),
 currency text NOT NULL CHECK(currency ~ '^[A-Z]{3}$'),
 policy_version text NOT NULL,
 settled_at timestamptz NOT NULL,
 recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 CHECK(settled_at<=recorded_at)
);
CREATE TRIGGER insurer_settlement_fixed BEFORE UPDATE OR DELETE ON insurer_settlement_receipts
 FOR EACH ROW EXECUTE FUNCTION immutable_financial_history();

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM insurer_settlement_receipts) THEN
  RAISE EXCEPTION 'retain confirmed settlement provenance';
 END IF;
END $$;
-- +goose StatementEnd
DROP TABLE insurer_settlement_receipts;
