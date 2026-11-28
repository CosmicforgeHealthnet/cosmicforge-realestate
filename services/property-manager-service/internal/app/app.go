// Package app composes property-manager-service from its bounded contexts.
// Routes are mounted from the api registry, so every served route is the
// documented route.
package app

import (
	"context"
	"errors"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/api"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/delegation"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/identity"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/verification"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events/jetstream"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// InternalCallers may call /internal/v1 routes.
var InternalCallers = []platform.Service{platform.BusinessOperationsService, platform.AdminService}

// Deps are the service's external dependencies.
type Deps struct {
	Identity identity.Deps
	// Verification is the verification-service client (nil: not configured).
	Verification verification.Client
}

// Service is the composed set of modules.
type Service struct {
	Identity     *identity.Module
	Verification *verification.Module
	Delegation   *delegation.Module
}

// Compose builds every module over rt (rt may be nil for documentation).
func Compose(rt *domainkit.Runtime, deps Deps) *Service {
	return &Service{Identity: identity.New(rt, deps.Identity), Verification: verification.New(rt, deps.Verification), Delegation: delegation.New(rt)}
}

// Routes is the full route registry.
func (s *Service) Routes() []api.Route {
	return concat(s.Identity.Routes(), s.Verification.Routes(), s.Delegation.Routes())
}

// Events is the full produced-event catalogue.
func (s *Service) Events() []api.Event {
	return concat(s.Identity.Events(), s.Verification.Events(), s.Delegation.Events())
}

func concat[T any](parts ...[]T) []T {
	var out []T
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

// New composes the service from configuration (NOTIFICATION_SERVICE_URL,
// VERIFICATION_SERVICE_URL).
func New(rt *domainkit.Runtime) domainkit.App {
	var deps Deps
	if l := rt.Cfg.Loader; l != nil && rt.Cfg.Identity != nil && rt.Cfg.Identity.Signer != nil {
		if url := l.String("NOTIFICATION_SERVICE_URL", ""); url != "" {
			if m, err := identity.NewNotificationMailer(url, rt.Cfg.Identity.Signer); err == nil {
				deps.Identity.Mailer = m
			} else {
				rt.Log.Error("notification client", "error", err)
			}
		}
		if url := l.String("VERIFICATION_SERVICE_URL", ""); url != "" {
			c, err := httpx.NewClient(httpx.ClientConfig{BaseURL: url, Audience: string(platform.VerificationService), Tokens: rt.Cfg.Identity.Signer, Timeout: 8 * time.Second, MaxAttempts: 3})
			if err == nil {
				deps.Verification = c
			} else {
				rt.Log.Error("verification client", "error", err)
			}
		}
	}
	return NewWith(rt, deps)
}

// NewWith composes the service with explicit dependencies (tests).
func NewWith(rt *domainkit.Runtime, deps Deps) domainkit.App {
	s := Compose(rt, deps)
	routes := s.Routes()
	return domainkit.App{
		Public: func(r chi.Router) { api.Mount(r, routes, api.Public) },
		Actor: func(r chi.Router) {
			r.Use(s.Identity.Authenticate, domainkit.RequireRole(identity.Role))
			api.Mount(r, routes, api.Actor)
		},
		InternalCallers: InternalCallers,
		Internal:        func(r chi.Router) { api.Mount(r, routes, api.Internal) },
		Consumers: func(ctx context.Context, conn *jetstream.Conn) error {
			s.Delegation.Consumers(ctx, conn)
			return nil
		},
		Sweep: func(ctx context.Context) error {
			return errors.Join(s.Delegation.Sweep(ctx), s.Identity.Sweep(ctx), s.Verification.Sweep(ctx))
		},
		SweepEvery: time.Minute,
	}
}
