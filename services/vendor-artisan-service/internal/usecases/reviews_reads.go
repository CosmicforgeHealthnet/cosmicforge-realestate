package usecases

import (
	"encoding/json"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/jackc/pgx/v5"
)

func (s *svc) ownFeedback(provider bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		where := `f.buyer_ref=$1 AND (f.source_kind<>'BOOKING' OR NOT EXISTS(
 SELECT FROM artisan_job_requests j WHERE j.booking_id=f.source_id AND j.buyer_ref=j.id))`
		if provider {
			where = `EXISTS(SELECT FROM provider_workspace_memberships m WHERE m.workspace_id=f.workspace_id AND m.account_id=$1 AND m.membership='OWNER')
 AND (f.author_role='PROVIDER' AND f.author_ref=$1 OR f.kind='REVIEW' AND f.effective_decision='KEEP' OR f.kind='REPORT' AND f.effective_decision='RESTRICT')`
		} else if !signedBuyer(r.Context(), domainkit.ActorID(r.Context())) {
			domainkit.Fail(w, r, feedbackMissing())
			return
		} else {
			where += " AND (f.author_role='BUYER' OR f.kind='RESPONSE' AND f.effective_decision='KEEP')"
		}
		s.privatePage(w, r, `SELECT f.id,jsonb_build_object('id',f.id,'parent_id',f.parent_id,'listing_id',f.listing_id,'role',f.role,'kind',f.kind,'created_at',f.created_at,
 'state',coalesce(f.effective_decision,'PENDING'),'appealed',f.appeal_id IS NOT NULL,'dimensions',f.dimensions,
 'detail',CASE WHEN f.author_ref<>$1 AND $3::boolean AND f.kind='REPORT' THEN NULL ELSE f.detail END,
 'signal',f.signal) FROM provider_feedback_status f WHERE (`+where+`) AND ($2::uuid IS NULL OR f.id<$2) ORDER BY f.id DESC LIMIT 51`, provider)
	}
}

func (s *svc) listingReviews(role string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, e := pathID(r)
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		// Public records contain just moderated prose, ratings and replies.
		rows, e := s.rt.Pool.Query(r.Context(), `WITH reviews AS (SELECT f.id,f.dimensions,f.detail,f.created_at FROM provider_feedback_status f
 WHERE f.listing_id=$1 AND f.role=$2 AND f.kind='REVIEW' AND f.effective_decision='KEEP')
 SELECT jsonb_build_object('listing_id',$1::uuid,'role',$2::text,'review_count',(SELECT count(*) FROM reviews),
 'scores',coalesce((SELECT jsonb_object_agg(k,rating) FROM (SELECT x.key k,jsonb_build_object('average',round(avg(x.value::numeric),2),'count',count(*)) rating
 FROM reviews r CROSS JOIN LATERAL jsonb_each_text(r.dimensions) x GROUP BY x.key) d),'{}'::jsonb),
 'items',coalesce((SELECT jsonb_agg(jsonb_build_object('id',r.id,'dimensions',r.dimensions,'detail',r.detail,'created_at',r.created_at,'response',p.detail) ORDER BY r.id DESC)
 FROM (SELECT * FROM reviews ORDER BY id DESC LIMIT 50) r LEFT JOIN provider_feedback_status p ON p.parent_id=r.id AND p.kind='RESPONSE' AND p.effective_decision='KEEP'),'[]'::jsonb))`, id, role)
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		data, e := pgx.CollectExactlyOneRow(rows, pgx.RowTo[json.RawMessage])
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		domainkit.Data(w, 200, data)
	}
}

