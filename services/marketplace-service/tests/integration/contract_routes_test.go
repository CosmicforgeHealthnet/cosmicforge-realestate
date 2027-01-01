package integration

import (
	"net/http"
	"testing"

	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
	"github.com/go-chi/chi/v5"
)

// The public contract lists exactly the routes that Marketplace serves: none
// is undocumented and none is only promised.
func TestPublicContractMatchesTheRoutes(t *testing.T) {
	m := newMarket(t)
	served, ok := m.RT.Handler(m.App).(chi.Routes)
	if !ok {
		t.Fatal("the routes cannot be read")
	}
	var routes []testkit.Route
	if err := chi.Walk(served, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		routes = append(routes, testkit.Route{Method: method, Path: route})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	testkit.AssertRoutesMatchOpenAPI(t, "../../../../contracts/public/openapi/marketplace.yaml", routes, "/api/v1/marketplace")
}
