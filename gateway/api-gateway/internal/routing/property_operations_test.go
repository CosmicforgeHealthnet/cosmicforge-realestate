package routing

import (
	"net/url"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestPropertyOperationsGatewayRoutePolicy(t *testing.T) {
	routes, err := Build(map[platform.Service]*url.URL{platform.PropertyOperationsService: u("http://property-operations-service:8080")}, nil)
	if err != nil {
		t.Fatal(err)
	}
	base := DomainPrefix(platform.DomainPropertyOperations)
	if base != "/api/v1/property-operations/" {
		t.Fatal(base)
	}
	for _, tc := range []struct {
		path             string
		mode             AuthMode
		sensitive, scope bool
	}{
		{"auth/exchange", AuthOptional, true, false},
		{"auth/refresh", AuthOptional, true, false},
		{"auth/logout", AuthRequired, true, false},
		{"auth/link", AuthRequired, true, false},
		{"account", AuthRequired, false, false},
		{"properties/id", AuthRequired, false, true},
		{"workspaces", AuthRequired, false, false},
		{"workspaces/id/switch", AuthRequired, false, false},
		{"business/staff/invitations/accept", AuthRequired, true, true},
		{"business/organisation", AuthRequired, false, true},
		{"personal/properties", AuthRequired, false, true},
	} {
		path := base + tc.path
		r, ok := Match(routes, path)
		if !ok || r.Service != platform.PropertyOperationsService || r.Auth != tc.mode || r.ForwardUserToken ||
			r.RequireWorkspace != tc.scope || (r.CategoryFor("POST", path, true) == CategoryAuthSensitive) != tc.sensitive ||
			!r.AllowsDomain(platform.DomainPropertyOperations) || r.AllowsDomain(platform.DomainIndividualOwner) || r.AllowsDomain(platform.DomainBusinessOperations) {
			t.Errorf("wrong policy %s %+v", path, r)
		}
	}
	for _, path := range []string{base + "auth/exchange/private", base + "auth/registration", base + "internal", base + "business-supply", base + "admin", "/internal/v1/business-supply/channel-receipts", "/internal/v1/property-operations/business/channel-receipts", "/api/v1/owner/login"} {
		if _, ok := Match(routes, path); ok {
			t.Errorf("unexpected route %s", path)
		}
	}
}
