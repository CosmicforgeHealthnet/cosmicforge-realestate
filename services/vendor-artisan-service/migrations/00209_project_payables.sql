-- +goose Up
-- The BOQ request, accepted offer/quote and supplier identity are joined
-- here, never supplied by a customer, contractor or payment caller.
CREATE VIEW provider_project_payables AS
SELECT p.id AS request_id,p.kind,p.line_id,p.contract_id,p.source_domain,p.grant_id,p.digest AS schedule_digest,
 p.boq_version,p.contractor,p.inspector,p.item,p.ceiling,
 o.id AS reference_id,i.id AS invoice_id,w.id AS workspace_id,w.created_by AS seller,
 v.product_id AS listing_id,c.category_key,i.amount AS amount_minor,i.digest AS evidence_digest,
 coalesce(m.receipt_digest,'') AS receipt_digest
FROM project_supply_requests p
JOIN project_supply_offers a ON a.request_id=p.id
JOIN project_supply_invites x ON x.request_id=p.id AND x.listing_id=a.listing_id
JOIN project_supply_orders o ON o.offer_id=a.id AND o.expired_at IS NULL AND o.dispatched_at IS NOT NULL
JOIN project_supplier_invoices i ON i.order_id=o.id AND i.seller=a.seller AND i.amount=a.amount AND i.quantity=a.qty
JOIN provider_workspaces w ON w.id=x.workspace_id AND w.created_by=i.seller
JOIN vendor_products product ON product.id=x.listing_id AND product.workspace_id=w.id AND product.category_type_id=p.type_id
JOIN vendor_publication_reviews v ON v.product_id=product.id AND v.version=x.listing_version AND v.decision='KEEP'
JOIN provider_category_verification_cases c ON c.id=v.category_case_id AND c.workspace_id=w.id AND c.provider_role='VENDOR'
LEFT JOIN project_invoice_matches m ON m.invoice_id=i.id AND m.principal=p.contractor AND o.received=i.quantity
WHERE p.kind='MATERIAL' AND p.item->>'invoice_required'='true' AND i.amount<=p.committed
UNION ALL
SELECT p.id,p.kind,p.line_id,p.contract_id,p.source_domain,p.grant_id,p.digest,p.boq_version,p.contractor,p.inspector,p.item,p.ceiling,
 b.id,NULL::uuid,w.id,w.created_by,s.id,c.category_key,p.committed,q.digest,
 CASE WHEN b.visit_state='COMPLETED' AND EXISTS (
   SELECT FROM artisan_visit_history h WHERE h.booking_id=b.id AND h.state='COMPLETED' AND h.action='accept'
   AND h.actor_domain='professional-services' AND h.actor_ref=p.inspector AND h.digest=b.report_digest
 ) THEN b.report_digest ELSE '' END
FROM project_supply_requests p
JOIN artisan_job_requests j ON j.id=p.job_id AND j.buyer_ref=p.id AND j.state='ACCEPTED'
JOIN artisan_service_bookings b ON b.id=j.booking_id AND b.buyer_ref=p.id AND b.state='CONFIRMED'
JOIN artisan_job_quotes q ON q.request_id=j.id AND q.digest=b.snapshot#>>'{quote,digest}'
 AND q.id::text=b.snapshot#>>'{quote,id}' AND q.terms->>'total_minor'=p.committed::text
JOIN artisan_service_slots slot ON slot.id=b.slot_id AND slot.service_id=j.service_id AND slot.service_version=j.service_version
JOIN artisan_services s ON s.id=j.service_id AND s.service_type_id=p.type_id
JOIN provider_workspaces w ON w.id=s.workspace_id
JOIN artisan_service_reviews v ON v.service_id=s.id AND v.version=j.service_version AND v.decision='KEEP'
JOIN provider_category_verification_cases c ON c.id=v.category_case_id AND c.workspace_id=w.id AND c.provider_role='ARTISAN'
WHERE p.kind='TRADE' AND p.allocated=p.qty AND p.committed>0;

-- A completed registration is evidence of a payee mandate only. Payment
-- owns balances, debits and settlements. One authority per approved charge.
CREATE TABLE project_earnings_authorities (
 charge_id uuid PRIMARY KEY,
 source_domain text NOT NULL CHECK(source_domain IN ('individual-owner','business-operations')),
 sponsor_id uuid NOT NULL,
 grant_id uuid NOT NULL,
 request_id uuid NOT NULL REFERENCES project_supply_requests(id),
 reference_id uuid NOT NULL,
 workspace_id uuid NOT NULL REFERENCES provider_workspaces(id),
 seller uuid NOT NULL REFERENCES domain_accounts(id),
 charge_digest text NOT NULL UNIQUE CHECK(charge_digest ~ '^[0-9a-f]{64}$'),
 wallet_ref uuid NOT NULL,
 proof_ref uuid NOT NULL,
 net_minor bigint NOT NULL CHECK(net_minor>0),
 expires_at timestamptz NOT NULL,
 registered_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE TRIGGER project_earnings_immutable BEFORE UPDATE OR DELETE ON project_earnings_authorities
 FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM project_earnings_authorities) THEN RAISE EXCEPTION 'retain project payee authorities'; END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE project_earnings_authorities;
DROP VIEW provider_project_payables;
