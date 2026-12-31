package app

import (
	"net/http"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/legacyview"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestPropertyPassportDispatch(t *testing.T) {
	canonical, source, child := ids.New(), ids.New(), ids.New()
	for _, origin := range []struct{ zone, target string }{{"personal", "owner"}, {"business", "business"}} {
		base := Prefix + "/" + origin.zone + "/properties/" + canonical.String() + "/passport"
		target := "/api/v1/" + origin.target + "/properties/" + source.String() + "/passport"
		for _, tc := range []struct{ method, path string }{
			{"GET", ""}, {"GET", "/offers"}, {"GET", "/grants"}, {"GET", "/components/" + child.String() + "/report"},
			{"GET", "/cases"}, {"GET", "/legal-reviews"}, {"POST", "/grants"}, {"POST", "/legal-reviews"},
			{"POST", "/components/" + child.String() + "/decide"}, {"POST", "/grants/" + child.String() + "/revoke"}, {"POST", "/cases/" + child.String() + "/answer"},
		} {
			path := base + tc.path
			route, ok := legacyview.Resolve(tc.method, path, platform.APIGateway)
			if !ok || !reviewedFeature(route) || route.PropertyID != canonical {
				t.Errorf("contract route unavailable %s %s", tc.method, path)
				continue
			}
			if !validPropertyQuery(route, "") || validPropertyQuery(route, "property_id="+source.String()) || validPropertyQuery(route, "workspace_id="+child.String()) {
				t.Fatal("passport must use only the selected binding")
			}
			req, _ := http.NewRequest(tc.method, path, nil)
			if !route.RewritePropertyURL(req.URL, source) || req.URL.Path != target+tc.path {
				t.Fatalf("property rewrite changed a child or origin %v", req.URL)
			}
			if _, ok := legacyview.Resolve(tc.method, path, platform.PropertyManagerService); ok {
				t.Fatal("non-gateway caller accepted")
			}
			route.Method = http.MethodDelete
			if reviewedFeature(route) {
				t.Fatal("method not in the contract")
			}
			route.Method = tc.method
			route.Template += "/new"
			if reviewedFeature(route) {
				t.Fatal("unknown child accepted")
			}
		}
	}
}
