package usecases

import (
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/catalogue"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

var categoryLocale = regexp.MustCompile("^[a-z]{2,3}(-[A-Z]{2})?$")
var categoryIcon = regexp.MustCompile("^[a-z][a-z0-9_-]{1,39}$")

type displayedNode struct {
	catalogue.Node
	Icon   string `json:"icon,omitempty"`
	Order  int    `json:"display_order,omitempty"`
	Locale string `json:"locale"`
}

type categoryDecoration struct {
	Matched  bool
	Settings *domainkit.ProviderCategoryDisplay
}

func validCategoryDisplay(d *domainkit.ProviderCategoryDisplay) bool {
	if d.Order < 1 || d.Order > 10000 || !categoryIcon.MatchString(d.Icon) || len(d.Labels) == 0 || len(d.Labels) > 20 {
		return false
	}
	for k, label := range d.Labels {
		if !categoryLocale.MatchString(k) || !validLabels([]string{label}) || strings.ContainsAny(label, "<>") {
			return false
		}
	}
	return true
}

func sortCategories(items []displayedNode) {
	// Preserve original seed order for ties and all uncurated nodes.
	slices.SortStableFunc(items, func(a, b displayedNode) int {
		if a.Order == b.Order {
			return 0
		}
		if a.Order == 0 {
			return 1
		}
		if b.Order == 0 {
			return -1
		}
		return a.Order - b.Order
	})
}

func (s *svc) categoryDisplay(r *http.Request, role, filter string) (map[ids.ID]categoryDecoration, error) {
	rows, err := s.rt.Pool.Query(r.Context(), `WITH live AS (
 SELECT DISTINCT ON(type_id) type_id,policy FROM provider_publication_policies
 WHERE effective_at<=now() ORDER BY type_id,revision DESC)
 SELECT type_id,policy->'display',($1<>'' AND EXISTS(
 SELECT FROM jsonb_array_elements_text(policy->'aliases') a WHERE strpos(lower(a.value),$1)>0))
 FROM live WHERE policy->>'retired'='false' AND ($2='' OR policy->>'role'=$2)
 AND (policy ? 'display' OR $1<>'' AND policy ? 'aliases')`, filter, role)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[ids.ID]categoryDecoration{}
	for rows.Next() {
		var id ids.ID
		var d categoryDecoration
		if err := rows.Scan(&id, &d.Settings, &d.Matched); err != nil {
			return nil, err
		}
		result[id] = d
	}
	return result, rows.Err()
}
