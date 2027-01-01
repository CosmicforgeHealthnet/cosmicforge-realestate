package routing

import (
	"net/url"
	"strings"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

// Every documented Marketplace operation reaches Marketplace, for its own
// customers only, and every public path that changes sign-in is limited.
func TestEveryMarketplaceOperationIsRegistered(t *testing.T) {
	routes, err := Build(map[platform.Service]*url.URL{platform.MarketplaceService: u("http://m:8080"), platform.ArtisanService: u("http://a:8080")}, nil)
	if err != nil {
		t.Fatal(err)
	}
	spec := testkit.OpenAPIOperations(t, "../../../../contracts/public/openapi/marketplace.yaml")
	if len(spec) == 0 {
		t.Fatal("no operations")
	}
	for op := range spec {
		method, path, _ := strings.Cut(op, " ")
		r, ok := Match(routes, path)
		if !ok || r.Service != platform.MarketplaceService || !r.AllowsDomain(platform.DomainMarketplace) || r.AllowsDomain(platform.DomainArtisan) || !r.ForwardUserToken {
			t.Errorf("%s is not served to customers", op)
		}
		if strings.Contains(path, "/auth/") && r.CategoryFor(method, path, false) != CategoryAuthSensitive {
			t.Errorf("%s is not limited like a sign-in", op)
		}
	}
}
