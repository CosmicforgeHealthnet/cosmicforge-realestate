package routing

import "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"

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
	for _, view := range []string{"account", "workspaces", "properties", "personal", "business"} {
		prefix := propertyOperationsPrefix + view + "/"
		routes = append(routes, Route{
			Name: "property-operations-" + view, Prefix: prefix,
			Service: platform.PropertyOperationsService, Auth: AuthRequired, Category: CategoryAuthenticated,
			ActorDomains:     []platform.Domain{platform.DomainPropertyOperations},
			RequireWorkspace: view == "properties" || view == "personal" || view == "business",
			Rules: []Rule{
				{Prefix: prefix + "auth/", Category: CategoryAuthSensitive},
				{Prefix: prefix + "staff/invitations/accept", Category: CategoryAuthSensitive},
			},
		})
	}
	return routes
}
