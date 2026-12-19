-- +goose Up
-- A handover acknowledgment coordinates a possible change. Only a separate
-- buyer authorization changes the servicing workspace. The purchase, issuer,
-- coverage dates, returns and original debts remain with their source.
CREATE TABLE vendor_warranty_servicing (
 warranty_id uuid PRIMARY KEY REFERENCES vendor_product_warranties(id),
 handover_id uuid NOT NULL UNIQUE REFERENCES provider_handover_refs(id),
 origin uuid NOT NULL REFERENCES provider_workspaces(id),
 successor uuid NOT NULL REFERENCES provider_workspaces(id),
 buyer_ref uuid NOT NULL,
 terms_digest text NOT NULL CHECK(terms_digest ~ '^[0-9a-f]{64}$'),
 servicing_name text NOT NULL,
 effective_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 CHECK(origin<>successor)
);
ALTER TABLE vendor_warranty_claims ADD COLUMN servicing_handover uuid REFERENCES vendor_warranty_servicing(handover_id);
CREATE INDEX warranty_servicing_origin ON vendor_warranty_servicing(origin);
CREATE INDEX warranty_servicing_successor ON vendor_warranty_servicing(successor);
CREATE TRIGGER warranty_servicing_fixed BEFORE UPDATE OR DELETE ON vendor_warranty_servicing
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();

ALTER TABLE provider_handover_refs ADD COLUMN servicing_digest text
 CHECK(servicing_digest IS NULL OR (servicing_digest ~ '^[0-9a-f]{64}$' AND resource_kind='WARRANTY' AND state='ACKNOWLEDGED'));

-- The buyer sees the successor's trading name and a fingerprint of this
-- exact proposal, including covered units and any collected replacement.
CREATE VIEW vendor_warranty_offers AS
 SELECT w.id warranty_id,h.id handover_id,p.workspace_id origin,h.successor,s.buyer_ref,
 coalesce(nullif(sw.legal_name,''),a.display_name) servicing_name,
 encode(sha256(convert_to(jsonb_build_array(h.id,p.workspace_id,h.successor,sw.created_by,
 coalesce(nullif(sw.legal_name,''),a.display_name),s.buyer_ref,w.id,w.issuer,w.terms,
 extract(epoch FROM w.starts_at),extract(epoch FROM w.ends_at),items.units)::text,'UTF8')),'hex') terms_digest
 FROM provider_handover_refs h JOIN provider_privacy_requests p ON p.id=h.request_id
 JOIN vendor_product_warranties w ON w.id=h.resource_id AND w.state='ACTIVE' AND w.ends_at>clock_timestamp()
 JOIN vendor_shipments s ON s.id=w.shipment_id
 JOIN vendor_seller_orders o ON o.id=s.order_id AND o.workspace_id=p.workspace_id
 JOIN vendor_order_lines l ON l.id=s.line_id AND l.order_id=o.id
 JOIN provider_workspaces sw ON sw.id=h.successor AND sw.closed_at IS NULL
 JOIN domain_accounts a ON a.id=sw.created_by AND a.status='ACTIVE' AND a.email_verified_at IS NOT NULL
 CROSS JOIN LATERAL (SELECT jsonb_agg(jsonb_build_array(i.reservation_id,i.batch,i.serial,i.qty)
 ORDER BY i.reservation_id) units FROM vendor_warranty_items i WHERE i.warranty_id=w.id) items
 WHERE h.resource_kind='WARRANTY' AND h.role='VENDOR' AND h.state IN ('PROPOSED','ACKNOWLEDGED')
 AND p.state='BLOCKED' AND p.reason='OPEN_COMMITMENTS' AND p.outcome='APPROVED'
 AND p.owner_id<>sw.created_by AND p.workspace_id<>h.successor
 AND l.snapshot->'allow_warranty_handover'='true'::jsonb AND items.units IS NOT NULL
 AND NOT EXISTS(SELECT FROM vendor_warranty_servicing z WHERE z.warranty_id=w.id)
 AND NOT EXISTS(SELECT FROM vendor_warranty_claims c WHERE c.warranty_id=w.id AND c.state<>'ACCEPTED')
 AND NOT EXISTS(SELECT FROM vendor_returns r WHERE r.shipment_id=s.id AND r.state NOT IN ('REPLACED','REFUNDED','DECLINED'))
 AND NOT EXISTS(SELECT FROM provider_intake_paused ip WHERE ip.workspace_id=h.successor AND ip.role='VENDOR');

