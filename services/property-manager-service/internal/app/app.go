// Package app composes property-manager-service from its bounded contexts.
// Routes are mounted from the api registry, so every served route is the
// documented route.
package app

import (
	"context"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/api"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/delegation"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/identity"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events/jetstream"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// InternalCallers may call /internal/v1 routes.
var InternalCallers = []platform.Service{platform.BusinessOperationsService, platform.AdminService}

// Service is the composed set of modules.
type Service struct {
	Identity   *identity.Module
	Delegation *delegation.Module
}

// Compose builds every module over rt (rt may be nil for documentation).
func Compose(rt *domainkit.Runtime) *Service {
	return &Service{Identity: identity.New(rt), Delegation: delegation.New(rt)}
}

// Routes is the full route registry.
func (s *Service) Routes() []api.Route {
	return append(s.Identity.Routes(), s.Delegation.Routes()...)
}

// Events is the full produced-event catalogue.
func (s *Service) Events() []api.Event {
	return append(s.Identity.Events(), s.Delegation.Events()...)
}

// New composes the property-manager service for the shared runtime.
func New(rt *domainkit.Runtime) domainkit.App {
	if rt.Accounts != nil {
		rt.Accounts.DefaultRoles = []string{delegation.Role}
	}
	s := Compose(rt)
	routes := s.Routes()
	return domainkit.App{
		Public: func(r chi.Router) { api.Mount(r, routes, api.Public) },
		Actor: func(r chi.Router) {
			r.Use(domainkit.RequireRole(delegation.Role))
			api.Mount(r, routes, api.Actor)
		},
		InternalCallers: InternalCallers,
		Internal:        func(r chi.Router) { api.Mount(r, routes, api.Internal) },
		Consumers: func(ctx context.Context, conn *jetstream.Conn) error {
			s.Delegation.Consumers(ctx, conn)
			return nil
		},
		Sweep:      s.Delegation.Sweep,
		SweepEvery: time.Minute,
	}
}
