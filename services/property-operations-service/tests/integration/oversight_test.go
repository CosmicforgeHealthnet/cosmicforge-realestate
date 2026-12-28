package integration

import (
	"io"
	"net/http"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/oversight/oversighttest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// Administration sees every list of the canonical, owner and company records,
// and nobody else does.
func TestAdministrationLists(t *testing.T) {
	f, _ := canonicalFixture(t)
	oversighttest.Every(t, func(caller platform.Service, d serviceauth.Delegation, path string) (int, []byte) {
		token, err := f.signers[caller].TokenFor(string(platform.PropertyOperationsService), d)
		if err != nil {
			t.Fatal(err)
		}
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, f.server.URL+path, nil)
		req.Header.Set(serviceauth.HeaderAuthorization, "Bearer "+token)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		raw, _ := io.ReadAll(res.Body)
		return res.StatusCode, raw
	}, "companies", "owners", "company-staff", "company-listings")
}
