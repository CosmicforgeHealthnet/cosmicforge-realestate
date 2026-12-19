package usecases

import (
	"net/http"
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/catalogue"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// A legacy profile trade can cover many different forms. Each example
// points into the pinned taxonomy and grants no right to publish or work.
var legacyTradeExamples = map[string]string{
	"PLUMBING":     "plumbing-water-sanitation/plumbing/plumbing/leak-repairs",
	"ELECTRICAL":   "electrical-energy-mechanical-services/electrical-services/wiring-devices/domestic-wiring",
	"CARPENTRY":    "building-construction-trades/carpentry-joinery/carpentry/door-fitting",
	"MASONRY":      "building-construction-trades/masonry-bricklaying/masonry/block-laying",
	"PAINTING":     "finishing-interior-installation/painting-wall-finishing/wall-finishing/interior-painting",
	"ROOFING":      "building-construction-trades/roofing-waterproofing/roof-water-protection/roof-repairs",
	"HVAC":         "electrical-energy-mechanical-services/air-conditioning-refrigeration/climate-cooling/ac-servicing",
	"APPLIANCE":    "electrical-energy-mechanical-services/home-appliance-repairs/repair/washing-machine-repair",
	"CLEANING":     "cleaning-housekeeping-hygiene/cleaning-hygiene-services/residential/regular-house-cleaning",
	"PEST_CONTROL": "cleaning-housekeeping-hygiene/cleaning-hygiene-services/pest-hygiene/preventive-pest-management",
	"LANDSCAPING":  "gardening-outdoor-services/landscaping/landscape-labour/garden-maintenance",
	"SECURITY":     "security-property-operations/security-manpower/security-staffing/security-guards",
	"GENERATOR":    "electrical-energy-mechanical-services/generator-services/generator-work/generator-servicing",
	"WELDING":      "building-construction-trades/welding-metalwork/metalwork/welding",
	"TILING":       "finishing-interior-installation/flooring-tiling/floor-and-wall/floor-tiling",
	"GENERAL":      "security-property-operations/facility-services/facility-support/general-maintenance",
}

type tradeExample struct {
	Trade       string `json:"trade"`
	Category    string `json:"category_key"`
	Subcategory ids.ID `json:"subcategory_id"`
	Type        ids.ID `json:"example_service_type_id"`
	Key         string `json:"example_key"`
	Schema      int    `json:"schema_version"`
}

func (s *svc) tradeMappings(w http.ResponseWriter, r *http.Request) {
	seed, e := catalogue.Open()
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	types := map[string]catalogue.Node{}
	for _, n := range seed.Nodes {
		if n.Role == Role && n.Level == "SERVICE_TYPE" {
			types[n.Key] = n
		}
	}
	items := make([]tradeExample, 0, len(Trades))
	for _, code := range Trades {
		n, ok := types["artisan/"+legacyTradeExamples[code]]
		if !ok || n.ParentID == nil {
			domainkit.Fail(w, r, apperrors.Unavailable("Trade navigation unavailable."))
			return
		}
		parts := strings.Split(n.Key, "/")
		if len(parts) != 5 || !seed.HasCategory(Role, strings.Join(parts[:3], "/")) {
			domainkit.Fail(w, r, apperrors.Unavailable("Invalid category reference."))
			return
		}
		items = append(items, tradeExample{Trade: code, Category: strings.Join(parts[:3], "/"), Subcategory: *n.ParentID, Type: n.ID, Key: n.Key, Schema: n.SchemaVersion})
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": items, "taxonomy_version": seed.Version, "navigation_only": true})
}