// Counts are derived from current decisions, so appeals cannot leave stale
// public averages and a missing denominator never becomes a five-star score.
func (s *svc) qualityMetrics(w http.ResponseWriter, r *http.Request) {
	rows, e := s.rt.Pool.Query(r.Context(), `WITH mine AS(
 SELECT g.workspace_id,g.role FROM provider_role_grants g JOIN provider_workspace_memberships m ON m.workspace_id=g.workspace_id AND m.membership='OWNER' WHERE m.account_id=$1),
 facts AS(
 SELECT o.workspace_id,'VENDOR' role,o.state='COLLECTED' completed,o.state='CANCELLED' cancelled,false missed,false rework
 FROM vendor_seller_orders o WHERE o.state NOT IN ('AWAITING_SELLER','AWAITING_PAYMENT','EXPIRED')
 UNION ALL SELECT e.workspace_id,'VENDOR',x.state='CLOSED',x.state='CANCELLED',false,false FROM vendor_rentals x JOIN vendor_equipment e ON e.id=x.equipment_id WHERE x.state NOT IN ('QUOTED','HELD','EXPIRED')
 UNION ALL SELECT b.workspace_id,'VENDOR',b.state IN ('DELIVERED','WARRANTY_CLAIM','REMEDY_PROPOSED','REMEDY_DISPUTED'),b.state='CANCELLED',false,b.state='REWORK' FROM vendor_custom_orders b WHERE b.buyer_ref IS NOT NULL AND b.state NOT IN ('REQUESTED','QUOTED','EXPIRED')
 UNION ALL SELECT s.workspace_id,'ARTISAN',b.visit_state='COMPLETED',b.state='CANCELLED',b.visit_state='NO_SHOW',
 EXISTS(SELECT FROM artisan_visit_history h WHERE h.booking_id=b.id AND h.state='REWORK')
 FROM artisan_service_bookings b JOIN artisan_service_slots t ON t.id=b.slot_id JOIN artisan_services s ON s.id=t.service_id WHERE b.accepted_at IS NOT NULL)
 SELECT jsonb_build_object('role',m.role,'workspace_id',m.workspace_id,'commitments',count(x.workspace_id),
 'completed',count(*) FILTER(WHERE x.completed),'cancelled',count(*) FILTER(WHERE x.cancelled),'no_show',count(*) FILTER(WHERE x.missed),'rework',count(*) FILTER(WHERE x.rework),
 'warranty',(SELECT jsonb_build_object('covered',count(*),'claimed',count(*) FILTER(WHERE claims>0),'recurrent',count(*) FILTER(WHERE claims>1)) FROM (
 SELECT (SELECT count(*) FROM vendor_warranty_claims c WHERE c.warranty_id=w.id AND c.servicing_handover IS NULL) claims FROM vendor_product_warranties w JOIN vendor_shipments h ON h.id=w.shipment_id
 JOIN vendor_seller_orders o ON o.id=h.order_id WHERE o.workspace_id=m.workspace_id AND m.role='VENDOR'
 UNION ALL SELECT (SELECT count(*) FROM vendor_warranty_claims c WHERE c.servicing_handover=z.handover_id) FROM vendor_warranty_servicing z
 WHERE z.successor=m.workspace_id AND m.role='VENDOR'
 UNION ALL SELECT (SELECT count(*) FROM vendor_warranty_claims c WHERE c.workmanship_id=w.id) FROM artisan_workmanship_warranties w
 JOIN artisan_service_bookings b ON b.id=w.booking_id JOIN artisan_service_slots t ON t.id=b.slot_id JOIN artisan_services s ON s.id=t.service_id
 WHERE s.workspace_id=m.workspace_id AND m.role='ARTISAN'
 UNION ALL SELECT (SELECT count(*) FROM vendor_warranty_claims c WHERE c.service_warranty_id=w.id) FROM artisan_service_warranties w
 WHERE w.workspace_id=m.workspace_id AND m.role='ARTISAN' AND EXISTS(SELECT FROM artisan_service_warranty_history h WHERE h.warranty_id=w.id AND h.action='approve')) covered),
 'warranty_escalations',CASE WHEN m.role='ARTISAN' THEN (SELECT count(*) FROM artisan_service_escalations e
 JOIN vendor_warranty_claims c ON c.id=e.claim_id JOIN artisan_service_warranties w ON w.id=c.service_warranty_id WHERE w.workspace_id=m.workspace_id)
 ELSE (SELECT count(*) FROM vendor_product_claim_escalations e JOIN vendor_warranty_claims c ON c.id=e.claim_id
 JOIN vendor_product_warranties w ON w.id=c.warranty_id JOIN vendor_shipments h ON h.id=w.shipment_id
 JOIN vendor_seller_orders o ON o.id=h.order_id LEFT JOIN vendor_warranty_servicing z ON z.handover_id=c.servicing_handover WHERE coalesce(z.successor,o.workspace_id)=m.workspace_id) END,
 'collection',CASE WHEN m.role='VENDOR' THEN (SELECT jsonb_build_object('accepted_shipments',count(*),
 'mean_seconds_to_acceptance',round(avg(extract(epoch from sh.inspected_at-o.created_at))))
 FROM vendor_shipments sh JOIN vendor_seller_orders o ON o.id=sh.order_id WHERE o.workspace_id=m.workspace_id AND sh.state='ACCEPTED') END,
 'quotes',CASE WHEN m.role='ARTISAN' THEN (SELECT jsonb_build_object('requests',count(*),'quoted',count(first_quote),
 'mean_seconds_to_first_quote',round(avg(extract(epoch from first_quote-r.created_at))),
 'completed_quotes',count(*) FILTER(WHERE b.visit_state='COMPLETED'),
 'approved_additions_minor',coalesce(sum((SELECT sum(addition_minor) FROM artisan_job_changes c WHERE c.booking_id=b.id AND c.state='APPROVED')) FILTER(WHERE b.visit_state='COMPLETED'),0),
 'original_total_minor',coalesce(sum((b.snapshot->'quote'->>'total_minor')::numeric) FILTER(WHERE b.visit_state='COMPLETED'),0))
 FROM artisan_job_requests r JOIN artisan_services s ON s.id=r.service_id LEFT JOIN artisan_service_bookings b ON b.id=r.booking_id
 CROSS JOIN LATERAL (SELECT min(q.created_at) first_quote FROM artisan_job_quotes q WHERE q.request_id=r.id) q WHERE s.workspace_id=m.workspace_id) END,
 'feedback',(SELECT jsonb_build_object('quality_average',round(avg((dimensions->>'quality')::numeric) FILTER(WHERE kind='REVIEW' AND effective_decision='KEEP'),2),
 'review_count',count(*) FILTER(WHERE kind='REVIEW' AND effective_decision='KEEP'),'confirmed_reports',count(*) FILTER(WHERE kind='REPORT' AND effective_decision='RESTRICT'))
 FROM provider_feedback_status f WHERE f.workspace_id=m.workspace_id AND f.role=m.role))
 FROM mine m LEFT JOIN facts x ON x.role=m.role AND x.workspace_id=m.workspace_id GROUP BY m.workspace_id,m.role ORDER BY m.workspace_id,m.role`, domainkit.ActorID(r.Context()))
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	items, e := pgx.CollectRows(rows, pgx.RowTo[json.RawMessage])
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, 200, map[string]any{"items": items})
}

