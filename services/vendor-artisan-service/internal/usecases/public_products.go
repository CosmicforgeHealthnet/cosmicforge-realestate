package usecases

import (
	"net/http"
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
)

// Read through the latest effective policy, never a cached publication flag.
// A policy change hides the old version until the seller submits a new one.
const publicProductFields = `jsonb_build_object(
 'id',p.id,'version',p.version,'category_type_id',p.category_type_id,'category_key',c.category_key,
 'supply',v.payload->'supply','title',v.payload->>'title','description',v.payload->>'description','brand',v.payload->'attributes'->>'brand',
 'pack_quantity',v.payload->'attributes'->>'pack_quantity','condition',v.payload->'attributes'->>'condition','unit',v.payload->'attributes'->>'unit_of_sale',
 'region',v.payload->>'region','listing_modes',v.payload->'listing_modes','currency',v.payload->>'currency',
 'delivery_terms',v.payload->>'delivery_terms','return_terms',v.payload->>'return_terms','warranty_terms',v.payload->>'warranty_terms',
 'allow_warranty_handover',v.payload->'allow_warranty_handover','allow_warranty_transfer',v.payload->'allow_warranty_transfer','warranty_issuer',v.payload->>'warranty_issuer','warranty_days',v.payload->'warranty_days','return_window_days',v.payload->'return_window_days',
 'variants',listed.variants,'image_count',coalesce(jsonb_array_length(nullif(v.payload->'media_ids','null')),0))
`
const publicProductSource = ` FROM vendor_products p
 JOIN vendor_product_versions v ON v.product_id=p.id AND v.version=p.version
 JOIN vendor_publication_reviews pr ON pr.product_id=p.id AND pr.version=p.version AND pr.decision='KEEP'
 JOIN provider_category_grants c ON c.category_case_id=pr.category_case_id AND c.workspace_id=p.workspace_id AND c.state='ACTIVE'
 JOIN provider_role_grants g ON g.id=c.role_id AND g.role='VENDOR' AND g.state='ACTIVE'
 JOIN provider_eligibility_reviews r ON r.category_case_id=c.category_case_id AND r.state='APPROVED' AND r.expires_at>now()
 JOIN provider_workspaces w ON w.id=p.workspace_id
 JOIN domain_accounts a ON a.id=w.created_by AND a.status='ACTIVE'
 CROSS JOIN LATERAL (SELECT id,policy FROM provider_publication_policies WHERE type_id=p.category_type_id
 AND effective_at<=now() ORDER BY revision DESC LIMIT 1) rule
 CROSS JOIN LATERAL (
 SELECT jsonb_agg(jsonb_build_object('id',variant->>'id','label',variant->>'label','price_minor',variant->'price_minor','options',variant->'options','characteristics',variant->'characteristics','in_stock',stock.available) ORDER BY pos) variants,
 bool_or(stock.available) available
 FROM jsonb_array_elements(v.payload->'variants') WITH ORDINALITY AS x(variant,pos)
 CROSS JOIN LATERAL (SELECT EXISTS(SELECT 1 FROM vendor_stock_lots l WHERE l.sku_id=(variant->>'id')::uuid
 AND l.workspace_id=p.workspace_id AND l.unit=v.payload->'attributes'->>'unit_of_sale' AND l.owner_ref='VENDOR' AND (l.expires_at IS NULL OR l.expires_at>now())
 AND l.on_hand>(SELECT coalesce(sum(qty),0) FROM vendor_stock_reservations h WHERE h.lot_id=l.id AND h.state='HELD' AND h.expires_at>now())) available) stock
 ) listed
 WHERE p.state='PUBLISHED' AND NOT EXISTS(SELECT FROM provider_evidence_signals sig WHERE sig.source_kind='media' AND sig.precedence>=3
 AND (v.payload->'media_ids' ? sig.source_id::text OR v.payload->'attributes'->'safety_document_refs' ? sig.source_id::text OR v.payload->'attributes'->'certification_refs' ? sig.source_id::text)) AND NOT EXISTS(SELECT FROM provider_intake_paused ip WHERE ip.workspace_id=g.workspace_id AND ip.role=g.role) AND p.recall_state='' AND rule.id=pr.policy_id AND rule.policy->>'retired'='false'
`

