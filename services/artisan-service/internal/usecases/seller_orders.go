package usecases

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

// Both callers bind the audience explicitly. The seller keeps only the
// claim history from its own servicing period.
const sellerOrderSQL = `SELECT o.id,coalesce((SELECT a.region FROM vendor_checkout_addresses a WHERE a.hold_id=o.hold_id),''),CASE WHEN o.state IN ('AWAITING_SELLER','AWAITING_PAYMENT') AND o.expires_at<=clock_timestamp() THEN 'EXPIRED' ELSE o.state END,
 o.version,o.expires_at,EXISTS(SELECT FROM vendor_order_authorities a WHERE a.order_id=o.id),o.pickup,(SELECT jsonb_agg(jsonb_build_object('id',l.id,'state',prog.state,'accepted_qty',prog.accepted_qty,'returned_qty',prog.returned_qty,'cancellation',prog.cancellation,
 'disputes',(SELECT jsonb_agg(d.summary ORDER BY d.id) FROM vendor_order_dispute_status d WHERE d.line_id=l.id),'recall_state',(SELECT recall_state FROM vendor_products WHERE id=(l.snapshot->>'product_id')::uuid),'product',l.snapshot,'seller_fee_minor',l.fee_minor,'tax_minor',l.tax_minor) ORDER BY l.id)
 FROM vendor_order_lines l JOIN vendor_order_line_progress prog ON prog.id=l.id WHERE l.order_id=o.id),
 (SELECT jsonb_agg(jsonb_build_object('id',s.id,'window_id',s.window_id,'line_id',s.line_id,'quantity',s.qty::text,
 'handover_evidence_recorded',(SELECT count(*)=2 FROM vendor_inspection_media e WHERE e.shipment_id=s.id),
 'warranty',(SELECT jsonb_build_object('id',w.id,'issuer',w.issuer,'terms',w.terms,'version',w.version,
 'original_ends_at',coalesce((SELECT min(e.prior_end) FROM vendor_extension_status e WHERE e.warranty_id=w.id AND e.state='ACCEPTED'),w.ends_at),
 'transferred',EXISTS(SELECT FROM vendor_warranty_beneficiaries b WHERE b.warranty_id=w.id),
 'extensions',(SELECT jsonb_agg(e.details ORDER BY e.id) FROM vendor_extension_details e WHERE e.warranty_id=w.id AND (NOT audience.buyer OR e.scope<>'SUPPLIER' OR EXISTS(SELECT FROM vendor_warranty_extension_signatures sig WHERE sig.extension_id=e.id AND sig.party='SUPPLIER' AND sig.approved))),

 'handover',(SELECT jsonb_build_object('handover_id',v.handover_id,'terms_digest',v.terms_digest,'servicing_name',v.servicing_name)
 FROM vendor_warranty_proposals v WHERE audience.buyer AND v.warranty_id=w.id AND v.buyer_ref=s.buyer_ref ORDER BY v.handover_id LIMIT 1),
 'servicing_name',(SELECT z.servicing_name FROM vendor_warranty_servicing z WHERE z.warranty_id=w.id),'starts_at',w.starts_at,'ends_at',w.ends_at,
 'state',CASE WHEN w.ends_at<=clock_timestamp() THEN 'EXPIRED' ELSE w.state END,
 'items',(SELECT jsonb_agg(jsonb_build_object('batch',i.batch,'serial',i.serial,'quantity',trim_scale(i.qty)::text) ORDER BY i.reservation_id)
 FROM vendor_warranty_items i WHERE i.warranty_id=w.id),
 'claims',(SELECT jsonb_agg(jsonb_build_object('id',c.id,'batch',c.batch,
 'serial',(SELECT sl.serial FROM vendor_stock_reservations res JOIN vendor_stock_lots sl ON sl.id=res.lot_id WHERE res.id=c.covered_reservation),
 'visits',(SELECT visits FROM vendor_product_visit_summaries v WHERE v.claim_id=c.id),
 'response_due',CASE WHEN c.state IN ('SUBMITTED','APPEALED') THEN c.response_due END,'escalated_at',c.escalated_at,'issue',c.issue,'state',c.state,'submitted_at',c.submitted_at,
 'history',(SELECT jsonb_agg(jsonb_build_object('state',ch.state,'detail',ch.detail,'at',ch.created_at,
 'escalated_at',(SELECT late.escalated_at FROM vendor_product_claim_escalations late WHERE late.claim_id=ch.claim_id AND late.version=ch.version)) ORDER BY ch.version) FROM vendor_claim_history ch WHERE ch.claim_id=c.id),
 'diagnosis',c.diagnosis,'remedy',c.remedy,'decision',c.decision,'version',c.version) ORDER BY c.id) FROM vendor_warranty_claims c WHERE c.warranty_id=w.id AND (audience.buyer AND c.beneficiary_transfer IS NULL OR NOT audience.buyer AND c.servicing_handover IS NULL)))
 FROM vendor_product_warranties w WHERE w.shipment_id=s.id),
 'seller_amount_minor',CASE WHEN s.state='ACCEPTED' THEN (SELECT
 floor(x.net*(x.prior_qty+s.qty)/x.qty)-floor(x.net*x.prior_qty/x.qty)
 FROM (SELECT (ol.snapshot->>'subtotal_minor')::numeric-ol.fee_minor net,(ol.snapshot->>'quantity')::numeric qty,
 coalesce((SELECT sum(prev.qty) FROM vendor_shipments prev WHERE prev.line_id=s.line_id AND prev.state='ACCEPTED' AND prev.id<s.id),0) prior_qty
 FROM vendor_order_lines ol WHERE ol.id=s.line_id) x) END,
 'batches',CASE WHEN s.state='ACCEPTED' THEN (SELECT jsonb_agg(jsonb_build_object('batch',l.batch,'serial',l.serial,'quantity',trim_scale(m.qty)::text) ORDER BY l.id)
 FROM vendor_manifest_lots m JOIN vendor_stock_reservations res ON res.id=m.reservation_id JOIN vendor_stock_lots l ON l.id=res.lot_id WHERE m.shipment_id=s.id) END,
 'returns',(SELECT jsonb_agg(jsonb_build_object('id',r.id,'quantity',trim_scale(r.qty)::text,'reason',r.reason,'batch',l.batch,'serial',l.serial,
 'collection',(SELECT jsonb_build_object('starts_at',c.starts_at,'ends_at',c.ends_at,'state',CASE WHEN c.state IN ('REQUESTED','BOOKED') AND c.ends_at<=clock_timestamp() THEN 'EXPIRED' ELSE c.state END) FROM vendor_return_collections c WHERE c.return_id=r.id),
 'amount_minor',r.amount_minor,'replacement',(SELECT jsonb_build_object('warranty_id',x.warranty_id,'batch',b.batch,'serial',b.serial,'expires_at',h.expires_at,'collected_at',x.collected_at)
 FROM vendor_replacements x JOIN vendor_stock_reservations h ON h.id=x.reservation_id JOIN vendor_stock_lots b ON b.id=h.lot_id
 WHERE x.return_id=r.id AND (x.collected_at IS NOT NULL OR (h.state='HELD' AND h.expires_at>clock_timestamp()))),
 'followup_due_at',(SELECT due_at FROM vendor_return_followups a WHERE a.return_id=r.id AND a.version=r.version),
 'escalated_at',(SELECT escalated_at FROM vendor_return_followups a WHERE a.return_id=r.id AND a.version=r.version),
 'requested_minor',f.amount_minor,'refunded_minor',f.refunded_minor,'review_received',f.acknowledged_at IS NOT NULL,'state',r.state,'version',r.version,'disposition',coalesce(r.disposition,'')) ORDER BY r.id)
 FROM vendor_returns r LEFT JOIN vendor_refund_requests f ON f.return_id=r.id JOIN vendor_stock_reservations res ON res.id=r.reservation_id JOIN vendor_stock_lots l ON l.id=res.lot_id WHERE r.shipment_id=s.id),
 'delivery',(SELECT jsonb_build_object('mode',d.mode,'appointment',d.appointment,'state',coalesce(j.state,'REQUESTED'),
 'version',coalesce(j.version,0),'updated_at',coalesce(j.updated_at,d.requested_at))
 FROM vendor_delivery_requests d LEFT JOIN vendor_transport_jobs j ON j.shipment_id=d.shipment_id WHERE d.shipment_id=s.id),
 'state',s.state,'proof_until',s.proof_until,'inspected_at',s.inspected_at) ORDER BY s.id) FROM vendor_shipments s WHERE s.order_id=o.id)
 FROM vendor_seller_orders o `

