package usecases

import (
	"encoding/json"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/catalogue"
	"net/http"
	"strconv"
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/go-chi/chi/v5"
)

// Resolve both real and cross-linked browse paths against the canonical
// listing. A matching alias has no authority to resurrect a superseded policy.
// Cursors only affect the page. Facets describe the full filtered result.
const directoryTypes = `WITH paths AS (
 SELECT coalesce(n.canonical_id,n.id) type_id,bool_or(strpos(lower(n.label||' '||replace(n.key,'-',' ')),lower($4))>0) label_match
 FROM provider_taxonomy_nodes n
 WHERE n.level IN ('PRODUCT_TYPE','SERVICE_TYPE','CROSS_LINK')
 AND ($5='' OR n.key=$5 OR starts_with(n.key,$5||'/'))
 AND ($6::uuid IS NULL OR n.id=$6 OR n.canonical_id=$6)
 GROUP BY coalesce(n.canonical_id,n.id)
), searchable AS (
 SELECT t.type_id,p.id AS policy_id,t.label_match OR EXISTS(
 SELECT FROM jsonb_array_elements_text(nullif(p.policy->'aliases','null')) term WHERE strpos(lower(term.value),lower($4))>0) AS matches
 FROM paths t JOIN provider_publication_policies p ON p.type_id=t.type_id
 WHERE p.effective_at<=statement_timestamp() AND p.policy->>'retired'='false'
 AND ($7='' OR EXISTS(SELECT FROM jsonb_array_elements_text(nullif(p.policy->'collections','null')) label WHERE lower(label.value)=lower($7)))
), matches(id,role,category_key,item) AS NOT MATERIALIZED (`

const directoryResults = `), page AS (
 SELECT id,item FROM matches WHERE ($2::uuid IS NULL OR id>$2) ORDER BY id LIMIT $3
), totals AS (
 SELECT m.role,m.category_key,c.label,count(*) AS count
 FROM matches m JOIN provider_taxonomy_nodes c ON c.key=m.category_key AND c.role=m.role AND c.level='CATEGORY'
 GROUP BY m.role,m.category_key,c.label
)
SELECT coalesce((SELECT jsonb_agg(item ORDER BY id) FROM page),'[]'::jsonb),
 coalesce((SELECT jsonb_agg(to_jsonb(totals) ORDER BY role,category_key) FROM totals),'[]'::jsonb)`

type discoveryFilter struct {
	ID, Cursor, Type                           *ids.ID
	MinPrice, MaxPrice, MinRating, MinCapacity int64
	Skill                                      string
	Limit                                      int
	Text, Region, Category, Collection, Mode   string
}

func (q discoveryFilter) attributeFilter(r *http.Request, role, typeKey string) (json.RawMessage, error) {
	v := r.URL.Query()
	if q.ID != nil || !v.Has("attribute_filter") {
		return nil, nil
	}
	invalid := apperrors.InvalidRequest("Choose a canonical type and one JSON object with up to eight distinct filterable attributes.")
	if q.Type == nil || len(v[typeKey]) != 1 || len(v["attribute_filter"]) != 1 {
		return nil, invalid
	}
	seed, err := catalogue.Open()
	if err != nil {
		return nil, err
	}
	node, e := taxonomyNode(seed, q.Type.String(), role)
	if e != nil {
		return nil, invalid
	}
	filter, err := node.MatchFilter(v.Get("attribute_filter"))
	if err != nil {
		return nil, invalid
	}
	return filter, nil
}

func parseDiscovery(r *http.Request, defaultLimit int, typeKey string) (discoveryFilter, error) {
	var q discoveryFilter
	invalid := apperrors.InvalidRequest("Choose a valid search term, region, canonical type and cursor.")
	q.Limit = defaultLimit
	if raw := chi.URLParam(r, "id"); raw != "" {
		id, e := ids.ParseV7(raw)
		if e != nil {
			return q, invalid
		}
		q.ID = &id
		return q, nil
	}
	v := r.URL.Query()
	for name, target := range map[string]**ids.ID{"cursor": &q.Cursor, typeKey: &q.Type} {
		if raw := v.Get(name); raw != "" {
			id, e := ids.Parse(raw)
			if e != nil || name == "cursor" && id.ValidateV7() != nil || name == typeKey && id.Version() != 5 {
				return q, invalid
			}
			*target = &id
		}
	}
	if raw := v.Get("limit"); raw != "" {
		n, e := strconv.Atoi(raw)
		if e != nil || n < 1 || n > 50 {
			return q, invalid
		}
		q.Limit = n
	}
	for name, dst := range map[string]*int64{"min_price_minor": &q.MinPrice, "max_price_minor": &q.MaxPrice, "min_rating": &q.MinRating, "min_capacity": &q.MinCapacity} {
		if raw := v.Get(name); raw != "" {
			n, e := strconv.ParseInt(raw, 10, 64)
			if e != nil || n < 1 || len(v[name]) != 1 {
				return q, invalid
			}
			*dst = n
		}
	}
	q.Skill = strings.TrimSpace(v.Get("skill"))
	if q.MinRating > 5 || q.MinCapacity > 1000 || q.MaxPrice != 0 && q.MinPrice > q.MaxPrice || len(q.Skill) > 100 {
		return q, invalid
	}
	q.Text = strings.TrimSpace(v.Get("q"))
	q.Region = strings.ToUpper(strings.TrimSpace(v.Get("region")))
	q.Category = strings.TrimSuffix(strings.TrimSpace(v.Get("category_key")), "/")
	q.Collection = strings.TrimSpace(v.Get("collection"))
	q.Mode = strings.ToUpper(v.Get("mode"))
	if len(q.Text) > 150 || len(q.Collection) > 150 || len(q.Category) > 350 || len(q.Mode) > 48 || q.Region != "" && !regionRE.MatchString(q.Region) {
		return q, invalid
	}
	return q, nil
}

func (s *svc) discover(r *http.Request, q discoveryFilter, sql string, dest any, facets *[]domainkit.CategoryFacet, extra ...any) error {
	args := []any{q.ID, q.Cursor, q.Limit + 1, q.Text, q.Category, q.Type, q.Collection, q.Region}
	return s.rt.Pool.QueryRow(r.Context(), directoryTypes+sql+directoryResults, append(args, extra...)...).Scan(dest, facets)
}
