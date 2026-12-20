package app

import (
	"context"
	"errors"
	"net/http"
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
		// Start with exact resource reads. A URL mapping alone does not determine
		// all resource IDs involved in an origin operation.
		if !reviewedFeature(route) || r.URL.RawQuery != "" {
			domainkit.Fail(w, r, apperrors.PermissionDenied("Canonical access is unavailable for this operation."))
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
		req.URL.Path = strings.TrimSuffix(req.URL.Path, route.PropertyID.String()) + scope.PropertyID.String()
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

func reviewedFeature(route legacyview.Route) bool {
	return route.Method == http.MethodGet && !route.PropertyID.IsZero() &&
		(route.Template == Prefix+"/personal/properties/{property_id}" ||
			route.Template == Prefix+"/business/properties/{id}")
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
	if status == http.StatusOK {
		w.Header().Set("X-Canonical-Property-ID", w.id.String())
	}
	w.Header().Set("Cache-Control", "no-store")
	w.ResponseWriter.WriteHeader(status)
}
