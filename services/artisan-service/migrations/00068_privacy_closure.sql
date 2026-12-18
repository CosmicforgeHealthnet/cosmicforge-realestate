-- +goose Up
CREATE TABLE provider_privacy_preferences(
 account_id uuid PRIMARY KEY REFERENCES domain_accounts(id),
 consent boolean NOT NULL DEFAULT false,
 restricted boolean NOT NULL DEFAULT false,
 accessible_format text NOT NULL DEFAULT 'STANDARD' CHECK(accessible_format IN ('STANDARD','PLAIN_TEXT','LARGE_PRINT','SCREEN_READER')),
 assistant_id uuid REFERENCES domain_accounts(id),
 assisted_until timestamptz,
 version bigint NOT NULL DEFAULT 1,
 CHECK(account_id<>assistant_id),
 CHECK((assistant_id IS NULL)=(assisted_until IS NULL))
);
CREATE TABLE provider_privacy_requests(
 id uuid PRIMARY KEY,
 owner_id uuid NOT NULL REFERENCES domain_accounts(id),
 workspace_id uuid,
 role_id uuid,
 role text NOT NULL DEFAULT '',
 action text NOT NULL CHECK(action IN ('ACCESS','EXPORT','CORRECT','RESTRICT','ERASE','CLOSE','WITHDRAW')),
 detail text,
 proposed_name text,
 digest text UNIQUE NOT NULL,
 policy text NOT NULL,
 admin_case uuid UNIQUE,
 admin_version bigint,
 maker uuid,
 checker uuid,
 outcome text CHECK(outcome IN ('APPROVED','REJECTED')),
 state text NOT NULL DEFAULT 'PENDING_ADMIN' CHECK(state IN ('PENDING_ADMIN','BLOCKED','READY','REJECTED','COMPLETED')),
 reason text NOT NULL DEFAULT '',
 version bigint NOT NULL DEFAULT 1,
 created_at timestamptz NOT NULL DEFAULT now(),
 next_check timestamptz DEFAULT now(),
 valid_until timestamptz,
 resolved_at timestamptz,
 scrub_at timestamptz,
 FOREIGN KEY(workspace_id,owner_id) REFERENCES provider_workspace_memberships(workspace_id,account_id),
 FOREIGN KEY(role_id,workspace_id,role) REFERENCES provider_role_grants(id,workspace_id,role),
 CHECK((action IN ('WITHDRAW','CLOSE'))=(workspace_id IS NOT NULL)),
 CHECK((action='WITHDRAW')=(role_id IS NOT NULL)),
 CHECK(outcome IS NULL OR (admin_case IS NOT NULL AND maker IS NOT NULL AND checker IS NOT NULL AND maker<>checker AND admin_version>0))
);
CREATE INDEX provider_privacy_due ON provider_privacy_requests(next_check) WHERE next_check IS NOT NULL;
CREATE INDEX provider_privacy_retention ON provider_privacy_requests(scrub_at) WHERE scrub_at IS NOT NULL;
CREATE INDEX provider_privacy_owner ON provider_privacy_requests(owner_id,id);
CREATE UNIQUE INDEX provider_privacy_pending ON provider_privacy_requests(owner_id,action) WHERE workspace_id IS NULL AND resolved_at IS NULL;
CREATE UNIQUE INDEX provider_withdrawal_scope ON provider_privacy_requests(workspace_id,role) WHERE workspace_id IS NOT NULL AND state<>'REJECTED';
CREATE TABLE provider_handover_refs(
 id uuid PRIMARY KEY,
 request_id uuid NOT NULL REFERENCES provider_privacy_requests(id),
 resource_kind text NOT NULL,
 resource_id uuid NOT NULL,
 role text NOT NULL,
 successor uuid NOT NULL REFERENCES provider_workspaces(id),
 proposed_at timestamptz NOT NULL DEFAULT now(),
 state text NOT NULL DEFAULT 'PROPOSED' CHECK(state IN ('PROPOSED','ACKNOWLEDGED','DECLINED')),
 decided_at timestamptz,
 decision_by uuid REFERENCES domain_accounts(id)
);
CREATE UNIQUE INDEX provider_handover_open ON provider_handover_refs(request_id,resource_kind,resource_id) WHERE state<>'DECLINED';
CREATE INDEX provider_handover_target ON provider_handover_refs(successor,id);
ALTER TABLE provider_workspaces ADD COLUMN closed_at timestamptz;

