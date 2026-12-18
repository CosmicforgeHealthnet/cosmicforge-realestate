-- +goose Up
CREATE TABLE vendor_product_warranties (
 id uuid PRIMARY KEY,
 shipment_id uuid UNIQUE NOT NULL REFERENCES vendor_shipments(id),
 issuer text NOT NULL CHECK(length(issuer)>0),
 terms text NOT NULL CHECK(length(terms)>0),
 starts_at timestamptz NOT NULL,
 ends_at timestamptz NOT NULL CHECK(ends_at>starts_at),
 state text NOT NULL CHECK(state IN ('ACTIVE','EXPIRED')),
 version bigint NOT NULL DEFAULT 1
);
CREATE INDEX vendor_product_warranty_due ON vendor_product_warranties(ends_at) WHERE state='ACTIVE';
CREATE TABLE vendor_warranty_claims (
 id uuid PRIMARY KEY,
 warranty_id uuid NOT NULL REFERENCES vendor_product_warranties(id),
 batch text NOT NULL,
 issue text NOT NULL,
 state text NOT NULL CHECK(state IN ('SUBMITTED','INSPECTED','PROPOSED','REJECTED','APPEALED','ACCEPTED')),
 diagnosis text,
 remedy text,
 decision text,
 submitted_at timestamptz NOT NULL DEFAULT now(),
 version bigint NOT NULL DEFAULT 1
);
CREATE UNIQUE INDEX vendor_active_claim ON vendor_warranty_claims(warranty_id,batch) WHERE state<>'ACCEPTED';
CREATE TABLE vendor_claim_history (
 claim_id uuid NOT NULL REFERENCES vendor_warranty_claims(id),
 version bigint NOT NULL,
 actor_ref uuid NOT NULL,
 state text NOT NULL,
 detail text NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(claim_id,version)
);
CREATE TRIGGER vendor_claim_history_guard BEFORE UPDATE OR DELETE ON vendor_claim_history
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM vendor_product_warranties) THEN
  RAISE EXCEPTION 'retain contractual coverage and claims';
 END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE vendor_claim_history,vendor_warranty_claims,vendor_product_warranties;
