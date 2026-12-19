-- +goose Up
-- Free extensions cover exactly the current units and original terms. No
-- manufacturer obligation is enlarged by a seller or supplier commitment.
CREATE TABLE vendor_warranty_extensions (
 id uuid PRIMARY KEY,
 warranty_id uuid NOT NULL REFERENCES vendor_product_warranties(id),
 version bigint NOT NULL CHECK(version>0),
 scope text NOT NULL CHECK(scope IN ('PRODUCT','EQUIPMENT','SUPPLIER')),
 issuer text NOT NULL CHECK(length(issuer)>0),
 responsible uuid NOT NULL REFERENCES provider_workspaces(id),
 offered_by uuid NOT NULL REFERENCES domain_accounts(id),
 source_lot uuid REFERENCES vendor_return_sources(lot_id),
 units jsonb NOT NULL CHECK(jsonb_array_length(units)>0),
 terms text NOT NULL CHECK(length(terms)>0),
 prior_end timestamptz NOT NULL,
 new_end timestamptz NOT NULL CHECK(new_end>prior_end AND new_end<=prior_end+interval '87600 hours'),
 expires_at timestamptz NOT NULL CHECK(expires_at<=prior_end),
 terms_digest text UNIQUE NOT NULL CHECK(terms_digest ~ '^[0-9a-f]{64}$'),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 CHECK((scope='SUPPLIER')=(source_lot IS NOT NULL))
);
CREATE INDEX extension_warranty ON vendor_warranty_extensions(warranty_id,expires_at);
CREATE INDEX extension_supplier ON vendor_warranty_extensions(responsible,source_lot) WHERE source_lot IS NOT NULL;
CREATE TABLE vendor_warranty_extension_signatures (
 extension_id uuid NOT NULL REFERENCES vendor_warranty_extensions(id),
 party text NOT NULL CHECK(party IN ('SUPPLIER','BUYER')),
 actor_ref uuid NOT NULL,
 approved boolean NOT NULL,
 signed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(extension_id,party)
);
CREATE TRIGGER warranty_extension_sealed BEFORE UPDATE OR DELETE ON vendor_warranty_extensions
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
CREATE TRIGGER warranty_signature_sealed BEFORE UPDATE OR DELETE ON vendor_warranty_extension_signatures
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();

-- Recompute the basket and terms under the warranty lock before signing.
CREATE VIEW vendor_extendible_warranties AS
 SELECT w.id,w.version,w.terms,w.ends_at,o.workspace_id seller,
 sh.buyer_ref,sh.id shipment_id,q.id quote,q.checkout_ref,q.digest,
 i.units,i.serialized,i.lot_id
 FROM vendor_product_warranties w JOIN vendor_shipments sh ON sh.id=w.shipment_id
 JOIN vendor_seller_orders o ON o.id=sh.order_id JOIN vendor_checkout_holds h ON h.id=o.hold_id
 JOIN vendor_commerce_quotes q ON q.id=h.quote_id AND q.buyer_ref=sh.buyer_ref
 CROSS JOIN LATERAL (SELECT jsonb_agg(jsonb_build_object('batch',item.batch,'serial',item.serial,
 'quantity',trim_scale(item.qty)::text) ORDER BY item.reservation_id) units,
 bool_and(item.serial IS NOT NULL AND item.qty=1) serialized,
 CASE WHEN count(DISTINCT r.lot_id)=1 THEN (array_agg(r.lot_id))[1] END lot_id
 FROM vendor_warranty_items item JOIN vendor_stock_reservations r ON r.id=item.reservation_id
 WHERE item.warranty_id=w.id) i
 WHERE w.state='ACTIVE' AND w.ends_at>clock_timestamp() AND h.state='PAID' AND i.units IS NOT NULL
 AND NOT EXISTS(SELECT FROM vendor_warranty_servicing s WHERE s.warranty_id=w.id)
 AND NOT EXISTS(SELECT FROM vendor_warranty_offers v WHERE v.warranty_id=w.id)
 AND NOT EXISTS(SELECT FROM vendor_warranty_claims c WHERE c.warranty_id=w.id AND c.state<>'ACCEPTED')
 AND NOT EXISTS(SELECT FROM vendor_returns r WHERE r.shipment_id=sh.id AND r.state NOT IN ('REPLACED','REFUNDED','DECLINED'));

CREATE VIEW vendor_extension_status AS
 SELECT e.*,CASE WHEN b.approved THEN 'ACCEPTED'
 WHEN b.approved=false OR v.approved=false THEN 'DECLINED'
 WHEN e.expires_at<=clock_timestamp() OR e.version<>w.version OR w.state<>'ACTIVE'
 OR EXISTS(SELECT FROM vendor_warranty_servicing x WHERE x.warranty_id=w.id) THEN 'EXPIRED'
 WHEN e.scope='SUPPLIER' AND v.approved IS NULL THEN 'SUPPLIER_REVIEW'
 ELSE 'OFFERED' END state
 FROM vendor_warranty_extensions e JOIN vendor_product_warranties w ON w.id=e.warranty_id
 LEFT JOIN vendor_warranty_extension_signatures v ON v.extension_id=e.id AND v.party='SUPPLIER'
 LEFT JOIN vendor_warranty_extension_signatures b ON b.extension_id=e.id AND b.party='BUYER';
CREATE VIEW vendor_extension_details AS
 SELECT e.*,jsonb_build_object('id',id,'scope',scope,'issuer',issuer,'prior_end',prior_end,
 'new_end',new_end,'state',state,'terms_digest',terms_digest,'expires_at',expires_at) details
 FROM vendor_extension_status e;
ALTER VIEW provider_open_commitments RENAME TO provider_before_extensions;
CREATE VIEW provider_open_commitments AS
 SELECT * FROM provider_before_extensions
 UNION ALL SELECT e.responsible,'VENDOR','SUPPLIER_WARRANTY',e.id
 FROM vendor_extension_status e JOIN vendor_product_warranties w ON w.id=e.warranty_id
 WHERE e.scope='SUPPLIER' AND (e.state='OFFERED' OR
 (e.state='ACCEPTED' AND (e.new_end>clock_timestamp() OR EXISTS(
 SELECT FROM vendor_warranty_claims c WHERE c.warranty_id=w.id AND c.submitted_at>=e.prior_end
 AND c.submitted_at<e.new_end AND c.state<>'ACCEPTED'))));

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM vendor_warranty_extensions) THEN
  RAISE EXCEPTION 'retain extension terms and signatures';
 END IF;
END $$;
-- +goose StatementEnd
DROP VIEW provider_open_commitments;
ALTER VIEW provider_before_extensions RENAME TO provider_open_commitments;
DROP VIEW vendor_extension_details,vendor_extension_status,vendor_extendible_warranties;
DROP TABLE vendor_warranty_extension_signatures,vendor_warranty_extensions;
