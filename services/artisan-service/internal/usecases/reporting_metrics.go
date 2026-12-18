package usecases

// Calculate all facts from one PostgreSQL statement snapshot. Every sales
// component has one source ID. A mixed installation shares a transaction
// reference with its seller order but contributes only its labour allocation.
const reportQuery = `WITH dimensions AS MATERIALIZED (
 SELECT d.* FROM provider_activity_dimensions d WHERE workspace_id=$1
 AND (($2 IN ('VENDOR','ALL') AND d.source<>'SERVICE') OR ($2 IN ('ARTISAN','ALL') AND d.source='SERVICE'))
 AND ($3::uuid IS NULL OR d.warehouse_id=$3) AND ($4='' OR d.category_key=$4)
 AND d.occurred_at>=$5 AND d.occurred_at<$6
), facts AS MATERIALIZED (
 SELECT d.source,d.source_id,d.buyer_ref,d.transaction_id,s.role,s.amount_minor,s.tax_minor,s.fee_minor,s.deposit_minor,
 s.verified_minor,s.cash_minor,s.refunded_minor,s.inventory_cost_minor,s.source_state,
 greatest(0,s.verified_minor+s.cash_minor-greatest(s.refunded_minor,s.deposit_minor)) gross
 FROM dimensions d JOIN provider_commercial_sources s USING(source,source_id,workspace_id)
 WHERE s.direction='RECEIVABLE' AND (s.source<>'POS' OR s.eligible OR s.source_state IN ('VOID','RETURN','REFUND_PENDING','REVIEW','REFUNDED','PAYMENT_REVERSED','PAYMENT_REVIEW'))
), paid AS MATERIALIZED (
 SELECT *,CASE WHEN tax_minor IS NOT NULL AND fee_minor IS NOT NULL AND verified_minor+cash_minor=amount_minor AND refunded_minor<=deposit_minor
 AND source_state NOT IN ('PAYMENT_REVERSED','PAYMENT_REVIEW','REFUND_PENDING','REVIEW')
 THEN gross-tax_minor-fee_minor END net FROM facts WHERE verified_minor+cash_minor>0
), releases AS (
 SELECT count(*) FILTER(WHERE released_minor IS NOT NULL) known_components,count(*) FILTER(WHERE released_minor IS NULL) missing_components,
 sum(released_minor) released_minor,sum(net-released_minor) FILTER(WHERE released_minor IS NOT NULL) unreleased_minor,
 min(checked_at) FILTER(WHERE released_minor IS NOT NULL) oldest_check
 FROM paid f LEFT JOIN provider_release_readbacks r USING(source,source_id) WHERE f.verified_minor>0
), expenses AS (
 SELECT x.role,sum(x.amount_minor) cost FROM provider_expenses x
 LEFT JOIN provider_commercial_invoices i ON i.id=x.invoice_id AND i.workspace_id=x.workspace_id
 WHERE x.workspace_id=$1 AND ($2='ALL' OR x.role=$2) AND ($3::uuid IS NULL OR x.warehouse_id=$3)
 AND x.occurred_at>=$5 AND x.occurred_at<$6 AND ($4='' OR EXISTS(SELECT FROM provider_activity_dimensions d WHERE d.source=i.source AND d.source_id=i.source_id AND d.category_key=$4 AND d.workspace_id=$1))
 GROUP BY x.role
), finances AS (
 SELECT count(DISTINCT transaction_id) transactions,count(*) components,
 coalesce(sum(verified_minor),0) verified_minor,coalesce(sum(cash_minor),0) cash_minor,
 coalesce(sum(refunded_minor),0) refunds_minor,coalesce(sum(deposit_minor),0) deposits_minor,
 coalesce(sum(gross),0) gross_minor,sum(fee_minor) fees_minor,sum(tax_minor) tax_minor,
 count(*) FILTER(WHERE net IS NULL) missing_net_basis,
 (SELECT count(*) FROM facts WHERE source_state IN ('PAYMENT_REVERSED','PAYMENT_REVIEW','REFUND_PENDING','REVIEW')) payment_reviews,
 (SELECT count(*) FROM facts WHERE source_state='PAYMENT_REVERSED') reversed_components,
 CASE WHEN count(net)=count(*) THEN sum(net) END net_minor,
 coalesce(sum(inventory_cost_minor),0) manufacturing_cost_minor,
 coalesce((SELECT sum(cost) FROM expenses),0) expenses_minor,
 CASE WHEN count(net)=count(*) THEN sum(net-inventory_cost_minor)-coalesce((SELECT sum(cost) FROM expenses),0) END margin_on_recorded_costs_minor
 FROM paid
), roles AS (
 SELECT role,source,count(*) components,sum(gross) gross_minor,sum(verified_minor) verified_minor,sum(cash_minor) cash_minor,
 CASE WHEN count(net)=count(*) THEN sum(net) END net_minor FROM paid GROUP BY role,source
), receivables AS (
 SELECT direction,count(*) documents,sum(i.outstanding_minor) FILTER(WHERE NOT i.exception) outstanding_minor,
 count(*) FILTER(WHERE i.exception) exceptions,count(*) FILTER(WHERE NOT i.exception AND i.outstanding_minor>0 AND i.due_at<now()) overdue
 FROM provider_invoice_balances i WHERE workspace_id=$1 AND ($2='ALL' OR i.role=$2)
 AND ($3::uuid IS NULL OR i.warehouse_id=$3) AND i.issued_at>=$5 AND i.issued_at<$6 AND ($4='' OR EXISTS(SELECT FROM dimensions d WHERE d.source=i.source AND d.source_id=i.source_id))
 GROUP BY direction
), returns AS (
 SELECT count(*) requests,count(*) FILTER(WHERE EXISTS(SELECT FROM vendor_return_followups f WHERE f.return_id=r.id AND f.escalated_at IS NOT NULL)) escalated,
 count(*) FILTER(WHERE EXISTS(SELECT FROM vendor_return_followups f WHERE f.return_id=r.id AND f.version=r.version AND f.due_at<=now())) overdue,
 count(*) FILTER(WHERE r.state IN ('REQUESTED','AUTHORIZED','RECEIVED','INSPECTED','PENDING_PAYMENT','FAILED')) unresolved
 FROM vendor_returns r JOIN vendor_order_lines l ON l.id=r.line_id JOIN dimensions d ON d.source='GOODS' AND d.source_id=l.order_id
), shipments AS (
 SELECT count(*) FILTER(WHERE x.inspected_at IS NOT NULL) inspected,count(*) FILTER(WHERE x.inspected_at>w.ends_at) late,
 count(*) FILTER(WHERE x.state IN ('DAMAGED','SHORTAGE')) exceptions,
 count(*) FILTER(WHERE j.state='DELIVERED') delivered,
 count(*) FILTER(WHERE j.state='DELIVERED' AND j.updated_at>w.ends_at) delivery_reported_late,
 count(*) FILTER(WHERE j.state='DELIVERED' AND x.inspected_at IS NULL) awaiting_inspection,
 count(*) FILTER(WHERE j.state='FAILED') delivery_failed,
 count(*) FILTER(WHERE j.state='CANCELLED') delivery_cancelled,
 count(*) FILTER(WHERE j.state IN ('BOOKING','BOOKED','DISPATCHED','CANCELLING') AND w.ends_at<=now()) delivery_overdue,
 coalesce((SELECT jsonb_agg(to_jsonb(queue) ORDER BY queue.window_end,queue.warehouse_id,queue.region,queue.mode,queue.state) FROM (
 SELECT wx.warehouse_id,min(wx.ends_at) window_end,dx.mode,dx.region,tx.state,count(*) shipments
 FROM vendor_shipments sx JOIN vendor_pickup_windows wx ON wx.id=sx.window_id
 JOIN vendor_delivery_requests dx ON dx.shipment_id=sx.id JOIN vendor_transport_jobs tx ON tx.shipment_id=sx.id
 JOIN dimensions a ON a.source='GOODS' AND a.source_id=sx.order_id
 WHERE sx.state IN ('PICKED','PACKED','READY') AND tx.state IN ('BOOKED','DISPATCHED','FAILED','CANCELLED','CANCELLING','DELIVERED')
 GROUP BY wx.warehouse_id,dx.mode,dx.region,tx.state ORDER BY min(wx.ends_at),wx.warehouse_id,dx.region,dx.mode,tx.state LIMIT 20) queue),'[]'::jsonb) delivery_queue
 FROM vendor_shipments x JOIN vendor_pickup_windows w ON w.id=x.window_id JOIN dimensions d ON d.source='GOODS' AND d.source_id=x.order_id
 LEFT JOIN vendor_transport_jobs j ON j.shipment_id=x.id
), orders AS (
 SELECT count(*) orders,count(*) FILTER(WHERE o.state='COLLECTED') collected,count(*) FILTER(WHERE o.state='CANCELLED') cancelled,
 count(*) FILTER(WHERE o.state='AWAITING_SELLER' AND o.expires_at>now()) awaiting_seller,
 count(*) FILTER(WHERE o.state='PAYMENT_PENDING') payment_pending
 FROM vendor_seller_orders o JOIN dimensions d ON d.source='GOODS' AND d.source_id=o.id
), jobs AS (
 SELECT count(*) bookings,count(*) FILTER(WHERE b.state='CONFIRMED') confirmed,
 count(*) FILTER(WHERE b.state='CANCELLED') cancelled,count(*) FILTER(WHERE b.visit_state='COMPLETED') completed,
 count(*) FILTER(WHERE b.visit_state='NO_SHOW') no_show,
 count(*) FILTER(WHERE b.state='CONFIRMED' AND b.visit_state='SCHEDULED') scheduled,
 count(*) FILTER(WHERE EXISTS(SELECT FROM artisan_visit_history h WHERE h.booking_id=b.id AND h.state='REWORK')) reworked,
 count(*) FILTER(WHERE b.contract_id IS NOT NULL) recurring_visits
 FROM artisan_service_bookings b JOIN dimensions d ON d.source='SERVICE' AND d.source_id=b.id
), quotes AS (
 SELECT count(*) FILTER(WHERE j.state='ACCEPTED') accepted,count(*) FILTER(WHERE EXISTS(SELECT FROM artisan_job_quotes q WHERE q.request_id=j.id)) quoted,
 count(*) FILTER(WHERE j.state='OPEN') open
 FROM artisan_job_requests j JOIN artisan_services s ON s.id=j.service_id
 LEFT JOIN artisan_service_reviews r ON r.service_id=j.service_id AND r.version=j.service_version
 LEFT JOIN provider_category_verification_cases c ON c.id=r.category_case_id
 WHERE s.workspace_id=$1 AND ($4='' OR c.category_key=$4) AND j.created_at>=$5 AND j.created_at<$6
), capacity AS (
 SELECT count(*) available_slots,count(*) FILTER(WHERE EXISTS(SELECT FROM artisan_service_bookings b WHERE b.slot_id=t.id AND b.state='CONFIRMED')) confirmed_slots
 FROM artisan_service_slots t JOIN artisan_services s ON s.id=t.service_id
 LEFT JOIN artisan_service_reviews r ON r.service_id=s.id AND r.version=t.service_version
 LEFT JOIN provider_category_verification_cases c ON c.id=r.category_case_id
 WHERE s.workspace_id=$1 AND ($4='' OR c.category_key=$4) AND t.starts_at>=$5 AND t.starts_at<$6 AND t.closed_at IS NULL
), crew AS (
 SELECT count(DISTINCT a.shift_id) assigned_shifts,count(*) FILTER(WHERE a.arrived_at IS NOT NULL) arrivals,
 count(*) FILTER(WHERE a.departed_at IS NOT NULL) departures
 FROM artisan_crew_assignments a JOIN dimensions d ON d.source='SERVICE' AND d.source_id=a.booking_id WHERE a.released_at IS NULL
), scoped_claims AS (
 SELECT c.* FROM vendor_warranty_claims c
 LEFT JOIN vendor_product_warranties p ON p.id=c.warranty_id LEFT JOIN vendor_shipments s ON s.id=p.shipment_id
 LEFT JOIN artisan_workmanship_warranties w ON w.id=c.workmanship_id
 LEFT JOIN artisan_service_warranties sw ON sw.id=c.service_warranty_id
 JOIN dimensions d ON d.source_id=coalesce(w.booking_id,sw.booking_id,s.order_id) AND d.source=CASE WHEN c.warranty_id IS NULL THEN 'SERVICE' ELSE 'GOODS' END
 WHERE c.servicing_handover IS NULL
 UNION ALL
 SELECT c.* FROM vendor_warranty_claims c JOIN vendor_warranty_servicing z ON z.handover_id=c.servicing_handover
 JOIN vendor_product_warranties w ON w.id=c.warranty_id JOIN vendor_shipments sh ON sh.id=w.shipment_id
 JOIN provider_activity_dimensions d ON d.source='GOODS' AND d.source_id=sh.order_id AND d.workspace_id=z.origin
 WHERE z.successor=$1 AND $2 IN ('VENDOR','ALL') AND $3::uuid IS NULL AND ($4='' OR d.category_key=$4)
 AND c.submitted_at>=$5 AND c.submitted_at<$6
), claims AS (
 SELECT c.*,row_number() OVER(PARTITION BY c.warranty_id,c.workmanship_id,c.service_warranty_id ORDER BY c.submitted_at,c.id) claim_ordinal,
 row_number() OVER(PARTITION BY c.warranty_id,c.covered_reservation ORDER BY c.submitted_at,c.id) item_ordinal
 FROM scoped_claims c
), quality AS (
 SELECT count(*) warranty_claims,count(*) FILTER(WHERE EXISTS(SELECT FROM vendor_claim_history h WHERE h.claim_id=c.id AND h.state='APPEALED')) appealed,
 count(*) FILTER(WHERE c.service_warranty_id IS NOT NULL) supplemental_claims,
 count(*) FILTER(WHERE EXISTS(SELECT FROM artisan_service_escalations x WHERE x.claim_id=c.id) OR EXISTS(SELECT FROM vendor_product_claim_escalations y WHERE y.claim_id=c.id)) escalated_claims,
 count(*) FILTER(WHERE EXISTS(SELECT FROM artisan_claim_revisits v WHERE v.claim_id=c.id)) revisited_claims,
 count(*) FILTER(WHERE claim_ordinal=2) recurrent_warranties,
 count(*) FILTER(WHERE item_ordinal=2 AND covered_reservation IS NOT NULL) recurrent_product_reservations,
 count(*) FILTER(WHERE c.state='ACCEPTED') accepted_claims,
 count(*) FILTER(WHERE c.state IN ('SUBMITTED','APPEALED')) awaiting_response,
 count(*) FILTER(WHERE c.state IN ('SUBMITTED','APPEALED') AND c.response_due<=now()) overdue_responses,
 round(avg(extract(epoch from first_inspection-c.submitted_at))) mean_seconds_to_first_inspection
 FROM claims c CROSS JOIN LATERAL (SELECT min(h.created_at) first_inspection FROM vendor_claim_history h WHERE h.claim_id=c.id AND h.state='INSPECTED') initial
), complaints AS (
 SELECT count(*) FILTER(WHERE f.kind='REPORT' AND i.id IS NULL) complaints,count(*) FILTER(WHERE i.id IS NOT NULL) incidents
 FROM provider_feedback f LEFT JOIN provider_incidents i ON i.id=f.id JOIN provider_category_verification_cases c ON c.id=f.category_case_id
 WHERE f.workspace_id=$1 AND ($2='ALL' OR f.role=$2) AND ($4='' OR c.category_key=$4) AND f.created_at>=$5 AND f.created_at<$6
), inventory AS (
 SELECT l.sku_id,l.unit,sum(coalesce(h.sold,0)) sold,sum(coalesce(h.opening,0)) opening,sum(coalesce(h.closing,0)) closing,
 sum(l.on_hand) on_hand,
 count(*) FILTER(WHERE l.on_hand>0 AND (l.unit_cost_minor IS NULL OR l.cost_currency IS DISTINCT FROM 'NGN')) unpriced_lots,
 CASE WHEN bool_and(l.on_hand=0 OR coalesce(l.unit_cost_minor IS NOT NULL AND l.cost_currency='NGN',false))
 THEN coalesce(sum(round(l.unit_cost_minor*l.on_hand)),0) END on_hand_value_minor
 FROM vendor_stock_lots l JOIN vendor_product_skus sku ON sku.variant_id=l.sku_id
 JOIN vendor_products p ON p.id=sku.product_id LEFT JOIN vendor_publication_reviews pr ON pr.product_id=p.id AND pr.version=p.version
 LEFT JOIN provider_category_verification_cases c ON c.id=pr.category_case_id
 CROSS JOIN LATERAL (SELECT sum(delta) FILTER(WHERE observed_at<$5) opening,sum(delta) closing,sum(sold) FILTER(WHERE observed_at>=$5) sold
 FROM provider_inventory_history h WHERE h.lot_id=l.id AND observed_at<$6) h
 WHERE l.workspace_id=$1 AND l.owner_ref='VENDOR' AND ($3::uuid IS NULL OR l.warehouse_id=$3) AND ($4='' OR c.category_key=$4)
 GROUP BY l.sku_id,l.unit
), inventory_rates AS (
 SELECT sku_id,unit,sold,opening,closing,on_hand,unpriced_lots,on_hand_value_minor,round(2*sold/nullif(opening+closing,0),4) turnover,
 CASE WHEN sold>0 THEN round(sold*604800/nullif(extract(epoch FROM $6::timestamptz-$5::timestamptz),0),3) END trailing_weekly_units
 FROM inventory ORDER BY sold DESC,sku_id LIMIT 50
), customers AS (
 SELECT count(*) unique_buyers,count(*) FILTER(WHERE purchases>1) repeat_buyers FROM
 (SELECT buyer_ref,count(DISTINCT transaction_id) purchases FROM paid WHERE buyer_ref IS NOT NULL GROUP BY buyer_ref) r
), packages AS (
 SELECT count(*) paid_packages,sum(gross) component_gross_minor,count(b.package_id) budgeted_packages,
 sum(b.goods_minor+b.labour_minor) approved_cost_minor,
 count(*) FILTER(WHERE b.package_id IS NOT NULL AND booked.roles=2) comparable_packages,
 sum(booked.actual) FILTER(WHERE b.package_id IS NOT NULL AND booked.roles=2) recorded_cost_minor,
 sum(booked.actual-b.goods_minor-b.labour_minor) FILTER(WHERE b.package_id IS NOT NULL AND booked.roles=2) recorded_variance_minor
 FROM (SELECT transaction_id,sum(gross) gross FROM paid GROUP BY transaction_id HAVING count(DISTINCT role)=2) x
 JOIN provider_mixed_checkouts m ON m.quote_id=x.transaction_id LEFT JOIN provider_package_budgets b ON b.package_id=m.package_id
 CROSS JOIN LATERAL (SELECT count(DISTINCT i.role) roles,sum(e.amount_minor) actual FROM provider_commercial_invoices i
 JOIN provider_expenses e ON e.invoice_id=i.id AND e.workspace_id=i.workspace_id AND e.role=i.role
 WHERE i.workspace_id=$1 AND i.issued_at IS NOT NULL AND ((i.source='GOODS' AND i.source_id=m.order_id) OR (i.source='SERVICE' AND i.source_id=m.booking_id))) booked
)
SELECT jsonb_build_object('as_of',statement_timestamp(),'currency','NGN','unit','minor','source','provider_commercial_sources',
 'releases',(SELECT to_jsonb(r) FROM releases r),'financial',(SELECT to_jsonb(f) FROM finances f),'settlement','UNKNOWN','payout_available','UNKNOWN',
 'expenses_by_role',coalesce((SELECT jsonb_agg(to_jsonb(e) ORDER BY role) FROM expenses e),'[]'::jsonb),
 'by_role',coalesce((SELECT jsonb_agg(to_jsonb(r) ORDER BY role,source) FROM roles r),'[]'::jsonb),
 'obligations',coalesce((SELECT jsonb_agg(to_jsonb(r) ORDER BY direction) FROM receivables r),'[]'::jsonb),
 'customers',(SELECT to_jsonb(c) FROM customers c),
 'quality',(SELECT to_jsonb(q) FROM quality q)||CASE WHEN $3::uuid IS NULL THEN (SELECT to_jsonb(c) FROM complaints c) ELSE '{"complaints":null,"incidents":null}'::jsonb END,
 'vendor',CASE WHEN $2 IN ('VENDOR','ALL') THEN jsonb_build_object('orders',(SELECT to_jsonb(o) FROM orders o),
 'returns',(SELECT to_jsonb(r) FROM returns r),'shipments',(SELECT to_jsonb(s) FROM shipments s),
 'slow_skus',(SELECT count(*) FROM inventory WHERE on_hand>0 AND sold<=0),
 'inventory',coalesce((SELECT jsonb_agg(to_jsonb(i)) FROM inventory_rates i),'[]'::jsonb)) END,
 'artisan',CASE WHEN $2 IN ('ARTISAN','ALL') AND $3::uuid IS NULL THEN jsonb_build_object('visits',(SELECT to_jsonb(j)||jsonb_build_object('completion_rate',round(completed::numeric/nullif(confirmed,0),4)) FROM jobs j),
 'quotes',(SELECT to_jsonb(q)||jsonb_build_object('acceptance_rate',round(accepted::numeric/nullif(quoted,0),4)) FROM quotes q),
 'capacity',(SELECT to_jsonb(c)||jsonb_build_object('occupancy',round(confirmed_slots::numeric/nullif(available_slots,0),4)) FROM capacity c),
 'workforce',(SELECT to_jsonb(c) FROM crew c)) END,
 'combined',CASE WHEN $2='ALL' AND $3::uuid IS NULL AND $4='' THEN (SELECT to_jsonb(p) FROM packages p) END)
`
