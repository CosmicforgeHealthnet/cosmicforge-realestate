package usecases

import (
	"errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"net/http"
	"strconv"
	"strings"
)

// Read through the latest effective policy, never a cached publication flag.
// A policy change hides the old version until the seller submits a new one.
const publicProductsSQL = `SELECT jsonb_build_object(
 'id',p.id,'version',p.version,'category_type_id',p.category_type_id,'category_key',c.category_key,
 'supply',v.payload->'supply','title',v.payload->>'title','description',v.payload->>'description','brand',v.payload->'attributes'->>'brand',
 'pack_quantity',v.payload->'attributes'->>'pack_quantity','condition',v.payload->'attributes'->>'condition','unit',v.payload->'attributes'->>'unit_of_sale',
 'region',v.payload->>'region','listing_modes',v.payload->'listing_modes','currency',v.payload->>'currency',
 'delivery_terms',v.payload->>'delivery_terms','return_terms',v.payload->>'return_terms','warranty_terms',v.payload->>'warranty_terms',
 'warranty_issuer',v.payload->>'warranty_issuer','warranty_days',v.payload->'warranty_days','return_window_days',v.payload->'return_window_days',
 'variants',listed.variants)
 FROM vendor_products p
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
 SELECT jsonb_agg(jsonb_build_object('id',variant->>'id','label',variant->>'label','price_minor',variant->'price_minor','options',variant->'options','in_stock',stock.available) ORDER BY pos) variants,
 bool_or(stock.available) available
 FROM jsonb_array_elements(v.payload->'variants') WITH ORDINALITY AS x(variant,pos)
 CROSS JOIN LATERAL (SELECT EXISTS(SELECT 1 FROM vendor_stock_lots l WHERE l.sku_id=(variant->>'id')::uuid
 AND l.workspace_id=p.workspace_id AND l.unit=v.payload->'attributes'->>'unit_of_sale' AND l.owner_ref='VENDOR' AND (l.expires_at IS NULL OR l.expires_at>now())
 AND l.on_hand>(SELECT coalesce(sum(qty),0) FROM vendor_stock_reservations h WHERE h.lot_id=l.id AND h.state='HELD' AND h.expires_at>now())) available) stock
 ) listed
 WHERE p.state='PUBLISHED' AND NOT EXISTS(SELECT FROM provider_evidence_signals sig WHERE sig.source_kind='media' AND sig.precedence>=3
 AND (v.payload->'media_ids' ? sig.source_id::text OR v.payload->'attributes'->'safety_document_refs' ? sig.source_id::text OR v.payload->'attributes'->'certification_refs' ? sig.source_id::text)) AND NOT EXISTS(SELECT FROM provider_intake_paused ip WHERE ip.workspace_id=g.workspace_id AND ip.role=g.role) AND p.recall_state='' AND rule.id=pr.policy_id AND rule.policy->>'retired'='false'
 AND ($1::uuid IS NULL OR p.id=$1) AND ($2::uuid IS NULL OR p.id>$2)
 AND ($3='' OR strpos(lower(v.payload->>'title'),lower($3))>0)
 AND ($4='' OR v.payload->>'region'=$4)
 AND ($5='' OR lower(v.payload->'attributes'->>'brand')=lower($5))
 AND ($6='' OR v.payload->'attributes'->>'condition'=$6)
 AND ($7='' OR c.category_key=$7) AND (NOT $8 OR listed.available)
 AND ($9::uuid IS NULL OR p.category_type_id=$9)
 ORDER BY p.id LIMIT $10`

func (s *svc) publicProducts(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit := 20
	var id, cursor, typ *ids.ID
	var err error
	invalid := func() { domainkit.Fail(w, r, apperrors.InvalidRequest("Check the product filters and cursor.")) }
	if v := chi.URLParam(r, "id"); v != "" {
		value, e := ids.ParseV7(v)
		if e != nil {
			invalid()
			return
		}
		id = &value
		q = nil
	}
	if v := q.Get("limit"); v != "" {
		limit, err = strconv.Atoi(v)
	}
	if err != nil || limit < 1 || limit > 50 || len(q.Get("q")) > 150 || len(q.Get("brand")) > 150 || q.Get("in_stock") != "" && q.Get("in_stock") != "true" && q.Get("in_stock") != "false" {
		invalid()
		return
	}
	if v := q.Get("cursor"); v != "" {
		value, e := ids.ParseV7(v)
		if e != nil {
			invalid()
			return
		}
		cursor = &value
	}
	if v := q.Get("category_type_id"); v != "" {
		value, e := ids.Parse(v)
		if e != nil || value.Version() != 5 {
			invalid()
			return
		}
		typ = &value
	}
	rows, err := s.rt.Pool.Query(r.Context(), publicProductsSQL, id, cursor, strings.TrimSpace(q.Get("q")), strings.ToUpper(q.Get("region")), q.Get("brand"), strings.ToUpper(q.Get("condition")), q.Get("category_key"), q.Get("in_stock") == "true", typ, limit+1)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	if id != nil {
		p, err := pgx.CollectOneRow(rows, pgx.RowTo[domainkit.PublicProduct])
		if errors.Is(err, pgx.ErrNoRows) {
			err = apperrors.NotFound("PRODUCT_NOT_FOUND", "Product not found.")
		}
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		domainkit.Data(w, http.StatusOK, p)
		return
	}
	items, err := pgx.CollectRows(rows, pgx.RowTo[domainkit.PublicProduct])
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	result := domainkit.ProductResults{Items: items}
	if len(items) > limit {
		result.Next = items[limit-1].ID.String()
		result.Items = items[:limit]
	}
	domainkit.Data(w, http.StatusOK, result)
}
