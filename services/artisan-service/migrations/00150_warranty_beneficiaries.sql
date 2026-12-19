-- +goose Up
-- Sales remain with the purchaser. A separately accepted transfer changes
-- only the beneficiary for subsequent product warranty claims.
CREATE TABLE vendor_warranty_invitations (
 id uuid PRIMARY KEY,
 warranty_id uuid NOT NULL REFERENCES vendor_product_warranties(id),
 version bigint NOT NULL CHECK(version>0),
 original uuid NOT NULL,
 recipient uuid NOT NULL CHECK(recipient<>original),
 units jsonb NOT NULL CHECK(jsonb_array_length(units)>0),
 terms_digest text UNIQUE NOT NULL CHECK(terms_digest ~ '^[0-9a-f]{64}$'),
 expires_at timestamptz NOT NULL,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX warranty_invitation_due ON vendor_warranty_invitations(warranty_id,expires_at);
CREATE TABLE vendor_warranty_transfers (
 invitation_id uuid PRIMARY KEY REFERENCES vendor_warranty_invitations(id),
 decision text NOT NULL CHECK(decision IN ('ACCEPT','DECLINE','REVOKE')),
 actor_ref uuid NOT NULL,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
ALTER TABLE vendor_warranty_claims ADD COLUMN beneficiary_transfer uuid REFERENCES vendor_warranty_transfers(invitation_id);
CREATE VIEW vendor_warranty_beneficiaries AS
 SELECT i.warranty_id,i.recipient,i.id FROM vendor_warranty_invitations i
 JOIN vendor_warranty_transfers t ON t.invitation_id=i.id AND t.decision='ACCEPT';
CREATE VIEW vendor_transferable_warranties AS
 SELECT e.*,l.snapshot->>'title' title,w.issuer,w.starts_at
 FROM vendor_extendible_warranties e JOIN vendor_product_warranties w ON w.id=e.id
 JOIN vendor_shipments sh ON sh.id=e.shipment_id JOIN vendor_order_lines l ON l.id=sh.line_id
 WHERE l.snapshot->'allow_warranty_transfer'='true'::jsonb
 AND NOT EXISTS(SELECT FROM vendor_warranty_beneficiaries b WHERE b.warranty_id=e.id)
 AND NOT EXISTS(SELECT FROM vendor_extension_status x WHERE x.warranty_id=e.id AND x.state IN ('OFFERED','SUPPLIER_REVIEW'));
CREATE VIEW vendor_current_invitations AS
 SELECT i.* FROM vendor_warranty_invitations i JOIN vendor_transferable_warranties v ON v.id=i.warranty_id
 AND i.version=v.version AND i.units=v.units
 WHERE i.expires_at>clock_timestamp() AND NOT EXISTS(SELECT FROM vendor_warranty_transfers t WHERE t.invitation_id=i.id);
CREATE TRIGGER warranty_invitation_sealed BEFORE UPDATE OR DELETE ON vendor_warranty_invitations
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
CREATE TRIGGER warranty_transfer_sealed BEFORE UPDATE OR DELETE ON vendor_warranty_transfers
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();

-- Bind a new servicing consent to the actual holder, leaving existing
-- proposals and their digests unchanged when there was no transfer.
ALTER VIEW vendor_warranty_offers RENAME TO vendor_purchase_warranty_offers;
CREATE VIEW vendor_warranty_offers AS
 SELECT v.warranty_id,v.handover_id,v.origin,v.successor,coalesce(b.recipient,v.buyer_ref) buyer_ref,v.servicing_name,
 CASE WHEN b.id IS NULL THEN v.terms_digest ELSE
 encode(sha256(convert_to(jsonb_build_array(v.terms_digest,b.id,b.recipient)::text,'UTF8')),'hex') END terms_digest
 FROM vendor_purchase_warranty_offers v LEFT JOIN vendor_warranty_beneficiaries b ON b.warranty_id=v.warranty_id;
CREATE OR REPLACE VIEW vendor_warranty_proposals AS
 SELECT v.* FROM vendor_warranty_offers v JOIN provider_handover_refs h ON h.id=v.handover_id
 JOIN provider_workspaces w ON w.id=v.successor AND w.created_by=h.decision_by
 WHERE h.state='ACKNOWLEDGED' AND h.servicing_digest=v.terms_digest;

ALTER VIEW provider_communication_resources RENAME TO provider_before_beneficiaries;
CREATE VIEW provider_communication_resources AS
 SELECT r.* FROM provider_before_beneficiaries r
 WHERE NOT (r.kind='WARRANTY' AND EXISTS(SELECT FROM vendor_warranty_beneficiaries x WHERE x.warranty_id=r.resource_id))
 AND NOT (r.kind='DISPUTE' AND EXISTS(SELECT FROM vendor_warranty_claims c WHERE c.id=r.resource_id AND c.beneficiary_transfer IS NOT NULL))
 UNION ALL SELECT 'WARRANTY',b.id,coalesce(z.successor,o.workspace_id),b.recipient,'marketplace',NULL
 FROM vendor_warranty_beneficiaries b JOIN vendor_product_warranties w ON w.id=b.warranty_id
 JOIN vendor_shipments sh ON sh.id=w.shipment_id JOIN vendor_seller_orders o ON o.id=sh.order_id
 LEFT JOIN vendor_warranty_servicing z ON z.warranty_id=w.id
 WHERE w.state='ACTIVE' AND w.ends_at>now()
 UNION ALL SELECT 'DISPUTE',c.id,coalesce(z.successor,o.workspace_id),b.recipient,'marketplace',NULL
 FROM vendor_warranty_beneficiaries b JOIN vendor_product_warranties w ON w.id=b.warranty_id
 JOIN vendor_shipments sh ON sh.id=w.shipment_id JOIN vendor_seller_orders o ON o.id=sh.order_id
 JOIN vendor_warranty_claims c ON c.warranty_id=b.warranty_id AND c.beneficiary_transfer=b.id
 LEFT JOIN vendor_warranty_servicing z ON z.warranty_id=w.id
 WHERE c.state IN ('REJECTED','APPEALED');

CREATE TABLE vendor_product_claim_files (
 claim_id uuid NOT NULL,
 version bigint NOT NULL,
 media_id uuid NOT NULL,
 PRIMARY KEY(claim_id,version,media_id),
 FOREIGN KEY(claim_id,version) REFERENCES vendor_claim_history(claim_id,version)
);
CREATE TRIGGER warranty_claim_file_sealed BEFORE UPDATE OR DELETE ON vendor_product_claim_files
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
CREATE TABLE vendor_warranty_visits (
 id uuid PRIMARY KEY,
 claim_id uuid NOT NULL REFERENCES vendor_warranty_claims(id),
 claim_version bigint NOT NULL,
 starts_at timestamptz NOT NULL,
 ends_at timestamptz NOT NULL CHECK(ends_at>starts_at AND ends_at<=starts_at+interval '8 hours'),
 state text NOT NULL CHECK(state IN ('OFFERED','BOOKED','DECLINED','COMPLETED','CANCELLED')),
 purpose text NOT NULL CHECK(purpose IN ('REPAIR','REWORK','REVISIT')),
 proposed_by uuid NOT NULL REFERENCES domain_accounts(id),
 buyer_ref uuid NOT NULL,
 proof_ref uuid UNIQUE,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 CHECK((state='COMPLETED')=(proof_ref IS NOT NULL)),
 FOREIGN KEY(claim_id,claim_version) REFERENCES vendor_claim_history(claim_id,version)
);
CREATE INDEX vendor_warranty_visits_history ON vendor_warranty_visits(claim_id,id);
CREATE VIEW vendor_product_visit_status AS
 SELECT v.*,CASE WHEN state IN ('OFFERED','BOOKED') AND ends_at<=clock_timestamp() THEN 'EXPIRED' ELSE state END status
 FROM vendor_warranty_visits v;
CREATE VIEW vendor_product_visit_summaries AS
 SELECT claim_id,jsonb_agg(jsonb_build_object('id',id,'claim_version',claim_version,'purpose',purpose,
 'starts_at',starts_at,'ends_at',ends_at,'state',status) ORDER BY id) visits
 FROM vendor_product_visit_status GROUP BY claim_id;

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM vendor_warranty_invitations) OR EXISTS(SELECT FROM vendor_warranty_visits)
 OR EXISTS(SELECT FROM vendor_product_claim_files) THEN
  RAISE EXCEPTION 'retain warranty transfer, evidence and repair appointment history';
 END IF;
END $$;
-- +goose StatementEnd
DROP VIEW vendor_product_visit_summaries,vendor_product_visit_status;
DROP TABLE vendor_warranty_visits,vendor_product_claim_files;
DROP VIEW provider_communication_resources;
ALTER VIEW provider_before_beneficiaries RENAME TO provider_communication_resources;
CREATE OR REPLACE VIEW vendor_warranty_proposals AS
 SELECT v.* FROM vendor_purchase_warranty_offers v JOIN provider_handover_refs h ON h.id=v.handover_id
 JOIN provider_workspaces w ON w.id=v.successor AND w.created_by=h.decision_by
 WHERE h.state='ACKNOWLEDGED' AND h.servicing_digest=v.terms_digest;
DROP VIEW vendor_warranty_offers;
ALTER VIEW vendor_purchase_warranty_offers RENAME TO vendor_warranty_offers;
DROP VIEW vendor_current_invitations,vendor_transferable_warranties,vendor_warranty_beneficiaries;
ALTER TABLE vendor_warranty_claims DROP COLUMN beneficiary_transfer;
DROP TABLE vendor_warranty_transfers,vendor_warranty_invitations;
