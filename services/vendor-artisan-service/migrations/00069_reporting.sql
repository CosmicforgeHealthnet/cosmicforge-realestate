-- +goose Up
CREATE TABLE provider_package_budgets(
 package_id uuid PRIMARY KEY REFERENCES provider_mixed_packages(id),
 approved_by uuid NOT NULL REFERENCES domain_accounts(id),
 goods_minor bigint NOT NULL CHECK(goods_minor>0),
 labour_minor bigint NOT NULL CHECK(labour_minor>0),
 approved_at timestamptz NOT NULL DEFAULT now()
);
CREATE TRIGGER fixed_package_budget BEFORE UPDATE OR DELETE ON provider_package_budgets FOR EACH ROW EXECUTE FUNCTION vendor_stock_immutable();
CREATE TABLE provider_dashboard_preferences(
 workspace_id uuid NOT NULL REFERENCES provider_workspaces(id),
 actor_id uuid NOT NULL REFERENCES domain_accounts(id),
 selected text NOT NULL CHECK(selected IN ('VENDOR','ARTISAN','ALL')),
 updated_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(workspace_id,actor_id)
);
CREATE TABLE provider_report_requests(
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL REFERENCES provider_workspaces(id),
 actor_id uuid NOT NULL REFERENCES domain_accounts(id),
 session_id uuid NOT NULL,
 filters jsonb NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 valid_until timestamptz NOT NULL DEFAULT now()+interval '20 minutes',
 state text NOT NULL DEFAULT 'PENDING' CHECK(state IN ('PENDING','READY','DENIED')),
 snapshot jsonb,
 CHECK((state='READY')=(snapshot IS NOT NULL))
);
CREATE INDEX provider_report_pending ON provider_report_requests(id) WHERE state='PENDING';
CREATE INDEX provider_report_expiry ON provider_report_requests(valid_until);
CREATE TABLE provider_metric_projections(
 workspace_id uuid PRIMARY KEY REFERENCES provider_workspaces(id),
 requested_at timestamptz NOT NULL DEFAULT now(),
 next_build timestamptz NOT NULL DEFAULT now(),
 as_of timestamptz,
 revision bigint NOT NULL DEFAULT 0,
 snapshot jsonb
);
CREATE INDEX provider_metric_due ON provider_metric_projections(next_build);
CREATE TABLE provider_recommendations(
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL REFERENCES provider_workspaces(id),
 requested_by uuid NOT NULL REFERENCES domain_accounts(id),
 filters jsonb NOT NULL,
 rules_version text NOT NULL,
 result jsonb NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now()
);

-- Keep a source record in one cohort. Orders spanning branches or categories
-- have no single such attribution and are excluded from filtered revenue.
CREATE VIEW provider_activity_dimensions AS
SELECT 'GOODS'::text source,o.id source_id,o.workspace_id,o.created_at occurred_at,q.buyer_ref,
 coalesce(x.quote_id,o.id) transaction_id,b.warehouse_id,c.category_key
 FROM vendor_seller_orders o JOIN vendor_checkout_holds h ON h.id=o.hold_id JOIN vendor_commerce_quotes q ON q.id=h.quote_id
 LEFT JOIN provider_mixed_checkouts x ON x.order_id=o.id
 CROSS JOIN LATERAL (SELECT CASE WHEN count(DISTINCT r.warehouse_id)=1 THEN min(r.warehouse_id::text)::uuid END warehouse_id
 FROM vendor_pickup_reservations r WHERE r.hold_id=o.hold_id AND EXISTS(SELECT FROM vendor_warehouses w WHERE w.id=r.warehouse_id AND w.workspace_id=o.workspace_id)) b
 CROSS JOIN LATERAL (SELECT CASE WHEN count(DISTINCT cc.category_key)=1 AND count(*)=count(cc.category_key) THEN min(cc.category_key) END category_key
 FROM vendor_order_lines l LEFT JOIN vendor_publication_reviews pr ON pr.product_id=(l.snapshot->>'product_id')::uuid AND pr.version=(l.snapshot->>'product_version')::bigint
 LEFT JOIN provider_category_verification_cases cc ON cc.id=pr.category_case_id WHERE l.order_id=o.id)c
