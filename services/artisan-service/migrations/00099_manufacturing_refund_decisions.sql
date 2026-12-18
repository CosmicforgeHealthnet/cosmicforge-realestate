-- +goose Up
-- Preserve the exact dual-reviewed decision independently from Payment's
-- changing funding and refund totals. It grants no right to move funds.
CREATE TABLE vendor_factory_refund_decisions (
 payment_id uuid PRIMARY KEY REFERENCES vendor_factory_advances(payment_id),
 case_id uuid NOT NULL UNIQUE REFERENCES vendor_factory_advances(refund_case),
 allocation_id uuid NOT NULL REFERENCES vendor_factory_advances(allocation_ref),
 amount_minor bigint NOT NULL CHECK(amount_minor>0),
 cancellation_digest text NOT NULL CHECK(length(cancellation_digest)=64),
 proposed_by uuid NOT NULL,
 decided_by uuid NOT NULL CHECK(decided_by<>proposed_by),
 outcome text NOT NULL CHECK(outcome IN ('APPROVED','DECLINED')),
 observed_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE TRIGGER immutable_factory_refund_decision BEFORE UPDATE OR DELETE ON vendor_factory_refund_decisions
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM vendor_factory_refund_decisions) THEN
  RAISE EXCEPTION 'retain manufacturing refund decision evidence';
 END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE vendor_factory_refund_decisions;
