-- +goose Up
-- Preserve the insurer's decision and original scope at each revision,
-- including earlier inspections superseded by a final disposition.
CREATE TABLE provider_insurer_receipts (
    claim_id uuid NOT NULL,
    version bigint NOT NULL,
    referral_digest text NOT NULL CHECK (length(referral_digest)=64),
    decision_ref text NOT NULL CHECK (length(decision_ref) BETWEEN 1 AND 160),
    settlement_ref text CHECK (length(settlement_ref) BETWEEN 1 AND 160),
    PRIMARY KEY (claim_id,version),
    FOREIGN KEY (claim_id,version) REFERENCES provider_claim_history(claim_id,version)
);
CREATE TRIGGER insurer_receipt_immutable BEFORE UPDATE OR DELETE ON provider_insurer_receipts
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();

-- Rows are written only for explicitly consented advisory ranking requests.
CREATE TABLE provider_advisory_receipts (
    recommendation_id uuid PRIMARY KEY REFERENCES provider_recommendations(id),
    consent_version bigint NOT NULL CHECK (consent_version > 0),
    request_version text NOT NULL,
    request_digest text NOT NULL CHECK (length(request_digest)=64),
    request_counts jsonb NOT NULL CHECK (jsonb_typeof(request_counts)='object'),
    model_version text,
    result text NOT NULL CHECK (result IN ('RANKED','DISABLED','UNAVAILABLE','REJECTED','STALE','EMPTY')),
    priority text[] NOT NULL,
    CHECK ((result='RANKED')=(model_version IS NOT NULL)),
    CHECK ((result='RANKED')=(cardinality(priority)>0))
);
CREATE TRIGGER advisory_receipt_immutable BEFORE UPDATE OR DELETE ON provider_advisory_receipts
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    LOCK TABLE provider_insurer_receipts,provider_advisory_receipts IN ACCESS EXCLUSIVE MODE;
    IF EXISTS (SELECT FROM provider_insurer_receipts) OR EXISTS (SELECT FROM provider_advisory_receipts) THEN
        RAISE EXCEPTION 'Cannot remove recorded insurer or advisory decisions';
    END IF;
END $$;
-- +goose StatementEnd
DROP TABLE provider_insurer_receipts,provider_advisory_receipts;