// Expose the affected commitment, never an allegation or complainant.
// This remains readable while the category is suspended.
func (s *svc) riskAlerts(w http.ResponseWriter, r *http.Request) {
	if !signedBuyer(r.Context(), domainkit.ActorID(r.Context())) {
		domainkit.Fail(w, r, feedbackMissing())
		return
	}
	s.privatePage(w, r, `WITH active AS (`+activeMarketplaceObligations+`)
 SELECT a.id,jsonb_build_object('source_id',a.id,'source_kind',a.kind,'restricted_at',r.applied_at,'status','CATEGORY_RESTRICTED')
 FROM active a JOIN provider_feedback_restrictions r USING(category_case_id)
 WHERE a.buyer_ref=$1 AND ($2::uuid IS NULL OR a.id<$2) ORDER BY a.id DESC LIMIT 51`)
}

const activeMarketplaceObligations = `
 SELECT b.buyer_ref,b.id,'BOOKING' kind,v.category_case_id FROM artisan_service_bookings b JOIN artisan_service_slots t ON t.id=b.slot_id
 JOIN artisan_service_reviews v ON v.service_id=t.service_id AND v.version=t.service_version
 WHERE b.buyer_ref<>b.id AND b.state='CONFIRMED' AND NOT EXISTS(SELECT FROM managed_supply_requests ms WHERE ms.id=b.buyer_ref) AND b.visit_state<>'COMPLETED'` + marketplaceBooking + `
 UNION ALL SELECT b.buyer_ref,b.id,'RENTAL',v.category_case_id FROM vendor_rentals b JOIN vendor_equipment e ON e.id=b.equipment_id
 JOIN vendor_publication_reviews v ON v.product_id=e.product_id AND v.version=e.product_version WHERE b.buyer_ref<>b.id AND b.state IN ('CONFIRMED','PAYMENT_PENDING','OUT','OVERDUE','BREAKDOWN','RETURNED','REVIEW','DISPUTED','REFUND_DUE')
 UNION ALL SELECT o.buyer_ref,o.id,'CUSTOM_ORDER',v.category_case_id FROM vendor_custom_orders o JOIN vendor_publication_reviews v ON v.product_id=o.product_id AND v.version=o.product_version
 WHERE o.buyer_ref IS NOT NULL AND o.state NOT IN ('CANCELLED','EXPIRED','DELIVERED')
 UNION ALL SELECT q.buyer_ref,l.id,'ORDER_LINE',v.category_case_id FROM vendor_order_lines l JOIN vendor_seller_orders o ON o.id=l.order_id
 JOIN vendor_checkout_holds h ON h.id=o.hold_id JOIN vendor_commerce_quotes q ON q.id=h.quote_id
 JOIN vendor_product_skus sku ON sku.variant_id=l.sku_id AND sku.workspace_id=o.workspace_id
 JOIN vendor_publication_reviews v ON v.product_id=sku.product_id AND v.version=(l.snapshot->>'product_version')::bigint
 WHERE q.buyer_ref IS NOT NULL AND o.state NOT IN ('CANCELLED','EXPIRED','COLLECTED')`
