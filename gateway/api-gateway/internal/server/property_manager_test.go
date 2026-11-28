package server

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/gateway/api-gateway/internal/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/gateway/api-gateway/internal/routing"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/auth"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/jwt"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

// TestPropertyManagerEdge covers spec §17 (gateway): the public manager
// directory is reachable anonymously, the PM workspace accepts only PM
// tokens (forwarded for live-session re-verification), foreign domain tokens
// are refused, and PM internal routes are never exposed at the edge.
func TestPropertyManagerEdge(t *testing.T) {
	pm, owner := newUpstream(t), newUpstream(t)
	pmKey := testkit.SigningKey(t, "pm-1")
	var pmIssuer *auth.Issuer
	e := setup(t, func(cfg *config.Config) {
		routes, err := routing.Build(map[platform.Service]*url.URL{
			platform.IndividualOwnerService: owner.url(),
			platform.PropertyManagerService: pm.url(),
		}, nil)
		if err != nil {
			t.Fatal(err)
		}
		cfg.Routes = routes
		cfg.TrustedIssuers = append(cfg.TrustedIssuers, auth.TrustedIssuer{Issuer: "property-manager-service", Domain: platform.DomainPropertyManager,
			Keys: jwt.NewStaticKeys().Add("property-manager-service", "pm-1", pmKey.PublicKey())})
		pmIssuer, _ = auth.NewIssuer(auth.IssuerConfig{Issuer: "property-manager-service", Key: pmKey})
	})

	// Anonymous public discovery reaches property-manager-service without a user token.
	if resp, _ := e.do("GET", "/api/v1/property-manager/directory?region_code=NG-LA", "", nil, ""); resp.StatusCode != 200 {
		t.Fatalf("anonymous directory: %d", resp.StatusCode)
	}
	if r, _, hits := pm.snapshot(); hits != 1 || r.URL.Path != "/api/v1/property-manager/directory" || r.Header.Get("Authorization") != "" {
		t.Fatalf("directory forwarding: hits %d", hits)
	}

	// A foreign domain's token is refused on the PM workspace.
	ownerTok, _ := e.userToken(e.io)
	if resp, _ := e.do("GET", "/api/v1/property-manager/me", ownerTok, nil, ""); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("owner token on PM workspace: %d", resp.StatusCode)
	}
	if _, _, hits := pm.snapshot(); hits != 1 {
		t.Fatal("a refused request reached property-manager-service")
	}

	// A PM token is accepted and forwarded for the service's own live-session check.
	pmTok, _ := e.userToken(pmIssuer)
	if resp, _ := e.do("GET", "/api/v1/property-manager/me", pmTok, nil, ""); resp.StatusCode != 200 {
		t.Fatalf("PM token: %d", resp.StatusCode)
	}
	if r, _, _ := pm.snapshot(); r.Header.Get("Authorization") != "Bearer "+pmTok {
		t.Fatal("the PM user token must be forwarded for live-session re-verification")
	}

	// PM internal routes are never reachable through the edge.
	for _, p := range []string{"/internal/v1/manager-profiles/x", "/api/v1/property-manager/../../internal/v1/manager-staff-authorizations/x", "/api/v1/property-manager/%2e%2e/%2e%2e/internal/v1/accounts/x/status"} {
		req, _ := http.NewRequest("GET", e.srv.URL+"/", nil)
		req.URL.Opaque = p
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 404 {
			t.Errorf("%s -> %d", p, resp.StatusCode)
		}
	}
	if _, _, hits := pm.snapshot(); hits != 2 {
		t.Fatalf("internal path reached property-manager-service (hits %d)", hits)
	}
}
