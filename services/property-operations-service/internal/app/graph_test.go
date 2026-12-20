package app

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/legacyview"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestBusinessGraphOnlyAcceptsCanonicalPropertyRoot(t *testing.T) {
	id, source := ids.New(), ids.New()
	base := Prefix + "/business/inventory-nodes/"
	for _, path := range []string{"hierarchy", "summary"} {
		canonical := base + id.String() + "/" + path
		route, ok := legacyview.Resolve(http.MethodGet, canonical, platform.APIGateway)
		if !ok || !reviewedFeature(route) || route.PropertyID != id {
			t.Fatal("missing property-root view", canonical)
		}
		u, err := url.Parse(canonical)
		if err != nil || !route.RewritePropertyURL(u, source) || u.Path != "/api/v1/business/inventory-nodes/"+source.String()+"/"+path {
			t.Fatal("wrong origin translation", u)
		}
		if validPropertyQuery(route, "limit=10&offset=0") != (path == "hierarchy") || validPropertyQuery(route, "limit=1&limit=2") {
			t.Fatal("pagination policy", canonical)
		}
		if validPropertyQuery(route, "property_id="+source.String()) || validPropertyQuery(route, "organisation_id="+source.String()) {
			t.Fatal("source override", canonical)
		}
		if _, ok = legacyview.Resolve(http.MethodGet, canonical, platform.BusinessOperationsService); ok {
			t.Fatal("non-gateway user request accepted")
		}
		if _, ok = legacyview.Resolve(http.MethodGet, base+"invalid/"+path, platform.APIGateway); ok {
			t.Fatal("invalid identifier")
		}
	}
	for _, sibling := range []string{"history", "mappings", "verification", "space-graphs", "media"} {
		r, ok := legacyview.Resolve(http.MethodGet, base+id.String()+"/"+sibling, platform.APIGateway)
		if !ok || !r.PropertyID.IsZero() || reviewedFeature(r) {
			t.Fatal("unreviewed child mapped to a property", sibling)
		}
	}
}