func scanSellerOrder(row pgx.CollectableRow) (domainkit.SellerOrder, error) {
	var o domainkit.SellerOrder
	err := row.Scan(&o.ID, &o.DeliveryRegion, &o.State, &o.Version, &o.Expires, &o.EarningsReady, &o.Pickup, &o.Lines, &o.Shipments)
	return o, err
}

func (s *svc) sellerOrders(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var workspace, id *ids.ID
	if r.URL.Query().Has("workspace_id") {
		v, err := ids.ParseV7(r.URL.Query().Get("workspace_id"))
		if err != nil {
			domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a workspace."))
			return
		}
		workspace = &v
	}
	if chi.URLParam(r, "id") != "" {
		v, err := pathID(r)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		id = &v
	}
	if id == nil && workspace == nil {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a workspace."))
		return
	}
	rows, err := s.rt.Pool.Query(ctx, sellerOrderSQL+` CROSS JOIN (SELECT false buyer) audience JOIN provider_workspace_memberships m ON m.workspace_id=o.workspace_id
 WHERE m.account_id=$1 AND m.membership='OWNER' AND ($2::uuid IS NULL OR o.workspace_id=$2) AND ($3::uuid IS NULL OR o.id=$3)
 ORDER BY o.id DESC LIMIT 100`, domainkit.ActorID(ctx), workspace, id)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, scanSellerOrder)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	if id != nil {
		if len(list) != 1 {
			domainkit.Fail(w, r, missingOrder())
			return
		}
		domainkit.Data(w, 200, list[0])
		return
	}
	domainkit.Data(w, 200, map[string]any{"items": list})
}