UNION ALL
SELECT 'SERVICE',b.id,s.workspace_id,b.created_at,b.buyer_ref,coalesce(x.quote_id,b.id),NULL,c.category_key
 FROM artisan_service_bookings b JOIN artisan_service_slots t ON t.id=b.slot_id JOIN artisan_services s ON s.id=t.service_id
 LEFT JOIN provider_mixed_checkouts x ON x.booking_id=b.id LEFT JOIN artisan_service_reviews r ON r.service_id=t.service_id AND r.version=t.service_version
 LEFT JOIN provider_category_verification_cases c ON c.id=r.category_case_id
UNION ALL
SELECT 'MANUFACTURING',o.id,o.workspace_id,o.created_at,o.buyer_ref,o.id,p.warehouse_id,c.category_key
 FROM vendor_custom_orders o LEFT JOIN vendor_production_orders p ON p.order_id=o.id
 LEFT JOIN vendor_publication_reviews r ON r.product_id=o.product_id AND r.version=o.product_version
 LEFT JOIN provider_category_verification_cases c ON c.id=r.category_case_id
UNION ALL
SELECT 'RENTAL',r.id,e.workspace_id,r.starts_at,r.buyer_ref,r.id,e.warehouse_id,c.category_key
 FROM vendor_rentals r JOIN vendor_equipment e ON e.id=r.equipment_id
 LEFT JOIN vendor_publication_reviews pr ON pr.product_id=e.product_id AND pr.version=e.product_version
 LEFT JOIN provider_category_verification_cases c ON c.id=pr.category_case_id
UNION ALL
SELECT 'POS',p.id,w.workspace_id,p.occurred_at,NULL,p.id,w.id,c.category_key
 FROM vendor_pos_receipts p JOIN vendor_pos_registers r ON r.id=p.register_id JOIN vendor_warehouses w ON w.id=r.warehouse_id
 CROSS JOIN LATERAL (SELECT CASE WHEN count(DISTINCT cc.category_key)=1 AND count(*)=count(cc.category_key) THEN min(cc.category_key) END category_key
 FROM jsonb_array_elements(p.lines) l LEFT JOIN vendor_publication_reviews pr ON pr.product_id=(l->>'product_id')::uuid AND pr.version=(l->>'product_version')::bigint
 LEFT JOIN provider_category_verification_cases cc ON cc.id=pr.category_case_id)c
 WHERE p.number IS NOT NULL
UNION ALL
SELECT 'SUPPLY',o.id,b.seller_id,o.approved_at,NULL,o.id,NULL,NULL FROM vendor_purchase_orders o JOIN vendor_supplier_bids b ON b.id=o.bid_id WHERE b.seller_id IS NOT NULL;

-- Physical units retain SKU and unit of measure. Only actual stock changes
-- affect historical quantities. Temporary holds do not create turnover.
CREATE VIEW provider_inventory_history AS
SELECT lot_id,created_at observed_at,CASE WHEN action='RECEIVE' THEN qty ELSE -qty END delta,
 CASE WHEN action='HANDOVER' THEN qty ELSE 0 END sold FROM vendor_stock_movements WHERE action IN ('RECEIVE','HANDOVER','CONSUME','REPLACE')
UNION ALL SELECT lot_id,recorded_at,CASE WHEN action='DISPATCH' THEN -qty ELSE qty END,0 FROM vendor_transfer_movements
UNION ALL SELECT m.lot_id,CASE WHEN m.action='SALE' THEN p.occurred_at ELSE a.created_at END,
 CASE WHEN m.action='SALE' THEN -m.qty ELSE m.qty END,CASE WHEN m.action='SALE' THEN m.qty ELSE -m.qty END
 FROM vendor_pos_movements m JOIN vendor_pos_receipts p ON p.id=m.receipt_id LEFT JOIN vendor_pos_adjustments a ON a.receipt_id=p.id
UNION ALL SELECT b.lot_id,o.dispatched_at,-b.qty,b.qty FROM project_supply_orders o JOIN project_supply_offers b ON o.offer_id=b.id WHERE o.dispatched_at IS NOT NULL;

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM provider_package_budgets) OR EXISTS(SELECT FROM provider_dashboard_preferences) OR EXISTS(SELECT FROM provider_report_requests)
 OR EXISTS(SELECT FROM provider_recommendations) THEN RAISE EXCEPTION 'retain reporting requests and preferences'; END IF;
END
$$;
-- +goose StatementEnd
DROP VIEW provider_inventory_history,provider_activity_dimensions;
DROP TABLE provider_package_budgets,provider_recommendations,provider_metric_projections,provider_report_requests,provider_dashboard_preferences;
