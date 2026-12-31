package business

import (
	"context"
	"net/http"
	"path"
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/app"
	businessauth "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/auth"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	"github.com/go-chi/chi/v5"
)

// API keeps network authentication separate from the two in-process entry
// points. The parent resolves the operation and live identity mapping first.
type API struct {
	router        http.Handler
	professionals func(prefix string) http.Handler
	accounts      *businessauth.Service
	invitations   func(ctx context.Context, token, client string, who businessauth.Person) (map[string]any, error)
	may           func(ctx context.Context, account, session, organisation ids.ID, capability string, property ids.ID) error
	bills         app.Bills
}

// May asks the company's own rules whether a member, whose session the
// parent proved, may do something at one of its properties.
func (a *API) May(ctx context.Context, account, session, organisation ids.ID, capability string, property ids.ID) error {
	return a.may(ctx, account, session, organisation, capability, property)
}

// Professionals serves the company's work with Professional Services.
func (a *API) Professionals(prefix string) http.Handler { return a.professionals(prefix) }

// CanonicalProfessionals serves the same work for a person whom the parent
// authenticated in this company's workspace.
func (a *API) CanonicalProfessionals(prefix string) func(w http.ResponseWriter, r *http.Request, account, session, organisation ids.ID) {
	h := a.Professionals(prefix)
	return func(w http.ResponseWriter, r *http.Request, account, session, organisation ids.ID) {
		ctx, ok := businessauth.BindGateway(r, account, session, organisation)
		if !ok || !validTarget(r, prefix+"/") {
			httpx.WriteError(w, r, apperrors.AuthenticationRequired())
			return
		}
		h.ServeHTTP(w, r.WithContext(ctx))
	}
}

func (a *API) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	a.router.ServeHTTP(w, r)
}

// ServeCanonical accepts only an already authenticated gateway request and
// Business identifiers resolved from the verified workspace and origin link.
func (a *API) ServeCanonical(w http.ResponseWriter, r *http.Request, accountID, sessionID, legacyOrganisationID ids.ID) {
	const prefix = "/api/v1/business/"
	p := strings.TrimPrefix(r.URL.Path, prefix)
	family, _, _ := strings.Cut(p, "/")
	switch family {
	case "auth", "account", "sessions", "memberships", "devices", "partner":
		httpx.NotFoundHandler().ServeHTTP(w, r)
		return
	}
	if p == "staff/invitations/accept" || !validTarget(r, prefix) {
		httpx.NotFoundHandler().ServeHTTP(w, r)
		return
	}
	ctx, ok := businessauth.BindGateway(r, accountID, sessionID, legacyOrganisationID)
	a.dispatch(w, r, ctx, ok)
}

// ServeInternal is for an approved canonical operation whose original
// Business receiver was selected by the parent. Existing caller restrictions
// and per-operation checks still apply to the unmodified signed service actor.
func (a *API) ServeInternal(w http.ResponseWriter, r *http.Request) {
	if !validTarget(r, "/internal/v1/business-supply/") {
		httpx.NotFoundHandler().ServeHTTP(w, r)
		return
	}
	ctx, ok := businessauth.BindInternal(r)
	a.dispatch(w, r, ctx, ok)
}

func validTarget(r *http.Request, prefix string) bool {
	p := r.URL.Path
	return strings.HasPrefix(p, prefix) && path.Clean(p) == p && r.URL.EscapedPath() == p && !strings.Contains(p, "\\")
}

func (a *API) dispatch(w http.ResponseWriter, r *http.Request, ctx context.Context, ok bool) {
	if !ok {
		httpx.WriteError(w, r, apperrors.AuthenticationRequired())
		return
	}
	req := r.Clone(context.WithValue(ctx, chi.RouteCtxKey, chi.NewRouteContext()))
	req.Header.Del(serviceauth.HeaderServiceAuthorization)
	req.Header.Del(serviceauth.HeaderAuthorization)
	a.router.ServeHTTP(w, req)
}