func missingOrder() error { return apperrors.NotFound("SELLER_ORDER_NOT_FOUND", "Order not found.") }

func (s *svc) orderEvent(ctx context.Context, tx pgx.Tx, id, checkout ids.ID, state string, version int64) error {
	if e := s.orderLineEvents(ctx, tx, id, version); e != nil {
		return e
	}
	return s.emit(ctx, tx, "artisan.seller_order.updated.v1", "seller_order", id, map[string]any{"checkout_ref": checkout, "state": state, "version": version})
}

func (s *svc) closeSellerOrders(ctx context.Context, tx pgx.Tx, hold ids.ID, state string) error {
	rows, err := tx.Query(ctx, `UPDATE vendor_seller_orders o SET state=$2,version=version+1 FROM vendor_checkout_holds h JOIN vendor_commerce_quotes q ON q.id=h.quote_id
 WHERE o.hold_id=h.id AND h.id=$1 AND o.state IN ('AWAITING_SELLER','AWAITING_PAYMENT') RETURNING o.id,q.checkout_ref,o.version`, hold, state)
	if err != nil {
		return err
	}
	type change struct {
		ID, Checkout ids.ID
		Version      int64
	}
	changed, err := pgx.CollectRows(rows, pgx.RowToStructByPos[change])
	if err != nil {
		return err
	}
	for _, v := range changed {
		if err = s.orderEvent(ctx, tx, v.ID, v.Checkout, state, v.Version); err != nil {
			return err
		}
	}
	return nil
}

func orderGroup(ctx context.Context, tx pgx.Tx, hold ids.ID) (domainkit.OrderGroup, error) {
	var group domainkit.OrderGroup
	err := tx.QueryRow(ctx, `SELECT acceptance_ref,terms_digest FROM vendor_seller_orders WHERE hold_id=$1 LIMIT 1`, hold).Scan(&group.Acceptance, &group.Terms)
	if errors.Is(err, pgx.ErrNoRows) {
		return group, nil
	}
	if err != nil {
		return group, err
	}
	rows, err := tx.Query(ctx, sellerOrderSQL+" CROSS JOIN (SELECT true buyer) audience WHERE o.hold_id=$1 ORDER BY o.id", hold)
	if err != nil {
		return group, err
	}
	group.Orders, err = pgx.CollectRows(rows, scanSellerOrder)
	return group, err
}

