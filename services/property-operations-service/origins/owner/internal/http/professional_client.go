package http

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/professionalclient"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/observability"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// NewProfessionalRouter serves /api/v1/owner/professional-services behind the
// same gateway, session and account checks as every other owner route.
func NewProfessionalRouter(cfg Config, prefix string) http.Handler {
	h := &Handler{svc: cfg.Service}
	g := cfg.Service.Professionals()
	g.Authorize = func(r *http.Request, k professionalclient.Kind) (professionalclient.Party, error) {
		return h.svc.ProfessionalParty(r.Context(), ownerSubject(r), k)
	}
	g.ManagedProperty = func(r *http.Request, p professionalclient.Party, assignment ids.ID, _ professionalclient.Kind) (ids.ID, error) {
		return h.svc.ManagedProfessionalProperty(r.Context(), ownerSubject(r), p.Account, assignment)
	}
	g.Bind = func(r *http.Request, o professionalclient.Operation, body []byte) ([]byte, error) {
		c, err := professionalclient.Claimed(o, body)
		if err == nil {
			err = h.svc.ProveProfessionalClaims(r.Context(), ownerSubject(r), c)
		}
		return body, err
	}
	r := chi.NewRouter()
	r.Use(observability.HTTPMiddleware("individual-owner-service"), requestcontext.Middleware, httpx.WithLogger(cfg.Logger),
		httpx.Recoverer, httpx.AccessLog, security.Headers(security.HeadersConfig{}))
	r.NotFound(httpx.NotFoundHandler().ServeHTTP)
	r.MethodNotAllowed(httpx.MethodNotAllowedHandler().ServeHTTP)
	r.Route(prefix, func(r chi.Router) {
		r.Use(authenticateGateway(cfg.Verifier), serviceauth.RequireCaller(platform.APIGateway), h.ownerAuth)
		g.Mount(r, true)
		g.Mount(r, false)
	})
	return r
}
