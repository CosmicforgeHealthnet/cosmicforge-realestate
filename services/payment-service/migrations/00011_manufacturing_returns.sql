-- +goose Up
-- One returned installment maps to one original signed, funded allocation.
-- Sales, tax and any fee lines still have their own journals and approvals.
CREATE TABLE manufacturing_return_decisions (
 quote_id uuid PRIMARY KEY REFERENCES locked_quotes(quote_id),
 allocation_id uuid UNIQUE NOT NULL REFERENCES allocation_snapshots(allocation_id),
 admin_case uuid UNIQUE NOT NULL,
 decision text NOT NULL CHECK(decision IN ('APPROVED','DECLINED')),
 authority_ref text NOT NULL UNIQUE,
 amount_minor bigint NOT NULL CHECK(amount_minor>0),
 fingerprint text NOT NULL,
 snapshot jsonb NOT NULL,
 decided_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM manufacturing_return_decisions) THEN
  RAISE EXCEPTION 'retain manufacturing return decisions';
 END IF;
END $$;
-- +goose StatementEnd
DROP TABLE manufacturing_return_decisions;