func (s *svc) readOrderGroup(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	query := r.URL.Query()
	buyer, _ := ids.ParseV7(query.Get("buyer_ref"))
	checkout, _ := ids.ParseV7(query.Get("checkout_ref"))
	ctx := r.Context()
	if err != nil || !signedBuyer(ctx, buyer) {
		domainkit.Fail(w, r, commitmentMissing())
		return
	}
	tx, err := s.rt.Pool.Begin(ctx)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	defer tx.Rollback(ctx)
	var hold ids.ID
	err = tx.QueryRow(ctx, `SELECT h.id FROM vendor_checkout_holds h JOIN vendor_commerce_quotes q ON q.id=h.quote_id
 WHERE q.id=$1 AND q.buyer_ref=$2 AND q.checkout_ref=$3 AND q.digest=$4 FOR SHARE OF h`, id, buyer, checkout, query.Get("quote_digest")).Scan(&hold)
	if errors.Is(err, pgx.ErrNoRows) {
		err = commitmentMissing()
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	group, err := orderGroup(ctx, tx, hold)
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	if len(group.Orders) == 0 {
		domainkit.Fail(w, r, missingOrder())
		return
	}
	domainkit.Data(w, 200, group)
}

func verifyHeldSale(ctx context.Context, tx pgx.Tx, q domainkit.CommerceQuote, hold ids.ID, checks saleChecks, expires time.Time) error {
	if err := deliveryCoverage(ctx, tx, hold); err != nil {
		return err
	}
	if err := checks.lockNewSale(ctx, tx, q); err != nil {
		return err
	}
	if q.Visit != nil {
		if err := verifyInstallationHold(ctx, tx, q, hold); err != nil {
			return err
		}
	}
	pricing := pricingContext{Through: q.Expires, Checkout: &q.Checkout}
	if q.Visit == nil {
		var buyer ids.ID
		if e := tx.QueryRow(ctx, `SELECT p.buyer_ref FROM vendor_checkout_holds h JOIN vendor_commerce_quotes p ON p.id=h.quote_id WHERE h.id=$1 AND p.id=$2`, hold, q.ID).Scan(&buyer); e != nil {
			return e
		}
		pricing.Buyer = &buyer
	}
	for _, line := range q.Lines {
		current, err := priceProduct(ctx, tx, line.CommerceLine, &hold, pricing)
		if err != nil {
			return err
		}
		if line.Promotion != nil {
			if err = heldDiscount(ctx, tx, hold, &current, *line.Promotion); err != nil {
				return err
			}
		}
		if !reflect.DeepEqual(current, line) {
			return staleSale()
		}
		var held bool
		err = tx.QueryRow(ctx, `SELECT coalesce(sum(r.qty),0)=$3::text::numeric FROM vendor_stock_reservations r
 JOIN vendor_stock_lots l ON l.id=r.lot_id JOIN vendor_pickup_reservations p ON p.warehouse_id=l.warehouse_id AND p.hold_id=r.commerce_hold
 JOIN vendor_pickup_windows w ON w.id=p.window_id WHERE r.commerce_hold=$1 AND l.sku_id=$2 AND r.state='HELD' AND r.expires_at>clock_timestamp()
 AND l.unit=$4 AND l.owner_ref='VENDOR' AND w.closed_at IS NULL AND (l.expires_at IS NULL OR l.expires_at>=w.ends_at)`, hold, line.Variant, line.Quantity, line.Unit).Scan(&held)
		if err != nil {
			return err
		}
		if !held {
			return staleSale()
		}
	}
	var active bool
	if err := tx.QueryRow(ctx, `SELECT clock_timestamp()<least($1::timestamptz,$2::timestamptz)`, expires, checks.validUntil).Scan(&active); err != nil {
		return err
	}
	if !active {
		return quoteExpired()
	}
	return nil
}
