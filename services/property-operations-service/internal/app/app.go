// Package app composes the canonical Property Operations service.
package app

import (
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/authority"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/auth"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/oversight"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/sessions"
)

const Prefix = "/api/v1/property-operations"

type API struct {
	store           *authority.Store
	issuer          *auth.Issuer
	originTokens    *auth.Verifier
	sessions        *sessions.Manager
	sessionLifetime time.Duration
}

func Build(rt *domainkit.Runtime) domainkit.App {
	return newAPI(rt, nil).app(rt)
}

func newAPI(rt *domainkit.Runtime, originTokens *auth.Verifier) API {
	if rt.Accounts == nil {
		return API{}
	}
	// The narrower generic registration and login do not meet the Owner MFA
	// and recovery contract. The canonical routes use live session authority.
	rt.Accounts.ExternalRoutes, rt.Accounts.NoAdministration = true, true
	issuer, err := auth.NewIssuer(auth.IssuerConfig{Issuer: string(platform.PropertyOperationsService), Key: rt.Cfg.TokenKey, TTL: rt.Cfg.AccessTTL, Now: rt.Now})
	if err != nil {
		// Runtime construction validates the same issuer, keys and lifetime.
		panic(err)
	}
	store := authority.New(rt.Pool)
	lifetime := originSessionLifetime(rt.Cfg.SessionTTL)
	return API{store: store, issuer: issuer, originTokens: originTokens, sessionLifetime: lifetime,
		sessions: sessions.NewManager(store, sessions.Config{MaxSessionLifetime: lifetime, Now: rt.Now})}
}

func (s API) app(rt *domainkit.Runtime) domainkit.App {
	if s.store == nil {
		return domainkit.App{}
	}
	return domainkit.App{Oversight: []oversight.Source{{Pool: rt.Pool, Views: canonicalViews}}, Measures: canonicalMeasures, Raw: func(r chi.Router) {
		r.Route(Prefix, func(r chi.Router) {
			r.Use(serviceauth.Authenticate(rt.Cfg.Identity.Verifier, serviceauth.HeaderServiceAuthorization), serviceauth.RequireCaller(platform.APIGateway), httpx.MaxBody(domainkit.MaxBody))
			r.Post("/auth/exchange", s.exchange)
			r.Post("/auth/link", s.linkOrigin)
			r.Post("/auth/refresh", s.refresh)
			r.Post("/auth/logout", s.logout)
			r.Get("/account", s.account)
			r.Get("/workspaces", s.workspaces)
			r.Post("/workspaces/{id}/switch", s.switchWorkspace)
			r.Get("/workspaces/{id}/properties", s.properties)
			r.Get("/properties/{id}", s.property)
		})
	}}
}

func (s API) actor(w http.ResponseWriter, r *http.Request) (authority.Session, ids.ID, bool) {
	p, ok := serviceauth.PrincipalFrom(r.Context())
	if !ok || p.Delegation.ActorDomain != platform.DomainPropertyOperations ||
		p.Delegation.ActorID.ValidateV7() != nil || p.Delegation.ActorSessionID.ValidateV7() != nil {
		domainkit.Fail(w, r, apperrors.AuthenticationRequired())
		return authority.Session{}, ids.ID{}, false
	}
	session := authority.Session{AccountID: p.Delegation.ActorID, SessionID: p.Delegation.ActorSessionID}
	if err := s.store.SessionActive(r.Context(), session); err != nil {
		if errors.Is(err, authority.ErrUnavailable) {
			err = apperrors.AuthenticationRequired()
		}
		domainkit.Fail(w, r, err)
		return authority.Session{}, ids.ID{}, false
	}
	return session, p.Delegation.OrganizationID, true
}

func (s API) workspaces(w http.ResponseWriter, r *http.Request) {
	session, _, ok := s.actor(w, r)
	if !ok {
		return
	}
	var after ids.ID
	if raw := r.URL.Query().Get("after"); raw != "" {
		id, err := ids.ParseV7(raw)
		if err != nil {
			domainkit.Fail(w, r, apperrors.InvalidRequest("Use the next cursor from the workspace list."))
			return
		}
		after = id
	}
	rows, err := s.store.Workspaces(r.Context(), session, after)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	view := struct {
		Items      []authority.Workspace `json:"items"`
		NextCursor string                `json:"next_cursor,omitempty"`
	}{Items: append([]authority.Workspace{}, rows...)}
	if len(view.Items) > 50 {
		view.Items = view.Items[:50]
		view.NextCursor = view.Items[49].ID.String()
	}
	domainkit.Data(w, http.StatusOK, view)
}

func (s API) switchWorkspace(w http.ResponseWriter, r *http.Request) {
	session, _, ok := s.actor(w, r)
	if !ok {
		return
	}
	id, err := ids.ParseV7(chi.URLParam(r, "id"))
	if err != nil {
		domainkit.Fail(w, r, apperrors.InvalidRequest("A workspace UUID is required."))
		return
	}
	workspace, err := s.store.Workspace(r.Context(), session, id)
	if err != nil {
		s.inaccessible(w, r, err)
		return
	}
	token, claims, err := s.issuer.Issue(auth.IssueRequest{Subject: session.AccountID, SessionID: session.SessionID, OrganizationID: workspace.ID})
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	domainkit.Data(w, http.StatusOK, struct {
		Workspace       authority.Workspace `json:"workspace"`
		AccessToken     string              `json:"access_token"`
		AccessExpiresAt time.Time           `json:"access_token_expires_at"`
		SessionID       ids.ID              `json:"session_id"`
	}{workspace, token, claims.ExpiresAt.Time(), session.SessionID})
}

func (s API) property(w http.ResponseWriter, r *http.Request) {
	session, workspace, ok := s.actor(w, r)
	if !ok {
		return
	}
	if workspace.IsZero() {
		domainkit.Fail(w, r, apperrors.PermissionDenied("Select a workspace to read its properties."))
		return
	}
	id, err := ids.ParseV7(chi.URLParam(r, "id"))
	if err != nil {
		domainkit.Fail(w, r, apperrors.InvalidRequest("A property UUID is required."))
		return
	}
	item, err := s.store.Property(r.Context(), session, workspace, id)
	if err != nil {
		s.inaccessible(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, item)
}

func (s API) inaccessible(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, authority.ErrUnavailable) {
		err = apperrors.NotFound("RESOURCE_NOT_FOUND", "No accessible resource matched the request.")
	}
	domainkit.Fail(w, r, err)
}

func (s API) account(w http.ResponseWriter, r *http.Request) {
	session, _, ok := s.actor(w, r)
	if !ok {
		return
	}
	view, err := s.store.Account(r.Context(), session)
	if errors.Is(err, authority.ErrUnavailable) {
		err = apperrors.AuthenticationRequired()
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	domainkit.Data(w, http.StatusOK, view)
}
