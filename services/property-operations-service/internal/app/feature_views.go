package app

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/authority"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/legacyview"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	"github.com/go-chi/chi/v5"
)

type originView interface {
	ServeCanonical(http.ResponseWriter, *http.Request, ids.ID, ids.ID, ids.ID)
	ServeInternal(http.ResponseWriter, *http.Request)
}

func mountFeatureViews(r chi.Router, rt *domainkit.Runtime, personal, enterprise originView) {
	s := API{store: authority.New(rt.Pool)}
	selectOrigin := func(route legacyview.Route) (originView, authority.Origin) {
		if route.Origin == legacyview.Personal {
			return personal, authority.Owner
		}
		return enterprise, authority.Business
	}
	user := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		route, ok := legacyview.Resolve(r.Method, r.URL.EscapedPath(), platform.APIGateway)
		if !ok {
			httpx.NotFoundHandler().ServeHTTP(w, r)
			return
		}
		session, workspace, ok := s.actor(w, r)
		if !ok {
			return
		}
		if grant, matched := projectPaymentGrant(route); matched {
			if r.URL.RawQuery != "" {
				domainkit.Fail(w, r, apperrors.InvalidRequest("Use the documented project payment parameters."))
				return
			}
			target, origin := selectOrigin(route)
			if target == nil {
				httpx.NotFoundHandler().ServeHTTP(w, r)
				return
			}
			scope, property, err := s.store.ProjectPaymentScope(r.Context(), session, workspace, grant, origin)
			if errors.Is(err, authority.ErrUnavailable) {
				httpx.NotFoundHandler().ServeHTTP(w, r)
				return
			}
			if err != nil {
				domainkit.Fail(w, r, err)
				return
			}
			target.ServeCanonical(&propertyResponse{ResponseWriter: w, id: property}, featureRequest(r, route), scope.AccountID, scope.SessionID, scope.OrganizationID)
			return
		}
		if rule, record, matched := professionalRule(route); matched {
			target, origin := selectOrigin(route)
			s.serveWork(w, r, route, rule, record, session, workspace, target, origin)
			return
		}
		// The remaining reviewed operations address an exact property. A URL mapping alone does not
		// determine all resource IDs involved in an origin operation.
		if !reviewedFeature(route) {
			domainkit.Fail(w, r, apperrors.PermissionDenied("Canonical access is unavailable for this operation."))
			return
		}
		if !validPropertyQuery(route, r.URL.RawQuery) {
			domainkit.Fail(w, r, apperrors.InvalidRequest("Use the documented property view filters."))
			return
		}
		target, origin := selectOrigin(route)
		scope, err := s.store.FeatureScope(r.Context(), session, workspace, route.PropertyID, origin)
		if errors.Is(err, authority.ErrUnavailable) {
			httpx.NotFoundHandler().ServeHTTP(w, r)
			return
		}
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		req := featureRequest(r, route)
		if !route.RewritePropertyURL(req.URL, scope.PropertyID) {
			httpx.NotFoundHandler().ServeHTTP(w, r)
			return
		}
		req.RequestURI = req.URL.RequestURI()
		target.ServeCanonical(&propertyResponse{ResponseWriter: w, id: route.PropertyID}, req, scope.AccountID, scope.SessionID, scope.OrganizationID)
	})
	userAuth := serviceauth.Authenticate(rt.Cfg.Identity.Verifier, serviceauth.HeaderServiceAuthorization)(
		serviceauth.RequireCaller(platform.APIGateway)(httpx.MaxBody(domainkit.MaxBody)(user)))
	r.Handle(Prefix+"/personal/*", userAuth)
	r.Handle(Prefix+"/business/*", userAuth)

	service := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, _ := serviceauth.PrincipalFrom(r.Context())
		route, ok := legacyview.Resolve(r.Method, r.URL.EscapedPath(), p.Service)
		if !ok || !route.Internal {
			httpx.NotFoundHandler().ServeHTTP(w, r)
			return
		}
		target, _ := selectOrigin(route)
		target.ServeInternal(w, featureRequest(r, route))
	})
	internalAuth := serviceauth.Authenticate(rt.Cfg.Identity.Verifier, serviceauth.HeaderAuthorization)(httpx.MaxBody(1 << 20)(service))
	r.Handle("/internal/v1/property-operations/personal/*", internalAuth)
	r.Handle("/internal/v1/property-operations/business/*", internalAuth)
}

func projectPaymentGrant(route legacyview.Route) (ids.ID, bool) {
	_, template, found := strings.Cut(route.Template, "/project-authorizations/{id}/payments/")
	if !found || template == "" {
		return ids.Nil, false
	}
	_, legacy, found := strings.Cut(route.LegacyPath, "/project-authorizations/")
	grant, _, separated := strings.Cut(legacy, "/payments/")
	id, err := ids.ParseV7(grant)
	return id, found && separated && err == nil
}

