// Package app composes property-manager-service from its bounded contexts.
// Routes are mounted from the api registry, so every served route is the
// documented route.
package app

import (
	"context"
	"errors"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/admincases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/api"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/appointments"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/catalogue"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/commands"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/communication"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/delegation"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/fees"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/fieldwork"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/firms"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/identity"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/notify"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/observability"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/providers"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/reports"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/trust"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/verification"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/workers"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/workspace"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events/jetstream"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/oversight"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// InternalCallers may call /internal/v1 routes.
var InternalCallers = []platform.Service{platform.BusinessOperationsService, platform.AdminService, platform.IndividualOwnerService, platform.MarketplaceService}

// Deps are the service's external dependencies.
type Deps struct {
	Identity identity.Deps
	// Verification is the verification-service client (nil: not configured).
	Verification verification.Client
	// Firms configures staff invitations (StepUp and Mailer are wired from
	// identity when left empty).
	Firms firms.Deps
	// Payment is payment-service for manager earnings (nil: unavailable).
	Payment fees.Payment
	// FeeVerification attests earnings wallets (default: the verification
	// client wrapped).
	FeeVerification fees.Verification
	// Revenue reads verified revenue for percentage fees (default: the
	// owner service).
	Revenue fees.Revenue
	// Admin is admin-service, where PM raises review cases (nil: they stay
	// pending).
	Admin admincases.Doer
	// Artisans and Professionals are the provider directories (nil: search
	// is unavailable).
	Artisans, Professionals providers.Doer
}

// Service is the composed set of modules.
type Service struct {
	Identity      *identity.Module
	Firms         *firms.Module
	Verification  *verification.Module
	Catalogue     *catalogue.Module
	Appointments  *appointments.Module
	Commands      *commands.Module
	Fieldwork     *fieldwork.Module
	Reports       *reports.Module
	Fees          *fees.Module
	Workspace     *workspace.Module
	Retention     *workers.Retention
	Communication *communication.Module
	Notify        *notify.Module
	Trust         *trust.Module
	Delegation    *delegation.Module
	AdminCases    *admincases.Module
	Providers     *providers.Module
}

// Compose builds every module over rt (rt may be nil for documentation).
func Compose(rt *domainkit.Runtime, deps Deps) *Service {
	if deps.Identity.StaffInvitation == nil {
		deps.Identity.StaffInvitation = func(ctx context.Context, q identity.Querier, email, token string) (bool, error) {
			return firms.ValidInvitation(ctx, q, email, token)
		}
	}
	id := identity.New(rt, deps.Identity)
	if deps.Firms.StepUp == nil {
		deps.Firms.StepUp = id.StepUp
	}
	if deps.Firms.Mailer == nil {
		deps.Firms.Mailer = deps.Identity.Mailer
	}
	fm := fees.New(rt, deps.Payment)
	switch {
	case deps.FeeVerification != nil:
		fm.SetVerification(deps.FeeVerification)
	case deps.Verification != nil:
		fm.SetVerification(fees.HTTPVerification{C: deps.Verification})
	}
	switch {
	case deps.Revenue != nil:
		fm.SetRevenue(deps.Revenue)
	case rt != nil && rt.Owner != nil:
		fm.SetRevenue(fees.OwnerRevenue(rt))
	}
	return &Service{Identity: id, Firms: firms.New(rt, deps.Firms), Verification: verification.New(rt, deps.Verification), Catalogue: catalogue.New(rt), Appointments: appointments.New(rt), Delegation: delegation.New(rt), Commands: commands.New(rt, id.StepUp).WithSupply(deps.Artisans), Fieldwork: fieldwork.New(rt), Reports: reports.New(rt), Fees: fm, Workspace: workspace.New(rt, id.StepUp), Retention: workers.NewRetention(rt), Communication: communication.New(rt), Notify: notify.New(rt, deps.Identity.Mailer), Trust: trust.New(rt), AdminCases: admincases.New(rt, deps.Admin),
		Providers: providers.New(rt, deps.Artisans, deps.Professionals, nil).WithStepUp(id.StepUp)}
}

// Routes is the full route registry.
func (s *Service) Routes() []api.Route {
	return concat(s.Identity.Routes(), s.Firms.Routes(), s.Verification.Routes(), s.Catalogue.Routes(), s.Appointments.Routes(), s.Delegation.Routes(), s.Commands.Routes(), s.Fieldwork.Routes(), s.Reports.Routes(), s.Fees.Routes(), s.Workspace.Routes(), s.Communication.Routes(), s.Notify.Routes(), s.Trust.Routes(), s.Providers.Routes(), s.Providers.ClientRoutes())
}

// Events is the full produced-event catalogue.
func (s *Service) Events() []api.Event {
	return concat(s.Identity.Events(), s.Firms.Events(), s.Verification.Events(), s.Catalogue.Events(), s.Appointments.Events(), s.Delegation.Events(), s.Commands.Events(), s.Fieldwork.Events(), s.Reports.Events(), s.Fees.Events(), s.Workspace.Events(), s.Communication.Events(), s.Trust.Events())
}

func concat[T any](parts ...[]T) []T {
	var out []T
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

// New composes the service from configuration (NOTIFICATION_SERVICE_URL,
// VERIFICATION_SERVICE_URL, PAYMENT_SERVICE_URL, PAYMENT_LEGAL_ENTITY,
// ARTISAN_SERVICE_URL, PROFESSIONAL_SERVICES_SERVICE_URL,
// PM_INVITATION_ACCEPT_URL).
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
		deps.Firms.InvitationURL = l.String("PM_INVITATION_ACCEPT_URL", "")
		if url := l.String("ADMIN_SERVICE_URL", ""); url != "" {
			if c, err := httpx.NewClient(httpx.ClientConfig{BaseURL: url, Audience: string(platform.AdminService), Tokens: rt.Cfg.Identity.Signer, Timeout: 8 * time.Second, MaxAttempts: 3}); err == nil {
				deps.Admin = c
			} else {
				rt.Log.Error("admin client", "error", err)
			}
		}
		for _, d := range []struct {
			env, audience string
			dst           *providers.Doer
		}{{"ARTISAN_SERVICE_URL", string(platform.ArtisanService), &deps.Artisans}, {"PROFESSIONAL_SERVICES_SERVICE_URL", string(platform.ProfessionalServicesService), &deps.Professionals}} {
			if url := l.String(d.env, ""); url != "" {
				if c, err := httpx.NewClient(httpx.ClientConfig{BaseURL: url, Audience: d.audience, Tokens: rt.Cfg.Identity.Signer, Timeout: 8 * time.Second, MaxAttempts: 3}); err == nil {
					*d.dst = c
				} else {
					rt.Log.Error("provider directory client", "error", err)
				}
			}
		}
		if url := l.String("PAYMENT_SERVICE_URL", ""); url != "" {
			if p, err := fees.NewHTTPPayment(url, rt.Cfg.Identity.Signer, l.String("PAYMENT_LEGAL_ENTITY", "cosmicforge-ng")); err == nil {
				deps.Payment = p
			} else {
				rt.Log.Error("payment client", "error", err)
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
	rt.EnableRecovery(identity.Recovered)
	rt.EnableAccountLinks("step_up_at", "EXISTS(SELECT FROM account_profiles p WHERE p.account_id=a.id AND p.email_verified_at IS NOT NULL)")
	s := Compose(rt, deps)
	if rt != nil && rt.Pool != nil {
		// Operational gauges (S26-02); a no-op without an OTLP exporter.
		if _, err := observability.Register(rt.Pool); err != nil && rt.Log != nil {
			rt.Log.Warn("operational metrics not registered", "error", err)
		}
	}
	routes := s.Routes()
	return domainkit.App{
		Oversight: []oversight.Source{{Pool: rt.Pool, Views: views}},
		Public:    func(r chi.Router) { api.Mount(r, routes, api.Public) },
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
			return errors.Join(s.Delegation.Sweep(ctx), s.Identity.Sweep(ctx), s.Firms.Sweep(ctx), s.Verification.Sweep(ctx), s.Catalogue.Sweep(ctx), s.Appointments.Sweep(ctx), s.Commands.Sweep(ctx), s.Fees.Sweep(ctx), s.Notify.Sweep(ctx), s.AdminCases.Sweep(ctx), s.Reports.Sweep(ctx), s.Workspace.Sweep(ctx), s.Retention.Sweep(ctx))
		},
		SweepEvery: sweepEvery(rt),
	}
}

// sweepEvery is the worker sweep interval (PM_SWEEP_INTERVAL, default one
// minute): expiries, readbacks, billing and collection.
func sweepEvery(rt *domainkit.Runtime) time.Duration {
	if l := rt.Cfg.Loader; l != nil {
		if d := l.Duration("PM_SWEEP_INTERVAL", time.Minute); d > 0 {
			return d
		}
	}
	return time.Minute
}
