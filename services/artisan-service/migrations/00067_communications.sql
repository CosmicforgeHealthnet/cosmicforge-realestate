-- +goose Up
-- Derive authority from live obligations on every local access. A context
-- never transfers access to a second resource or a replacement assignment.
CREATE VIEW provider_communication_resources AS
 WITH jobs AS (
 SELECT b.id,b.visit_state,b.state,b.buyer_ref,s.workspace_id,b.slot_id,t.ends_at
 FROM artisan_service_bookings b JOIN artisan_service_slots t ON t.id=b.slot_id
 JOIN artisan_services s ON s.id=t.service_id
 ), goods AS (
 SELECT o.id,o.workspace_id,q.buyer_ref,o.state,o.expires_at FROM vendor_seller_orders o
 JOIN vendor_checkout_holds h ON h.id=o.hold_id JOIN vendor_commerce_quotes q ON q.id=h.quote_id
 )
 SELECT 'ORDER'::text kind,id resource_id,workspace_id,buyer_ref,'marketplace'::text buyer_domain,NULL::uuid booking_id FROM goods
 WHERE state IN ('PAID','PARTIAL','EXCEPTION') OR state IN ('AWAITING_SELLER','AWAITING_PAYMENT','PAYMENT_PENDING') AND expires_at>now()
 UNION ALL SELECT 'DELIVERY',d.id,g.workspace_id,g.buyer_ref,'marketplace',NULL FROM vendor_shipments d JOIN goods g ON g.id=d.order_id WHERE d.state NOT IN ('ACCEPTED','CANCELLED')
 UNION ALL SELECT 'WARRANTY',c.id,g.workspace_id,g.buyer_ref,'marketplace',NULL FROM vendor_product_warranties c JOIN vendor_shipments d ON d.id=c.shipment_id JOIN goods g ON g.id=d.order_id WHERE c.ends_at>now() AND c.state='ACTIVE'
 UNION ALL SELECT 'DISPUTE',c.id,g.workspace_id,g.buyer_ref,'marketplace',NULL FROM vendor_warranty_claims c JOIN vendor_product_warranties w ON w.id=c.warranty_id JOIN vendor_shipments d ON d.id=w.shipment_id JOIN goods g ON g.id=d.order_id WHERE c.state IN ('REJECTED','APPEALED')
 UNION ALL SELECT 'RENTAL',r.id,e.workspace_id,r.buyer_ref,'marketplace',NULL FROM vendor_rentals r JOIN vendor_equipment e ON r.equipment_id=e.id WHERE r.state IN ('CONFIRMED','OUT','OVERDUE','BREAKDOWN','RETURNED','REVIEW','DISPUTED')
 UNION ALL SELECT 'QUOTE',j.id,s.workspace_id,j.buyer_ref,'marketplace',NULL FROM artisan_job_requests j JOIN artisan_services s ON s.id=j.service_id WHERE j.buyer_ref<>j.id AND j.state IN ('OPEN','ASSESSED','QUOTED') AND (j.demand->>'deadline')::timestamptz>now()
 UNION ALL SELECT 'JOB',j.id,j.workspace_id,j.buyer_ref,'marketplace',j.id FROM jobs j WHERE j.state='CONFIRMED' AND j.visit_state NOT IN ('COMPLETED','ACCESS_DENIED','NO_SHOW') AND NOT EXISTS(SELECT FROM project_supply_requests p WHERE p.id=j.buyer_ref)
 UNION ALL SELECT 'TRADE',j.id,j.workspace_id,p.contractor,'professional-services',j.id FROM jobs j JOIN project_supply_requests p ON p.job_id=j.buyer_ref WHERE p.deadline>now() AND j.state='CONFIRMED' AND j.visit_state NOT IN ('COMPLETED','ACCESS_DENIED','NO_SHOW')
 UNION ALL SELECT 'WORKMANSHIP',w.id,j.workspace_id,j.buyer_ref,'marketplace',NULL FROM artisan_workmanship_warranties w JOIN jobs j ON j.id=w.booking_id WHERE w.ends_at>now() AND w.state='ACTIVE' AND NOT EXISTS(SELECT FROM project_supply_requests p WHERE p.id=j.buyer_ref);
CREATE TABLE provider_communication_contexts (
 id uuid PRIMARY KEY,
 kind text NOT NULL,
 resource_id uuid NOT NULL,
 conversation_ref uuid UNIQUE,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 UNIQUE(kind,resource_id)
);
CREATE TABLE provider_communication_grants (
 id uuid PRIMARY KEY,
 context_id uuid NOT NULL REFERENCES provider_communication_contexts(id),
 member_domain text NOT NULL CHECK(member_domain IN ('artisan','marketplace','professional-services')),
 member_id uuid NOT NULL,
 assignment_id uuid REFERENCES artisan_crew_assignments(id),
 principal_id uuid,
 state text NOT NULL CHECK(state IN ('PENDING_AUTHORITY','ACTIVE','REVOKING','REVOKED')),
 expires_at timestamptz NOT NULL,
 next_attempt timestamptz NOT NULL DEFAULT now(),
 lease_until timestamptz,
 version bigint NOT NULL DEFAULT 1,
 CHECK(state<>'ACTIVE' OR principal_id IS NOT NULL)
);
CREATE UNIQUE INDEX provider_communication_member ON provider_communication_grants(context_id,member_domain,member_id) WHERE state<>'REVOKED';
CREATE INDEX provider_communication_work ON provider_communication_grants(next_attempt) WHERE state<>'REVOKED';
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM provider_communication_contexts) THEN RAISE EXCEPTION 'retain conversation references and revocations'; END IF;
END $$;
-- +goose StatementEnd
DROP TABLE provider_communication_grants,provider_communication_contexts;
DROP VIEW provider_communication_resources;
