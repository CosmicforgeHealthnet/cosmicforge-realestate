package usecases

import (
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
)

// Business buyers can discover the current public wholesale book. No
// customer, group, private prices or seller workspace keys leave Provider.
func (s *svc) managedWholesale(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var cursor *ids.ID
	if text := q.Get("cursor"); text != "" {
		id, err := ids.ParseV7(text)
		if err != nil {
			domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a valid price book cursor."))
			return
		}
		cursor = &id
	}
	if len(q.Get("q")) > 150 || len(q.Get("region")) > 50 {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a valid region and search term."))
		return
	}
	rows, e := s.rt.Pool.Query(r.Context(), `SELECT jsonb_build_object(
 'wholesale_price_book_id',b.id,'price_version',b.version,'listing_id',b.product_id,'listing_version',b.product_version,
 'variant_id',b.sku_id,'title',x.title,'region',x.region,'currency',b.currency,'unit',x.unit,
 'minimum_quantity',trim_scale(b.minimum_qty)::text,'tiers',b.tiers,'mode',b.mode,'ends_at',b.ends_at)
 FROM vendor_price_books b CROSS JOIN LATERAL (
 SELECT v.payload->>'title' title,v.payload->>'region' region,v.payload#>>'{attributes,unit_of_sale}' unit`+publicProductSource+`
 AND p.id=b.product_id AND p.version=b.product_version AND v.payload->'listing_modes' ? 'READY_STOCK'
 AND ($2='' OR strpos(lower(v.payload->>'title'),lower($2))>0) AND ($3='' OR v.payload->>'region'=$3)
 AND EXISTS(SELECT FROM provider_category_verification_cases vc JOIN provider_role_applications va ON va.flow_id=vc.application_flow_id
 WHERE vc.id=pr.category_case_id AND vc.workspace_id=p.workspace_id AND vc.provider_role='VENDOR' AND va.role='VENDOR'
 AND va.state='EVIDENCE_REQUIRED' AND va.details->'merchant_models' ? 'WHOLESALE')
 ) x WHERE b.wholesale AND ($1::uuid IS NULL OR b.id>$1)
 AND (b.starts_at IS NULL OR b.starts_at<=now()) AND (b.ends_at IS NULL OR b.ends_at>now())
 AND NOT EXISTS(SELECT FROM vendor_price_audiences au WHERE au.price_book_id=b.id)
 AND NOT EXISTS(SELECT FROM vendor_price_books newer WHERE newer.sku_id=b.sku_id AND newer.version>b.version)
 ORDER BY b.id LIMIT 50`, cursor, strings.TrimSpace(q.Get("q")), strings.ToUpper(q.Get("region")))
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	list, e := pgx.CollectRows(rows, pgx.RowTo[map[string]any])
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, http.StatusOK, map[string]any{"items": list})
}

