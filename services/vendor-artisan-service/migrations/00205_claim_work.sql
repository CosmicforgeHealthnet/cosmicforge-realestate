-- +goose Up
-- Keep the source event identity even when the shared outbox has aged out.
ALTER TABLE provider_claim_history ADD COLUMN event_id uuid UNIQUE;
ALTER TABLE provider_insurance_claims DROP CONSTRAINT provider_insurance_claims_state_check;
ALTER TABLE provider_insurance_claims ADD CONSTRAINT provider_insurance_claims_state_check CHECK(state IN
('OPEN','EXTERNAL_ACTIVATION_PENDING','REFERRED','INSPECTION','REPAIR','REPLACEMENT','DECLINED','AWAITING_PAYMENT_CONFIRMATION','SETTLED','AWAITING_CONFIRMATION','DISPUTED','FULFILLED'));

CREATE TABLE provider_claim_work (
 claim_id uuid NOT NULL,
 version bigint NOT NULL,
 authorization_version bigint NOT NULL,
 remedy text NOT NULL CHECK(remedy IN ('REPAIR','REPLACEMENT')),
 work_ref text NOT NULL UNIQUE,
 completed_at timestamptz NOT NULL,
 evidence_digest text NOT NULL UNIQUE CHECK(length(evidence_digest)=64),
 confirmation_digest text NOT NULL UNIQUE CHECK(length(confirmation_digest)=64),
 PRIMARY KEY (claim_id,version),
 CHECK (version=authorization_version+1),
 FOREIGN KEY (claim_id,authorization_version) REFERENCES provider_insurer_receipts(claim_id,version),
 FOREIGN KEY (claim_id,version) REFERENCES provider_insurer_receipts(claim_id,version)
);
CREATE TRIGGER claim_work_fixed BEFORE UPDATE OR DELETE ON provider_claim_work
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
UPDATE provider_insurance_claims c SET next_check=now()
 WHERE state IN ('REPAIR','REPLACEMENT') AND EXISTS (
 SELECT FROM provider_insurer_receipts r WHERE r.claim_id=c.id AND r.version=c.version);

ALTER VIEW provider_open_commitments RENAME TO provider_before_claim_work;
CREATE VIEW provider_open_commitments AS
 SELECT * FROM provider_before_claim_work b WHERE b.kind<>'INSURANCE_CLAIM' OR NOT EXISTS (
 SELECT FROM provider_insurance_claims c JOIN provider_claim_work w ON w.claim_id=c.id AND w.version=c.version-1
 WHERE c.id=b.resource_id AND c.state='FULFILLED')
 UNION ALL
 SELECT f.workspace_id,f.role,'INSURANCE_CLAIM',c.id FROM provider_insurance_claims c
 JOIN provider_feedback f ON f.id=c.incident_id WHERE c.state IN ('REPAIR','REPLACEMENT');

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM provider_claim_history WHERE event_id IS NOT NULL) THEN
  RAISE EXCEPTION 'retain claim notice and fulfilment history';
 END IF;
END $$;
-- +goose StatementEnd
DROP VIEW provider_open_commitments;
ALTER VIEW provider_before_claim_work RENAME TO provider_open_commitments;
DROP TABLE provider_claim_work;
ALTER TABLE provider_claim_history DROP COLUMN event_id;
ALTER TABLE provider_insurance_claims DROP CONSTRAINT provider_insurance_claims_state_check;
ALTER TABLE provider_insurance_claims ADD CONSTRAINT provider_insurance_claims_state_check CHECK(state IN
('OPEN','EXTERNAL_ACTIVATION_PENDING','REFERRED','INSPECTION','REPAIR','REPLACEMENT','DECLINED','AWAITING_PAYMENT_CONFIRMATION','SETTLED'));