var businessInventoryFilters = []string{"limit", "offset", "state", "q", "branch_id"}

var propertyReads = map[string][]string{
	Prefix + "/business/inventory-nodes/{id}/hierarchy":                {"limit", "offset"},
	Prefix + "/business/inventory-nodes/{id}/summary":                  nil,
	Prefix + "/personal/properties/{property_id}":                      nil,
	Prefix + "/personal/properties/{property_id}/assets":               {"include_retired"},
	Prefix + "/personal/properties/{property_id}/history":              {"cursor", "limit"},
	Prefix + "/personal/properties/{property_id}/ownership":            nil,
	Prefix + "/personal/properties/{property_id}/parcels":              nil,
	Prefix + "/personal/properties/{property_id}/units":                {"include_archived"},
	Prefix + "/personal/properties/{property_id}/utilities":            nil,
	Prefix + "/personal/properties/{property_id}/meter-readings":       {"utility_account_id"},
	Prefix + "/personal/properties/{property_id}/utility-bills":        {"utility_account_id"},
	Prefix + "/personal/properties/{property_id}/observations":         {"kind"},
	Prefix + "/personal/properties/{property_id}/preventive-schedules": nil,
	Prefix + "/business/properties/{id}":                               nil,
	Prefix + "/business/properties/{id}/facilities":                    businessInventoryFilters,
	Prefix + "/business/properties/{id}/room-types":                    businessInventoryFilters,
	Prefix + "/business/properties/{id}/rooms":                         businessInventoryFilters,
	Prefix + "/business/properties/{id}/units":                         businessInventoryFilters,
}

func reviewedFeature(route legacyview.Route) bool {
	if route.Internal || route.PropertyID.IsZero() {
		return false
	}
	if _, reviewed := propertyReads[route.Template]; reviewed {
		return route.Method == http.MethodGet
	}
	// Passport handlers bind every component, grant and case to this
	// property and enforce origin capabilities, version and step-up rules.
	// Keep the method and template explicit so new children stay closed.
	if route.Origin != legacyview.Personal && route.Origin != legacyview.Business {
		return false
	}
	child, ok := strings.CutPrefix(route.Template, Prefix+"/"+string(route.Origin)+"/properties/{property_id}/passport")
	if !ok {
		return false
	}
	switch child {
	case "", "/offers", "/cases", "/components/{component_id}/report":
		return route.Method == http.MethodGet
	case "/grants", "/legal-reviews":
		return route.Method == http.MethodGet || route.Method == http.MethodPost
	case "/cases/{case_id}/answer", "/components/{component_id}/decide", "/grants/{grant_id}/revoke":
		return route.Method == http.MethodPost
	}
	return false
}

func validPropertyQuery(route legacyview.Route, raw string) bool {
	query, err := url.ParseQuery(raw)
	if err != nil {
		return false
	}
	for key, values := range query {
		if !slices.Contains(propertyReads[route.Template], key) || len(values) != 1 {
			return false
		}
		switch key {
		case "utility_account_id":
			// Empty is an unfiltered list at the origin. Require an exact
			// selector when supplied and retain the property constraint.
			id, err := ids.ParseV7(values[0])
			if err != nil || id.String() != values[0] {
				return false
			}
		case "kind":
			switch values[0] {
			case "LAND_INSPECTION", "LAND_ISSUE", "COMMERCIAL_INSPECTION", "FIT_OUT_REQUEST":
			default:
				return false
			}
		}
	}
	return true
}

func featureRequest(r *http.Request, route legacyview.Route) *http.Request {
	req := r.Clone(context.WithValue(r.Context(), chi.RouteCtxKey, chi.NewRouteContext()))
	route.RewriteURL(req.URL)
	req.RequestURI = req.URL.RequestURI()
	req.Header.Set(requestcontext.HeaderRequestID, requestcontext.RequestID(r.Context()))
	req.Header.Del(serviceauth.HeaderServiceAuthorization)
	req.Header.Del(serviceauth.HeaderAuthorization)
	return req
}

type propertyResponse struct {
	http.ResponseWriter
	id ids.ID
}

func (w *propertyResponse) WriteHeader(status int) {
	w.Header().Del("X-Canonical-Property-ID")
	if status == http.StatusOK || status == http.StatusCreated {
		w.Header().Set("X-Canonical-Property-ID", w.id.String())
	}
	w.Header().Set("Cache-Control", "no-store")
	w.ResponseWriter.WriteHeader(status)
}