func (s *svc) managedVendors(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var cursor ids.ID
	var e error
	if q.Get("cursor") != "" {
		cursor, e = ids.ParseV7(q.Get("cursor"))
	}
	if e != nil || len(q.Get("q")) > 150 || len(q.Get("region")) > 50 {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a valid cursor, region and search term."))
		return
	}
	// Expose an opaque vendor reference and the currently listed product only.
	rows, e := s.rt.Pool.Query(r.Context(), `WITH live(product) AS (`+publicProductsSQL+`) SELECT jsonb_build_object('vendor_ref',encode(sha256(convert_to('managed-supply:'||p.workspace_id::text,'UTF8')),'hex'),
 'product_id',p.id,'version',p.version,'title',l.product->>'title','region',l.product->>'region') FROM live l JOIN vendor_products p ON p.id=(l.product->>'id')::uuid ORDER BY p.id`, nil, cursor, strings.TrimSpace(q.Get("q")), strings.ToUpper(q.Get("region")), "", "", "", false, nil, 50)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	list, e := pgx.CollectRows(rows, pgx.RowTo[map[string]any])
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": list})
}
func (s *svc) managedEquipment(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var cursor ids.ID
	var e error
	if q.Get("cursor") != "" {
		cursor, e = ids.ParseV7(q.Get("cursor"))
	}
	if e != nil || len(q.Get("q")) > 150 || len(q.Get("region")) > 50 {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a valid cursor, region and search term."))
		return
	}
	rows, e := s.rt.Pool.Query(r.Context(), `SELECT jsonb_build_object('id',e.id,'product_id',p.id,'version',p.version,'title',v.payload->>'title','region',d.region,'terms',e.terms,'inspected_until',e.inspection_until)`+rentalDirectory+`
 AND ($1::uuid IS NULL OR e.id>$1) AND ($2='' OR d.region=$2) AND ($3='' OR strpos(lower(v.payload->>'title'),lower($3))>0)
 AND e.state='SAFE' AND NOT e.operator_required AND e.inspection_until>now()
 AND NOT EXISTS(SELECT FROM vendor_equipment_logs l WHERE l.equipment_id=e.id AND l.action='maintenance' AND l.starts_at<=now() AND l.ends_at>now())
 ORDER BY e.id LIMIT 50`, cursor, strings.ToUpper(q.Get("region")), strings.TrimSpace(q.Get("q")))
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	list, e := pgx.CollectRows(rows, pgx.RowTo[map[string]any])
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": list})
}

const managedStates = ` FROM managed_supply_requests s
 LEFT JOIN vendor_stock_reservations h ON h.id=s.reservation_id
 LEFT JOIN vendor_rentals b ON b.id=s.rental_id
 LEFT JOIN artisan_job_requests j ON j.id=s.job_id `
const managedStatus = `CASE WHEN s.state IN ('DISPATCHED','DISPUTED') THEN s.state WHEN h.state='EXPIRED' OR h.state='HELD' AND h.expires_at<=clock_timestamp() THEN 'EXPIRED' ELSE coalesce(j.state,b.state,s.state) END`

func (s *svc) managedState(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	actor := requestcontext.From(r.Context()).Actor
	if e != nil || actor.Domain != string(platform.DomainPropertyManager) || actor.ID.ValidateV7() != nil {
		domainkit.Fail(w, r, staleManaged())
		return
	}
	var out domainkit.ManagedResult
	e = s.rt.Pool.QueryRow(r.Context(), `SELECT s.id,s.command_id,`+managedStatus+`,coalesce(j.version,b.version,s.version),coalesce((s.snapshot->>'warranty_days')::integer,0),`+latestManagedDelivery+managedStates+` WHERE s.command_id=$1 AND s.actor_id=$2`, id, actor.ID).Scan(&out.ID, &out.Command, &out.State, &out.Version, &out.WarrantyDays, &out.Delivery)
	if e != nil {
		domainkit.Fail(w, r, managedError(e))
		return
	}
	domainkit.Data(w, http.StatusOK, out)
}
func (s *svc) managedRequests(w http.ResponseWriter, r *http.Request) {
	s.privatePage(w, r, `SELECT s.id,jsonb_build_object('id',s.id,'action',s.action,'state',`+managedStatus+`,'terms',s.snapshot,
 'refund',(SELECT jsonb_build_object('state',r.state,'refunded_minor',r.refunded_minor,'amount_minor',r.request->'amount_minor') FROM managed_supply_returns r WHERE r.return_id=s.id AND r.inspection IS NOT NULL),
 'claim_history',`+supplyClaimHistory+`,'version',coalesce(j.version,b.version,s.version),'tax_minor',s.tax_minor,'invoice',(SELECT invoice FROM managed_supply_invoices WHERE request_id=s.id))`+managedStates+`
 JOIN provider_workspace_memberships m ON m.workspace_id=s.workspace_id AND m.membership='OWNER'
 WHERE m.account_id=$1 AND ($2::uuid IS NULL OR s.id<$2) ORDER BY s.id DESC LIMIT 51`)
}
