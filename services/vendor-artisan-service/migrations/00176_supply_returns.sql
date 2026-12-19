-- +goose Up
-- Signed source allocation. No payment command is due until the seller has
-- received the goods and the original source has acknowledged that receipt.
CREATE TABLE managed_supply_returns (
 return_id uuid PRIMARY KEY REFERENCES managed_supply_requests(id),
 original_id uuid NOT NULL UNIQUE REFERENCES managed_supply_invoices(request_id),
 request jsonb NOT NULL,
 inspection jsonb,
 reconcile_at timestamptz,
 acknowledged_at timestamptz,
 observation bigint NOT NULL DEFAULT 0,
 state text NOT NULL DEFAULT 'AWAITING_RECEIPT' CHECK(state IN ('AWAITING_RECEIPT','PENDING_REVIEW','PENDING_PAYMENT','DECLINED','FAILED','REFUNDED')),
 refunded_minor bigint NOT NULL DEFAULT 0,
 CHECK(return_id=(request->>'return_id')::uuid AND original_id=(request->>'order_id')::uuid),
 CHECK(refunded_minor BETWEEN 0 AND (request->>'amount_minor')::bigint),
 CHECK((state='AWAITING_RECEIPT')=(inspection IS NULL)),
 CHECK((state='AWAITING_RECEIPT')=(reconcile_at IS NULL))
);
CREATE INDEX managed_supply_returns_due ON managed_supply_returns(reconcile_at) WHERE reconcile_at IS NOT NULL;
CREATE TABLE managed_supply_return_history (
 return_id uuid NOT NULL REFERENCES managed_supply_returns(return_id),
 observation bigint NOT NULL,
 result jsonb NOT NULL,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(return_id,observation)
);
CREATE TRIGGER managed_supply_return_history_immutable BEFORE UPDATE OR DELETE ON managed_supply_return_history
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
-- Closing the physical claim does not discharge a pending cash remedy.
-- Keep failed or reversed refunds visible until Payment resolves them.
ALTER VIEW provider_open_commitments RENAME TO provider_before_supply_returns;
CREATE VIEW provider_open_commitments AS
 SELECT * FROM provider_before_supply_returns c
 WHERE c.kind<>'MANAGED_SUPPLY' OR NOT EXISTS(
  SELECT FROM managed_supply_requests s LEFT JOIN managed_supply_returns r ON r.return_id=s.id
  WHERE s.id=c.resource_id AND s.action='SUPPLY_RETURN' AND s.state='CLAIM_CLOSED'
   AND (r.inspection IS NULL OR r.state IN ('REFUNDED','DECLINED')));

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM managed_supply_returns) THEN RAISE EXCEPTION 'retain protected supply return history'; END IF;
END $$;
-- +goose StatementEnd
DROP VIEW provider_open_commitments;
ALTER VIEW provider_before_supply_returns RENAME TO provider_open_commitments;
DROP TABLE managed_supply_return_history, managed_supply_returns;