CREATE VIEW vendor_warranty_proposals AS
 SELECT v.* FROM vendor_warranty_offers v JOIN provider_handover_refs h ON h.id=v.handover_id
 JOIN provider_workspaces w ON w.id=v.successor AND w.created_by=h.decision_by
 WHERE h.state='ACKNOWLEDGED' AND h.servicing_digest=v.terms_digest;

-- Do not transfer a prior conversation or a separate Admin dispute.
ALTER VIEW provider_communication_resources RENAME TO provider_before_servicing_resources;
CREATE VIEW provider_communication_resources AS
 SELECT r.* FROM provider_before_servicing_resources r WHERE r.kind NOT IN ('WARRANTY','DISPUTE')
 OR NOT EXISTS(SELECT FROM vendor_warranty_servicing z WHERE z.origin=r.workspace_id AND
 (r.kind='WARRANTY' AND z.warranty_id=r.resource_id OR r.kind='DISPUTE' AND
 EXISTS(SELECT FROM vendor_warranty_claims c WHERE c.id=r.resource_id AND c.warranty_id=z.warranty_id)));

ALTER VIEW provider_open_commitments RENAME TO provider_before_servicing_commitments;
CREATE VIEW provider_open_commitments AS
 SELECT coalesce(z.successor,r.workspace_id) workspace_id,r.role,r.kind,r.resource_id
 FROM provider_before_servicing_commitments r
 LEFT JOIN vendor_warranty_claims c ON r.kind IN ('WARRANTY_CLAIM','DISPUTE') AND c.id=r.resource_id
 LEFT JOIN vendor_warranty_servicing z ON z.origin=r.workspace_id AND r.role='VENDOR'
 AND z.warranty_id=CASE WHEN r.kind='WARRANTY' THEN r.resource_id ELSE c.warranty_id END;

-- Route new notices only. The original owner keeps their historical notices.
-- +goose StatementBegin
CREATE FUNCTION route_product_warranty_notice() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE target record;
BEGIN
 SELECT z.successor,m.account_id INTO target FROM outbox_events e
 JOIN vendor_warranty_servicing z ON z.warranty_id=CASE e.event_type
 WHEN 'artisan.product_claim.changed.v1' THEN (e.payload->>'warranty_id')::uuid
 WHEN 'artisan.product_warranty.changed.v1' THEN e.aggregate_id END
 JOIN provider_workspace_memberships m ON m.workspace_id=z.successor AND m.membership='OWNER'
 WHERE e.event_id=NEW.event_id AND z.origin=NEW.workspace_id;
 IF FOUND THEN
  NEW.workspace_id:=target.successor;
  NEW.recipient_id:=target.account_id;
 END IF;
 RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER product_warranty_notice BEFORE INSERT ON provider_activity_notices
 FOR EACH ROW WHEN (NEW.template_key='artisan.provider_warranty') EXECUTE FUNCTION route_product_warranty_notice();

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM vendor_warranty_servicing)
 THEN RAISE EXCEPTION 'retain authorized warranty servicing history'; END IF;
END $$;
-- +goose StatementEnd
DROP TRIGGER product_warranty_notice ON provider_activity_notices;
DROP FUNCTION route_product_warranty_notice();
DROP VIEW provider_open_commitments;
ALTER VIEW provider_before_servicing_commitments RENAME TO provider_open_commitments;
DROP VIEW provider_communication_resources;
ALTER VIEW provider_before_servicing_resources RENAME TO provider_communication_resources;
DROP VIEW vendor_warranty_proposals;
DROP VIEW vendor_warranty_offers;
ALTER TABLE provider_handover_refs DROP COLUMN servicing_digest;
ALTER TABLE vendor_warranty_claims DROP COLUMN servicing_handover;
DROP TABLE vendor_warranty_servicing;
