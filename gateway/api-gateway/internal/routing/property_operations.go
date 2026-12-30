package routing

import (
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

const propertyOperationsPrefix = "/api/v1/property-operations/"

// Route only public entry points. Exchange takes an origin proof in its body,
// never an origin token as the new actor. The canonical service reads signed
// delegation, then verifies active sessions and membership authoritatively.
func propertyOperationsRoutes() []Route {
	var routes []Route
	for _, action := range []string{"exchange", "refresh", "logout", "link"} {
		mode := AuthOptional
		if action == "logout" || action == "link" {
			mode = AuthRequired
		}
		routes = append(routes, Route{
			Name:   "property-operations-auth-" + action,
			Prefix: propertyOperationsPrefix + "auth/" + action + "/", Exact: true,
			Service: platform.PropertyOperationsService, Auth: mode, Category: CategoryAuthSensitive,
			ActorDomains: []platform.Domain{platform.DomainPropertyOperations},
		})
	}
	// Sign-in and set-up carry a one-time code or a set-up token in the body. The
	// service alone checks them. The password routes only say that they are gone.
	for action, mode := range map[string]AuthMode{
		"register": AuthOptional, "login": AuthOptional, "otp/verify": AuthOptional, "mfa/send": AuthOptional, "mfa/verify": AuthOptional,
		"identity-recovery": AuthOptional, "identity-recovery/verify": AuthOptional, "identity-recovery/evidence": AuthOptional, "identity-recovery/evidence/complete": AuthOptional,
		"identity-recovery/submit": AuthOptional, "identity-recovery/status": AuthOptional, "identity-recovery/cancel": AuthOptional,
		"setup/email/send": AuthOptional, "setup/email/confirm": AuthOptional,
		"setup/mfa/start": AuthOptional, "setup/mfa/confirm": AuthOptional, "setup/complete": AuthOptional,
		"setup/company/start": AuthOptional, "setup/company": AuthOptional,
		"password/forgot": AuthOptional, "password/reset": AuthOptional, "password/change": AuthOptional,
		"step-up": AuthRequired, "step-up/challenge": AuthRequired,
		"identities/login": AuthRequired, "identities/verify": AuthRequired, "invitations/accept": AuthRequired,
		"phone/start": AuthRequired, "phone/confirm": AuthRequired, "email/start": AuthRequired, "email/confirm": AuthRequired,
		"origin-access": AuthRequired,
	} {
		routes = append(routes, Route{
			Name:   "property-operations-auth-" + strings.ReplaceAll(action, "/", "-"),
			Prefix: propertyOperationsPrefix + "auth/" + action + "/", Exact: true,
			Service: platform.PropertyOperationsService, Auth: mode, Category: CategoryAuthSensitive,
			ActorDomains: []platform.Domain{platform.DomainPropertyOperations},
		})
	}
	for _, view := range []string{"account", "me", "account-links", "link-requests", "property-claims", "companies", "workspaces", "properties", "personal", "business"} {
		prefix := propertyOperationsPrefix + view + "/"
		routes = append(routes, Route{
			Name: "property-operations-" + view, Prefix: prefix,
			Service: platform.PropertyOperationsService, Auth: AuthRequired, Category: CategoryAuthenticated,
			ActorDomains:     []platform.Domain{platform.DomainPropertyOperations},
			RequireWorkspace: view == "properties" || view == "personal" || view == "business",
			Rules: []Rule{
				{Prefix: prefix + "auth/", Category: CategoryAuthSensitive},
				{Prefix: prefix + "staff/invitations/accept", Category: CategoryAuthSensitive},
				{Method: "POST", Prefix: propertyOperationsPrefix + "link-requests", Category: CategoryAuthSensitive},
			},
		})
	}
	return routes
}
