-- +goose Up
-- Coverage remains attached to the original purchase and expiry. The seller
-- must name that warranty on an exchange. An uncollected offer is not proof.
ALTER TABLE vendor_replacements ADD COLUMN warranty_id uuid REFERENCES vendor_product_warranties(id);
ALTER TABLE vendor_warranty_claims ADD COLUMN covered_reservation uuid REFERENCES vendor_stock_reservations(id),
 ADD CHECK(covered_reservation IS NULL OR warranty_id IS NOT NULL);

CREATE VIEW vendor_warranty_items AS
SELECT w.id warranty_id,m.reservation_id,l.batch,l.serial,m.qty-x.returned qty
 FROM vendor_product_warranties w JOIN vendor_manifest_lots m ON m.shipment_id=w.shipment_id
 JOIN vendor_stock_reservations h ON h.id=m.reservation_id JOIN vendor_stock_lots l ON l.id=h.lot_id
 CROSS JOIN LATERAL (SELECT coalesce(sum(r.qty),0) returned FROM vendor_returns r
 WHERE r.shipment_id=m.shipment_id AND r.reservation_id=m.reservation_id AND r.state IN ('REPLACED','REFUNDED')) x
 WHERE m.qty>x.returned
UNION ALL
SELECT w.id,v.reservation_id,l.batch,l.serial,h.qty
 FROM vendor_product_warranties w JOIN vendor_returns r ON r.shipment_id=w.shipment_id AND r.state='REPLACED'
 JOIN vendor_replacements v ON v.return_id=r.id AND v.warranty_id=w.id AND v.collected_at IS NOT NULL
 JOIN vendor_stock_reservations h ON h.id=v.reservation_id JOIN vendor_stock_lots l ON l.id=h.lot_id
 WHERE v.collected_at<w.ends_at;

-- Keep a separate reminder for each submission or appeal, including earlier
-- pending claims. Never infer a decision from a missed response target.
CREATE TABLE vendor_product_claim_escalations (
 claim_id uuid NOT NULL,version bigint NOT NULL,response_due timestamptz NOT NULL,escalated_at timestamptz NOT NULL,
 PRIMARY KEY(claim_id,version),FOREIGN KEY(claim_id,version) REFERENCES vendor_claim_history(claim_id,version)
);
CREATE TRIGGER product_escalation_fixed BEFORE UPDATE OR DELETE ON vendor_product_claim_escalations
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
UPDATE vendor_warranty_claims c SET response_due=h.created_at+interval '24 hours'
 FROM vendor_claim_history h WHERE c.warranty_id IS NOT NULL AND h.claim_id=c.id AND h.version=c.version
 AND c.state IN ('SUBMITTED','APPEALED') AND c.response_due IS NULL;

-- A completed exchange closes the return only. Retain its own warranty,
-- dispute and payment blockers until each authority clears them.
ALTER VIEW provider_open_commitments RENAME TO provider_before_exchange_commitments;
CREATE VIEW provider_open_commitments AS
 SELECT * FROM provider_before_exchange_commitments c WHERE c.kind<>'RETURN'
 OR NOT EXISTS(SELECT FROM vendor_returns r JOIN vendor_replacements x ON x.return_id=r.id
 JOIN vendor_stock_movements m ON m.replacement_id=x.reservation_id AND m.action='REPLACE'
 WHERE r.id=c.resource_id AND r.state='REPLACED' AND x.collected_at IS NOT NULL);

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM vendor_replacements WHERE warranty_id IS NOT NULL)
 OR EXISTS(SELECT FROM vendor_warranty_claims WHERE covered_reservation IS NOT NULL)
 OR EXISTS(SELECT FROM vendor_product_claim_escalations)
 THEN RAISE EXCEPTION 'retain product coverage and follow-up history'; END IF;
END $$;
-- +goose StatementEnd
UPDATE vendor_warranty_claims SET response_due=NULL WHERE warranty_id IS NOT NULL;
DROP VIEW provider_open_commitments;
ALTER VIEW provider_before_exchange_commitments RENAME TO provider_open_commitments;
DROP VIEW vendor_warranty_items;
DROP TABLE vendor_product_claim_escalations;
ALTER TABLE vendor_warranty_claims DROP COLUMN covered_reservation;
ALTER TABLE vendor_replacements DROP COLUMN warranty_id;
