package app

import (
	"net/http"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/legacyview"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestPropertyMaintenanceReadScope(t *testing.T) {
	canonical, source, selector := ids.New(), ids.New(), ids.New()
	base := Prefix + "/personal/properties/" + canonical.String() + "/"
	for _, tc := range []struct {
		path, filter string
		invalid      []string
	}{
		{"utilities", "", []string{"utility_account_id=" + selector.String()}},
		{"meter-readings", "utility_account_id=" + selector.String(), []string{"utility_account_id=", "utility_account_id=invalid"}},
		{"utility-bills", "utility_account_id=" + selector.String(), []string{"utility_account_id=%", "utility_account_id=00000000-0000-0000-0000-000000000000"}},
		{"preventive-schedules", "", []string{"kind=FIT_OUT_REQUEST"}},
		{"observations", "kind=FIT_OUT_REQUEST", []string{"kind=", "kind=*", "kind=land_issue"}},
	} {
		t.Run(tc.path, func(t *testing.T) {
			path := base + tc.path
			route, ok := legacyview.Resolve(http.MethodGet, path, platform.APIGateway)
			if !ok || !reviewedFeature(route) || route.PropertyID != canonical || !validPropertyQuery(route, "") || !validPropertyQuery(route, tc.filter) {
				t.Fatalf("unavailable route or filter %v", route)
			}
			if tc.filter != "" && validPropertyQuery(route, tc.filter+"&"+tc.filter) {
				t.Fatal("duplicate selector accepted")
			}
			for _, bad := range append(tc.invalid, "property_id="+source.String(), "owner_account_id="+selector.String(), "workspace_id="+selector.String(), "organisation_id="+selector.String()) {
				if validPropertyQuery(route, bad) {
					t.Errorf("accepted %q", bad)
				}
			}
			req, _ := http.NewRequest(http.MethodGet, path+"?"+tc.filter, nil)
			if !route.RewritePropertyURL(req.URL, source) || req.URL.Path != "/api/v1/owner/properties/"+source.String()+"/"+tc.path || req.URL.RawQuery != tc.filter {
				t.Fatalf("incorrect source request %v", req.URL)
			}
			if _, ok := legacyview.Resolve(http.MethodGet, path, platform.PropertyManagerService); ok {
				t.Fatal("non-gateway user request accepted")
			}
			if command, ok := legacyview.Resolve(http.MethodPost, path, platform.APIGateway); ok && reviewedFeature(command) {
				t.Fatal("a command acquired read permission")
			}
		})
	}
}