// Checkout and managed supply still use this exact projection and signature.
const publicProductsSQL = `SELECT ` + publicProductFields + publicProductSource + ` AND ($1::uuid IS NULL OR p.id=$1) AND ($2::uuid IS NULL OR p.id>$2)
 AND ($3='' OR strpos(lower(v.payload->>'title'),lower($3))>0)
 AND ($4='' OR v.payload->>'region'=$4)
 AND ($5='' OR lower(v.payload->'attributes'->>'brand')=lower($5))
 AND ($6='' OR v.payload->'attributes'->>'condition'=$6)
 AND ($7='' OR c.category_key=$7) AND (NOT $8 OR listed.available)
 AND ($9::uuid IS NULL OR p.category_type_id=$9)
 ORDER BY p.id LIMIT $10`

const directoryProducts = `SELECT p.id,'VENDOR'::text,c.category_key,` + publicProductFields + publicProductSource + `
 AND ($1::uuid IS NULL OR p.id=$1)
 AND EXISTS(SELECT FROM searchable d WHERE d.policy_id=pr.policy_id AND d.type_id=p.category_type_id
 AND (d.matches OR strpos(lower(v.payload->>'title'),lower($4))>0 OR strpos(lower(v.payload->'attributes'->>'brand'),lower($4))>0))
 AND ($8='' OR v.payload->>'region'=$8)
 AND ($9='' OR lower(v.payload->'attributes'->>'brand')=lower($9))
 AND ($10='' OR v.payload->'attributes'->>'condition'=$10)
 AND (NOT $11 OR listed.available)
 AND ($12='' OR v.payload->'listing_modes' ? $12)
 AND ($13::bigint=0 AND $14::bigint=0 AND $16::jsonb IS NULL OR EXISTS (
   SELECT FROM jsonb_array_elements(listed.variants) item
   WHERE (item->>'price_minor')::bigint >= $13 AND ($14=0 OR (item->>'price_minor')::bigint <= $14)
   AND (NOT $11 OR (item->>'in_stock')::boolean)
   AND ($16::jsonb IS NULL OR ((v.payload->'attributes') || coalesce(nullif(item->'characteristics','null'::jsonb),'{}'::jsonb)) @> $16::jsonb)))
 AND ($15::integer=0 OR EXISTS(SELECT FROM provider_listing_ratings rt WHERE rt.role='VENDOR' AND rt.listing_id=p.id AND rt.rating >= $15))`

func (s *svc) publicProducts(w http.ResponseWriter, r *http.Request) {
	q, err := parseDiscovery(r, 20, "category_type_id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	v := r.URL.Query()
	if q.ID != nil {
		v = nil
	}
	stock := v.Get("in_stock")
	if len(v.Get("brand")) > 150 || stock != "" && stock != "true" && stock != "false" {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a brand or stock filter."))
		return
	}
	filters, err := q.attributeFilter(r, vendorRole, "category_type_id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var out domainkit.ProductResults
	if err = s.discover(r, q, directoryProducts, &out.Items, &out.Facets, v.Get("brand"), strings.ToUpper(v.Get("condition")), stock == "true", q.Mode, q.MinPrice, q.MaxPrice, q.MinRating, filters); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	if q.ID != nil {
		if len(out.Items) != 1 {
			domainkit.Fail(w, r, apperrors.NotFound("PRODUCT_NOT_FOUND", "Product not found."))
			return
		}
		domainkit.Data(w, http.StatusOK, out.Items[0])
		return
	}
	if len(out.Items) > q.Limit {
		out.Next = out.Items[q.Limit-1].ID.String()
		out.Items = out.Items[:q.Limit]
	}
	domainkit.Data(w, http.StatusOK, out)
}