-- New public offers pause on owner request. Approved existing work keeps
-- its own authority for claims, fulfillment and contract remediation.
CREATE VIEW provider_intake_paused AS
 SELECT g.workspace_id,g.role FROM provider_role_grants g
 JOIN provider_workspaces w ON w.id=g.workspace_id
 WHERE w.closed_at IS NOT NULL OR EXISTS(
 SELECT FROM provider_privacy_requests p WHERE p.workspace_id=g.workspace_id
 AND (p.role='' OR p.role=g.role) AND p.state<>'REJECTED');

-- Residual commitments are evaluated on every attempt. A handover records
-- coordination only. Acknowledgement cannot discharge a debt or warranty.
CREATE VIEW provider_open_commitments AS
 SELECT workspace_id,CASE WHEN kind IN ('JOB','QUOTE','TRADE','WORKMANSHIP') THEN 'ARTISAN' ELSE 'VENDOR' END role,kind,resource_id FROM provider_communication_resources
 UNION SELECT l.workspace_id,'VENDOR','STOCK_HOLD',r.id FROM vendor_stock_reservations r JOIN vendor_stock_lots l ON l.id=r.lot_id WHERE r.state='HELD' AND r.expires_at>now()
 UNION SELECT e.workspace_id,'VENDOR','RENTAL',r.id FROM vendor_rentals r JOIN vendor_equipment e ON e.id=r.equipment_id WHERE r.state NOT IN ('CANCELLED','EXPIRED','CLOSED') AND (r.state NOT IN ('QUOTED','HELD') OR r.expires_at>now())
 UNION SELECT p.workspace_id,'VENDOR','GOODS_QUOTE',q.id FROM vendor_commerce_quotes q CROSS JOIN LATERAL jsonb_array_elements(q.snapshot->'lines') l
 JOIN vendor_products p ON p.id=(l->>'product_id')::uuid WHERE q.expires_at>now() AND NOT EXISTS(SELECT FROM vendor_checkout_holds h WHERE h.quote_id=q.id)
 UNION SELECT workspace_id,'VENDOR','MANUFACTURING',id FROM vendor_custom_orders WHERE state NOT IN ('DELIVERED','CANCELLED','EXPIRED')
 UNION SELECT workspace_id,'VENDOR','ORDER',id FROM vendor_seller_orders WHERE state NOT IN ('COLLECTED','CANCELLED','EXPIRED')
 UNION SELECT o.workspace_id,'VENDOR','RETURN',r.id FROM vendor_returns r JOIN vendor_order_lines l ON l.id=r.line_id JOIN vendor_seller_orders o ON o.id=l.order_id WHERE r.state NOT IN ('DECLINED','REFUNDED')
 UNION SELECT w.workspace_id,'VENDOR','POS_SHIFT',s.id FROM vendor_pos_shifts s JOIN vendor_pos_registers r ON r.id=s.register_id JOIN vendor_warehouses w ON w.id=r.warehouse_id WHERE s.state<>'CLOSED'
 UNION SELECT rf.workspace_id,'VENDOR','PURCHASE_ORDER',o.id FROM vendor_purchase_orders o JOIN vendor_supplier_bids b ON b.id=o.bid_id JOIN vendor_rfq_lines l ON l.id=b.line_id JOIN vendor_rfqs rf ON rf.id=l.rfq_id WHERE o.state NOT IN ('MATCHED','CANCELLED')
 UNION SELECT b.seller_id,'VENDOR','SUPPLY_ORDER',o.id FROM vendor_purchase_orders o JOIN vendor_supplier_bids b ON b.id=o.bid_id WHERE b.seller_id IS NOT NULL AND o.state NOT IN ('MATCHED','CANCELLED')
 UNION SELECT workspace_id,role,'INVOICE',id FROM provider_invoice_balances WHERE outstanding_minor>0 OR exception
 UNION SELECT workspace_id,role,'DISPUTE',id FROM provider_feedback_status WHERE kind IN ('REPORT','APPEAL') AND decision IS NULL
 UNION SELECT f.workspace_id,f.role,'INSURANCE_CLAIM',c.id FROM provider_insurance_claims c JOIN provider_feedback f ON f.id=c.incident_id WHERE c.state NOT IN ('REPAIR','REPLACEMENT','DECLINED')
 UNION SELECT c.workspace_id,c.role,'LEGAL_HOLD',h.contact_id FROM provider_crm_holds h JOIN provider_crm_contacts c ON c.id=h.contact_id
 UNION SELECT i.workspace_id,'VENDOR','PROJECT_ORDER',o.id FROM project_supply_orders o JOIN project_supply_offers b ON b.id=o.offer_id JOIN project_supply_invites i ON i.request_id=b.request_id AND i.listing_id=b.listing_id WHERE o.expired_at IS NULL AND o.received<b.qty
 UNION SELECT workspace_id,CASE WHEN action='SUPPLY_SERVICE' THEN 'ARTISAN' ELSE 'VENDOR' END,'MANAGED_SUPPLY',id FROM managed_supply_requests WHERE state NOT IN ('CANCELLED','ACCEPTED')
 UNION SELECT s.workspace_id,'ARTISAN','BOOKING_HOLD',b.id FROM artisan_service_bookings b JOIN artisan_service_slots t ON t.id=b.slot_id JOIN artisan_services s ON s.id=t.service_id WHERE b.state='HELD' AND b.expires_at>now()
 UNION SELECT s.workspace_id,'ARTISAN','WORKMANSHIP_CLAIM',c.id FROM vendor_warranty_claims c JOIN artisan_workmanship_warranties w ON w.id=c.workmanship_id JOIN artisan_service_bookings b ON b.id=w.booking_id JOIN artisan_service_slots t ON t.id=b.slot_id JOIN artisan_services s ON s.id=t.service_id WHERE c.state<>'ACCEPTED'
 UNION SELECT o.workspace_id,'VENDOR','WARRANTY_CLAIM',c.id FROM vendor_warranty_claims c JOIN vendor_product_warranties w ON w.id=c.warranty_id JOIN vendor_shipments h ON h.id=w.shipment_id JOIN vendor_order_lines l ON l.id=h.line_id JOIN vendor_seller_orders o ON o.id=l.order_id WHERE c.state<>'ACCEPTED'
 UNION SELECT w.id,'ARTISAN','BUSINESS_QUOTE',q.id FROM quote_requests q JOIN provider_workspaces w ON w.created_by=q.artisan_account_id AND w.legal_type='INDIVIDUAL' WHERE q.state IN ('REQUESTED','SUBMITTED')
 UNION SELECT w.id,'ARTISAN','OWNER_ASSIGNMENT',r.id FROM owner_work_requests r JOIN provider_workspaces w ON w.created_by=r.provider_ref AND w.legal_type='INDIVIDUAL' WHERE r.status NOT IN ('CANCELLED','COMPLETED')
 UNION SELECT w.id,'ARTISAN','BUSINESS_WORK',r.id FROM work_requests r JOIN provider_workspaces w ON w.created_by=r.artisan_account_id AND w.legal_type='INDIVIDUAL' WHERE r.state IN ('OFFERED','ACCEPTED','ON_SITE')
 UNION SELECT w.id,'ARTISAN','BUSINESS_WARRANTY',r.id FROM warranties r JOIN provider_workspaces w ON w.created_by=r.artisan_account_id AND w.legal_type='INDIVIDUAL' WHERE r.state='CLAIMED' OR r.state='ACTIVE' AND r.expires_at>now()
 UNION SELECT w.id,'ARTISAN','OWNER_WORK',r.id FROM owner_work_requests r JOIN owner_work_quotes q ON q.work_request_id=r.id JOIN provider_workspaces w ON w.created_by=q.artisan_account_id AND w.legal_type='INDIVIDUAL' WHERE r.status NOT IN ('CANCELLED','COMPLETED') AND (r.selected_quote_id=q.id OR r.selected_quote_id IS NULL AND (q.valid_until IS NULL OR q.valid_until>now()));

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM provider_privacy_requests) OR EXISTS(SELECT FROM provider_privacy_preferences) THEN RAISE EXCEPTION 'retain privacy and closure decisions'; END IF;
END
$$;
-- +goose StatementEnd
DROP VIEW provider_open_commitments,provider_intake_paused;
ALTER TABLE provider_workspaces DROP COLUMN closed_at;
DROP TABLE provider_handover_refs,provider_privacy_requests,provider_privacy_preferences;
