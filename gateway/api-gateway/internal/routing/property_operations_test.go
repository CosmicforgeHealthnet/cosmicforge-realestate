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
		{"auth/register", AuthOptional, true, false},
		{"auth/login", AuthOptional, true, false},
		{"auth/mfa/send", AuthOptional, true, false},
		{"auth/mfa/verify", AuthOptional, true, false},
		{"auth/setup/email/send", AuthOptional, true, false},
		{"auth/setup/email/confirm", AuthOptional, true, false},
		{"auth/setup/mfa/start", AuthOptional, true, false},
		{"auth/setup/mfa/confirm", AuthOptional, true, false},
		{"auth/setup/complete", AuthOptional, true, false},
		{"auth/password/forgot", AuthOptional, true, false},
		{"auth/password/reset", AuthOptional, true, false},
		{"auth/password/change", AuthOptional, true, false},
		{"auth/otp/verify", AuthOptional, true, false},
		{"auth/setup/company/start", AuthOptional, true, false},
		{"auth/setup/company", AuthOptional, true, false},
		{"auth/identity-recovery", AuthOptional, true, false},
		{"auth/identity-recovery/evidence/complete", AuthOptional, true, false},
		{"auth/identity-recovery/cancel", AuthOptional, true, false},
		{"auth/invitations/accept", AuthRequired, true, false},
		{"auth/phone/start", AuthRequired, true, false},
		{"auth/phone/confirm", AuthRequired, true, false},
		{"auth/email/start", AuthRequired, true, false},
		{"auth/email/confirm", AuthRequired, true, false},
		{"auth/origin-access", AuthRequired, true, false},
		{"auth/step-up", AuthRequired, true, false},
		{"auth/step-up/challenge", AuthRequired, true, false},
		{"auth/identities/login", AuthRequired, true, false},
		{"auth/identities/verify", AuthRequired, true, false},
		{"account", AuthRequired, false, false},
		{"me/ownesto-id", AuthRequired, false, false},
		{"account-links", AuthRequired, false, false},
		{"account-links/id/revoke", AuthRequired, false, false},
		{"link-requests", AuthRequired, true, false},
		{"link-requests/contact-codes", AuthRequired, true, false},
		{"property-claims", AuthRequired, false, false},
		{"property-claims/candidates", AuthRequired, false, false},
		{"property-claims/id", AuthRequired, false, false},
		{"property-claims/id/confirm", AuthRequired, false, false},
		{"property-claims/id/correct", AuthRequired, false, false},
		{"property-claims/id/contest", AuthRequired, false, false},
		{"property-claims/id/withdraw", AuthRequired, false, false},
		{"workspaces/id/sold-claims", AuthRequired, false, false},
		{"workspaces/id/sold-claims/id/contest", AuthRequired, false, false},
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
	for _, path := range []string{base + "auth/exchange/private", base + "auth/registration", base + "auth/login/private", base + "auth/setup", base + "auth/identities", base + "auth/mfa", base + "internal", base + "business-supply", base + "admin", base + "property-claims-internal", "/internal/v1/business-supply/channel-receipts", "/internal/v1/property-operations/business/channel-receipts", "/api/v1/owner/login"} {
		if _, ok := Match(routes, path); ok {
			t.Errorf("unexpected route %s", path)
		}
	}
}
