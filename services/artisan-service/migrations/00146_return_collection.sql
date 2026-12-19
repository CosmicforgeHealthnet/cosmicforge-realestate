-- +goose Up
-- A collection window is an RMA handover appointment. Only the vendor
-- can confirm the booking. Never store the plain one-time code.
CREATE TABLE vendor_return_collections (
 return_id uuid PRIMARY KEY REFERENCES vendor_returns(id),
 starts_at timestamptz NOT NULL,
 ends_at timestamptz NOT NULL CHECK(ends_at>starts_at),
 state text NOT NULL CHECK(state IN ('REQUESTED','BOOKED','DECLINED','COLLECTED','EXPIRED')),
 pickup_ref uuid,
 code_hash text UNIQUE CHECK(length(code_hash)=64),
 proof_ref uuid UNIQUE,
 CHECK((state='COLLECTED')=(proof_ref IS NOT NULL)),
 CHECK(num_nonnulls(pickup_ref,code_hash)=CASE WHEN state IN ('REQUESTED','BOOKED') THEN 2 ELSE 0 END)
);
CREATE INDEX vendor_return_collection_expiry ON vendor_return_collections(ends_at) WHERE state IN ('REQUESTED','BOOKED');
-- Once an independently matched receipt is attached to one return batch,
-- no second lot may use its capacity. Never infer a supplier from a SKU.
CREATE TABLE vendor_return_sources (
 lot_id uuid PRIMARY KEY REFERENCES vendor_stock_lots(id),
 receipt_id uuid NOT NULL UNIQUE REFERENCES vendor_goods_receipts(id),
 matched_by uuid NOT NULL REFERENCES domain_accounts(id),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE TRIGGER immutable_return_source BEFORE UPDATE OR DELETE ON vendor_return_sources
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
CREATE TABLE vendor_return_supplier_claims (
 id uuid PRIMARY KEY,
 return_id uuid NOT NULL UNIQUE REFERENCES vendor_returns(id),
 lot_id uuid NOT NULL REFERENCES vendor_return_sources(lot_id),
 reason text NOT NULL CHECK(reason IN ('DEFECTIVE','INCORRECT','DAMAGED','INCOMPLETE')),
 qty numeric(30,6) NOT NULL CHECK(qty>0),
 requested_by uuid NOT NULL REFERENCES domain_accounts(id),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE TRIGGER immutable_supplier_claim BEFORE UPDATE OR DELETE ON vendor_return_supplier_claims
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
CREATE TABLE vendor_return_supplier_responses (
 claim_id uuid PRIMARY KEY REFERENCES vendor_return_supplier_claims(id),
 outcome text NOT NULL CHECK(outcome IN ('ACCEPTED','REJECTED','OFFLINE_RECORDED')),
 evidence_ref uuid UNIQUE NOT NULL,
 decided_by uuid NOT NULL REFERENCES domain_accounts(id),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE TRIGGER immutable_supplier_response BEFORE UPDATE OR DELETE ON vendor_return_supplier_responses
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
ALTER VIEW provider_open_commitments RENAME TO provider_before_supplier_claims;
CREATE VIEW provider_open_commitments AS
 SELECT * FROM provider_before_supplier_claims
 UNION ALL SELECT DISTINCT source.workspace_id,'VENDOR','SUPPLIER_CLAIM',c.id
 FROM vendor_return_supplier_claims c JOIN vendor_return_sources s ON s.lot_id=c.lot_id
 JOIN vendor_goods_receipts g ON g.id=s.receipt_id JOIN vendor_purchase_orders po ON po.id=g.order_id
 JOIN vendor_supplier_bids b ON b.id=po.bid_id JOIN vendor_rfqs r ON r.id=b.rfq_id
 CROSS JOIN LATERAL (VALUES(r.workspace_id),(b.seller_id)) source(workspace_id)
 WHERE source.workspace_id IS NOT NULL AND NOT EXISTS(SELECT FROM vendor_return_supplier_responses a WHERE a.claim_id=c.id);
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM vendor_return_collections) OR EXISTS(SELECT FROM vendor_return_sources) THEN
  RAISE EXCEPTION 'retain supplier recovery and collection evidence';
 END IF;
END $$;
-- +goose StatementEnd
DROP VIEW provider_open_commitments;
ALTER VIEW provider_before_supplier_claims RENAME TO provider_open_commitments;
DROP TABLE vendor_return_supplier_responses,vendor_return_supplier_claims,vendor_return_sources,vendor_return_collections;
