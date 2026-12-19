-- +goose Up
ALTER TABLE provider_insurance_claims DROP CONSTRAINT provider_insurance_claims_state_check;
ALTER TABLE provider_insurance_claims ADD CONSTRAINT provider_insurance_claims_state_check
 CHECK(state IN ('OPEN','EXTERNAL_ACTIVATION_PENDING','REFERRED','INSPECTION','REPAIR','REPLACEMENT','DECLINED','AWAITING_PAYMENT_CONFIRMATION','SETTLED'));

-- No settlement is inferred for a legacy decision lacking award terms.
CREATE TABLE provider_claim_awards (
 claim_id uuid PRIMARY KEY,
 version bigint NOT NULL,
 provider_account_id uuid NOT NULL,
 award_digest text NOT NULL CHECK(length(award_digest)=64),
 insurer_ref text NOT NULL,
 amount_minor bigint NOT NULL CHECK(amount_minor>0),
 currency text NOT NULL CHECK(currency ~ '^[A-Z]{3}$'),
 FOREIGN KEY(claim_id,version) REFERENCES provider_insurer_receipts(claim_id,version)
);
CREATE TRIGGER claim_award_fixed BEFORE UPDATE OR DELETE ON provider_claim_awards
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
CREATE TABLE provider_claim_settlements (
 claim_id uuid PRIMARY KEY REFERENCES provider_claim_awards,
 version bigint NOT NULL,
 receipt_id uuid NOT NULL UNIQUE,
 evidence_digest text NOT NULL UNIQUE CHECK(length(evidence_digest)=64),
 settled_at timestamptz NOT NULL,
 recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 FOREIGN KEY(claim_id,version) REFERENCES provider_claim_history(claim_id,version),
 CHECK(settled_at<=recorded_at)
);
CREATE TRIGGER claim_settlement_fixed BEFORE UPDATE OR DELETE ON provider_claim_settlements
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
ALTER VIEW provider_open_commitments RENAME TO provider_before_claim_settlements;
CREATE VIEW provider_open_commitments AS
 SELECT * FROM provider_before_claim_settlements c WHERE c.kind<>'INSURANCE_CLAIM' OR NOT EXISTS(
 SELECT FROM provider_claim_settlements s JOIN provider_insurance_claims i ON i.id=s.claim_id
 WHERE s.claim_id=c.resource_id AND i.state='SETTLED' AND i.version=s.version);

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM provider_claim_awards) THEN
  RAISE EXCEPTION 'retain claim settlement history';
 END IF;
END $$;
-- +goose StatementEnd
DROP VIEW provider_open_commitments;
ALTER VIEW provider_before_claim_settlements RENAME TO provider_open_commitments;
DROP TABLE provider_claim_settlements,provider_claim_awards;
ALTER TABLE provider_insurance_claims DROP CONSTRAINT provider_insurance_claims_state_check;
ALTER TABLE provider_insurance_claims ADD CONSTRAINT provider_insurance_claims_state_check
 CHECK(state IN ('OPEN','EXTERNAL_ACTIVATION_PENDING','REFERRED','INSPECTION','REPAIR','REPLACEMENT','DECLINED','AWAITING_PAYMENT_CONFIRMATION'));
