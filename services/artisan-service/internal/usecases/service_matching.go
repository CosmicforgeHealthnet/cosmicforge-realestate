package usecases

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// Ranking is opt-in. Return a bounded, fresh set, never an ID cursor into
// a rating or availability order that can change between requests.
type matchPreferences struct {
	ranked             bool
	preferred, exclude *ids.ID
	property           string
	lat, lon           *int
	start, end         *time.Time
}

func servicePreferences(r *http.Request, q discoveryFilter) (matchPreferences, error) {
	var p matchPreferences
	if q.ID != nil {
		return p, nil
	}
	v := r.URL.Query()
	invalid := apperrors.InvalidRequest("Check the service area, time window and match preferences.")
	for _, key := range []string{"ranked", "preferred_service_id", "exclude_service_id", "property_type", "lat_e1", "lon_e1", "starts_after", "starts_before"} {
		if len(v[key]) > 1 {
			return p, invalid
		}
	}
	switch v.Get("ranked") {
	case "true":
		p.ranked = true
	case "", "false":
	default:
		return p, invalid
	}
	for key, dest := range map[string]**ids.ID{"preferred_service_id": &p.preferred, "exclude_service_id": &p.exclude} {
		if raw := v.Get(key); raw != "" {
			id, e := ids.ParseV7(raw)
			if e != nil {
				return p, invalid
			}
			*dest = &id
		}
	}
	if p.ranked && (q.Cursor != nil || q.Region == "" || v.Get("available") == "false") || p.preferred != nil && (!p.ranked || p.exclude != nil && *p.exclude == *p.preferred) {
		return p, invalid
	}
	p.property = strings.ToUpper(strings.TrimSpace(v.Get("property_type")))
	if len(p.property) > 80 {
		return p, invalid
	}
	if v.Has("lat_e1") || v.Has("lon_e1") {
		lat, e := strconv.Atoi(v.Get("lat_e1"))
		lon, f := strconv.Atoi(v.Get("lon_e1"))
		area := domainkit.DispatchArea{Latitude: &lat, Longitude: &lon}
		if e != nil || f != nil || !area.Valid() || q.Region == "" {
			return p, invalid
		}
		p.lat, p.lon = &lat, &lon
	}
	if v.Has("starts_after") || v.Has("starts_before") {
		start, e := time.Parse(time.RFC3339, v.Get("starts_after"))
		end, f := time.Parse(time.RFC3339, v.Get("starts_before"))
		if e != nil || f != nil || !end.After(start) || end.Sub(start) > 90*24*time.Hour || v.Get("available") == "false" {
			return p, invalid
		}
		p.start, p.end = &start, &end
	}
	return p, nil
}

const rankedDirectoryResults = `), ranked AS (
 SELECT m.id,m.item,row_number() OVER (ORDER BY
   (m.id=$23::uuid) DESC NULLS LAST,
   (lower(m.item->>'name')=lower($15)) DESC,
   rating.rating DESC NULLS LAST, rating.review_count DESC NULLS LAST,
   (m.item->>'approximate_distance_km')::integer ASC NULLS LAST,
   (m.item->'draft'->>'capacity')::int DESC,m.id) AS position
 FROM matches m LEFT JOIN provider_listing_ratings rating ON rating.role=m.role AND rating.listing_id=m.id
 WHERE $2::uuid IS NULL
), totals AS (
 SELECT m.role,m.category_key,c.label,count(*) AS count
 FROM matches m JOIN provider_taxonomy_nodes c ON c.key=m.category_key AND c.role=m.role AND c.level='CATEGORY'
 GROUP BY m.role,m.category_key,c.label
)
SELECT coalesce((SELECT jsonb_agg(item ORDER BY position) FROM ranked WHERE position<=$3),'[]'::jsonb),
 coalesce((SELECT jsonb_agg(to_jsonb(totals) ORDER BY role,category_key) FROM totals),'[]'::jsonb)`
