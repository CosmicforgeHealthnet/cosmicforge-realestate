// Package legacyview resolves canonical feature names to the approved origin
// paths. It grants no actor, workspace, mandate or property authorization.
// Callers must authenticate the inbound token for Property Operations before
// Resolve and enforce the origin's own authorization before executing a handler.
package legacyview

import (
	_ "embed"
	"net/http"
	"net/url"
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/go-chi/chi/v5"
)

//go:generate python -X utf8 generate.py
//go:embed routes.tsv
var inventory string

// Origin distinguishes personal and corporate legal authority, independently
// of URL aliases or shared authentication.
type Origin string

const (
	Personal Origin = "personal"
	Business Origin = "business"
)

type Route struct {
	Origin                                    Origin
	Domain                                    platform.Domain
	Service                                   platform.Service
	Method, Template, LegacyPath, OperationID string
	Internal                                  bool
	// PropertyID is zero when property scope must be obtained from the resource
	// or body. A nonzero value is the origin identifier and still needs proof.
	PropertyID      ids.ID
	propertySegment int
}

// RewriteURL replaces only the path on a cloned inbound request. Clear the
// alternate encoding so a downstream router cannot see a different path.
// Rebuild RequestURI from URL.RequestURI() when using an in-process router.
// Also reset the inbound chi context before routing at the origin.
func (r Route) RewriteURL(u *url.URL) {
	u.Path = r.LegacyPath
	u.RawPath = ""
}

// RewritePropertyURL changes only the validated property segment and retains
// the query. A subordinate identifier can never replace the property scope.
func (r Route) RewritePropertyURL(u *url.URL, source ids.ID) bool {
	if r.PropertyID.IsZero() || source.ValidateV7() != nil {
		return false
	}
	parts := strings.Split(r.LegacyPath, "/")
	if r.propertySegment < 0 || r.propertySegment >= len(parts) ||
		parts[r.propertySegment] != r.PropertyID.String() {
		return false
	}
	parts[r.propertySegment] = source.String()
	u.Path, u.RawPath = strings.Join(parts, "/"), ""
	return true
}

type zone struct {
	origin         Origin
	domain         platform.Domain
	service        platform.Service
	internal       bool
	prefix, target string
}

var zones = [...]zone{
	{Personal, platform.DomainIndividualOwner, platform.IndividualOwnerService, false, "/api/v1/property-operations/personal/", "/api/v1/owner/"},
	{Personal, platform.DomainIndividualOwner, platform.IndividualOwnerService, true, "/internal/v1/property-operations/personal/", "/internal/v1/owner/"},
	{Business, platform.DomainBusinessOperations, platform.BusinessOperationsService, false, "/api/v1/property-operations/business/", "/api/v1/business/"},
	{Business, platform.DomainBusinessOperations, platform.BusinessOperationsService, true, "/internal/v1/property-operations/business/", "/internal/v1/business-supply/"},
}

type rule struct {
	zone
	operation       string
	allowed         map[platform.Service]bool
	propertySegment int
}

type key struct{ method, pattern string }

type table struct {
	tree  *chi.Mux
	rules map[key]rule
}

var catalog = compile()

func compile() table {
	tab := table{chi.NewRouter(), make(map[key]rule)}
	for row := range strings.Lines(inventory) {
		parts := strings.Split(strings.TrimRight(row, "\r\n"), "\t")
		if len(parts) != 4 {
			panic("invalid embedded feature inventory")
		}
		k := key{parts[0], parts[1]}
		r := rule{operation: parts[2], propertySegment: -1}
		for _, area := range zones {
			if strings.HasPrefix(k.pattern, area.prefix) {
				r.zone = area
				break
			}
		}
		if _, duplicate := tab.rules[k]; duplicate || r.origin == "" || r.operation == "" {
			panic("invalid feature mapping " + k.pattern)
		}
		// In the two reviewed Business graph views the root is always a
		// canonical property, never an arbitrary inventory node.
		graph := k.method == http.MethodGet && (k.pattern == "/api/v1/property-operations/business/inventory-nodes/{id}/hierarchy" ||
			k.pattern == "/api/v1/property-operations/business/inventory-nodes/{id}/summary")
		for i, part := range strings.Split(k.pattern, "/") {
			if graph && part == "inventory-nodes" {
				r.propertySegment = i + 1
			}
			if part == "properties" && (strings.Contains(k.pattern, "/properties/{property_id}") || strings.Contains(k.pattern, "/properties/{id}")) {
				r.propertySegment = i + 1
			}
		}
		if parts[3] != "-" {
			r.allowed = make(map[platform.Service]bool)
			for caller := range strings.SplitSeq(parts[3], ",") {
				service := platform.Service(caller)
				if !platform.KnownService(caller) || r.internal == (service == platform.APIGateway) || service == platform.PropertyOperationsService {
					panic("invalid caller mapping " + k.pattern)
				}
				r.allowed[service] = true
			}
		}
		// The matcher is private. All routes, including origin-only rows, occupy
		// their published path so a denied literal cannot fall back to a wildcard.
		tab.tree.Method(k.method, k.pattern, http.NotFoundHandler())
		tab.rules[k] = r
	}
	return tab
}

// Resolve requires the unmodified HTTP method, r.URL.EscapedPath() and the
// authenticated service principal. It never uses request headers to choose a
// caller. No fallback is provided for unsupported paths, methods or callers.
func Resolve(method, escapedPath string, caller platform.Service) (Route, bool) {
	if !validPath(escapedPath) {
		return Route{}, false
	}
	pattern := catalog.tree.Find(chi.NewRouteContext(), method, escapedPath)
	r, ok := catalog.rules[key{method, pattern}]
	if !ok || !r.allowed[caller] {
		return Route{}, false
	}
	target := Route{
		Method: method, Template: pattern, Origin: r.origin, Service: r.service, Domain: r.domain,
		LegacyPath: r.target + strings.TrimPrefix(escapedPath, r.prefix), OperationID: r.operation, Internal: r.internal,
	}
	if r.propertySegment >= 0 {
		value := strings.Split(escapedPath, "/")[r.propertySegment]
		id, err := ids.ParseV7(value)
		if err != nil || value != id.String() {
			return Route{}, false
		}
		target.PropertyID = id
		target.propertySegment = r.propertySegment + strings.Count(r.target, "/") - strings.Count(r.prefix, "/")
	}
	return target, true
}

// Published templates use literal segments, UUIDs and short opaque keys.
// Do not unescape, case-fold, path-clean or normalize an ambiguous address.
func validPath(path string) bool {
	if !strings.HasPrefix(path, "/") {
		return false
	}
	for seg := range strings.SplitSeq(path[1:], "/") {
		if seg == "" || seg == "." || seg == ".." {
			return false
		}
		for i := 0; i < len(seg); i++ {
			c := seg[i]
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.' || c == '~' || c == ':') {
				return false
			}
		}
	}
	return true
}
