// Package app wires individual-owner-service components for the api and
// worker processes (and for integration tests).
package app

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/authz"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/credentials"
	ohttp "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/integrations/calendarsync"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/integrations/customernotify"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/integrations/esign"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/integrations/financing"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/integrations/insurance"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/integrations/manager"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/integrations/media"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/integrations/notification"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/integrations/oauth"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/integrations/payment"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/integrations/smartaccess"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/integrations/verification"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/telemetry"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/workers"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/auth"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events/jetstream"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/health"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/idempotency"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/jwt"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/outbox"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/passwords"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/sessions"
	"go.opentelemetry.io/otel/metric"
)

// App holds wired components.
type App struct {
	Cfg             *config.Config
	Log             *slog.Logger
	Pool            *pgxpool.Pool
	Service         *usecases.Service
	Idem            *idempotency.Store
	Outbox          *outbox.Store
	Health          *health.Handler
	Router          http.Handler
	JWKS            jwt.JWKS
	metrics         metric.Registration
	consumerMetrics metric.Registration
	consumers       sync.Map
	consumerCancel  context.CancelFunc
	consumerWG      sync.WaitGroup
	ownsPool        bool
}

// Overrides lets tests substitute collaborators.
type Overrides struct {
	Notify       notification.Sender
	Now          func() time.Time
	Passwords    *passwords.Hasher
	ClosureHolds usecases.ClosureHoldChecker
	Verification verification.API
	Media        media.API
	Payment      payment.API
	ESign        esign.API
	CalendarSync calendarsync.API
	Financing    financing.API
	Insurance    insurance.API
	SmartAccess  smartaccess.API
	// Managers is property-manager-service.
	Managers manager.API
	// CustomerNotify asks a recipient's own domain to notify its customer.
	CustomerNotify customernotify.API
}

// Build wires the shared components (database, use cases, HTTP router).
func Build(ctx context.Context, cfg *config.Config, log *slog.Logger, ov Overrides) (*App, error) {
	pool, err := database.Open(ctx, database.Config{URL: cfg.DatabaseURL, ApplicationName: "individual-owner-service", MaxConns: cfg.DBMaxConns})
	if err != nil {
		return nil, fmt.Errorf("database: %w", err)
	}
	a, err := BuildOnPool(cfg, log, ov, pool)
	if err != nil {
		pool.Close()
		return nil, err
	}
	a.ownsPool = true
	return a, nil
}

// BuildOnPool wires Owner use cases against the caller's validated pool.
func BuildOnPool(cfg *config.Config, log *slog.Logger, ov Overrides, pool *pgxpool.Pool) (*App, error) {
	a := &App{Cfg: cfg, Log: log, Pool: pool}
	var err error

	now := ov.Now
	if now == nil {
		now = time.Now
	}
	issuer, err := auth.NewIssuer(auth.IssuerConfig{Issuer: cfg.TokenIssuer, Audience: cfg.TokenAudience, TTL: cfg.AccessTokenTTL, Key: cfg.SigningKey, Now: now})
	if err != nil {
		return nil, err
	}
	keys := jwt.NewStaticKeys().Add(cfg.TokenIssuer, cfg.SigningKey.KID, cfg.SigningKey.PublicKey())
	a.JWKS.Keys = append(a.JWKS.Keys, jwt.PublicJWK(cfg.SigningKey.KID, cfg.SigningKey.PublicKey()))
	for kid, pub := range cfg.RetiredKeys {
		pk, _ := security.ParseEd25519PublicKey(pub)
		keys.Add(cfg.TokenIssuer, kid, pk)
		a.JWKS.Keys = append(a.JWKS.Keys, jwt.PublicJWK(kid, pk))
	}
	// Only this service's own tokens are accepted on owner routes.
	verifier, err := auth.NewVerifier(auth.VerifierConfig{Audience: cfg.TokenAudience, Now: now,
		Issuers: []auth.TrustedIssuer{{Issuer: cfg.TokenIssuer, Domain: platform.DomainIndividualOwner, Keys: keys}}})
	if err != nil {
		return nil, err
	}
	pw := ov.Passwords
	if pw == nil {
		params := cfg.PasswordParams
		if params.MemoryKiB == 0 {
			params = passwords.DefaultParams
		}
		if pw, err = passwords.NewHasher(params, cfg.PasswordWorkers); err != nil {
			return nil, err
		}
	}
	hasher, err := credentials.NewHasher([]byte(cfg.CodePepper.Reveal()))
	if err != nil {
		return nil, err
	}
	sealer, err := credentials.NewSealer(cfg.MFAKeyID, cfg.MFAKey, cfg.MFARetiredKeys)
	if err != nil {
		return nil, err
	}
	notify := ov.Notify
	if notify == nil {
		if notify, err = notification.New(cfg.NotificationServiceURL, cfg.Identity.Signer, cfg.NotificationTimeout); err != nil {
			return nil, err
		}
	}
	a.Outbox = outbox.NewStore(pool, cfg.SubjectPrefix)
	a.Idem = idempotency.NewStore(pool, 30*time.Second, 24*time.Hour)
	engine := authz.New(authz.Config{Rules: authz.AllRules(), StepUpWindow: cfg.StepUpWindow, Now: now,
		Resolver: usecases.PropertyAuthority{Pool: pool, Now: now}})
	verif, med := ov.Verification, ov.Media
	if verif == nil && cfg.VerificationServiceURL != "" {
		c, err := verification.New(cfg.VerificationServiceURL, cfg.Identity.Signer, cfg.DownstreamTimeout)
		if err != nil {
			return nil, err
		}
		verif = c
	}
	if med == nil && cfg.MediaServiceURL != "" {
		c, err := media.New(cfg.MediaServiceURL, cfg.Identity.Signer, cfg.DownstreamTimeout)
		if err != nil {
			return nil, err
		}
		med = c
	}
	managers := ov.Managers
	if managers == nil && cfg.PropertyManagerServiceURL != "" {
		c, err := manager.New(cfg.PropertyManagerServiceURL, cfg.Identity.Signer, cfg.DownstreamTimeout)
		if err != nil {
			return nil, err
		}
		managers = c
	}
	var projects, suppliers *httpx.Client
	if cfg.ArtisanServiceURL != "" {
		suppliers, err = httpx.NewClient(httpx.ClientConfig{BaseURL: cfg.ArtisanServiceURL, Tokens: cfg.Identity.Signer, Audience: string(platform.ArtisanService), Timeout: cfg.DownstreamTimeout})
		if err != nil {
			return nil, err
		}
	}
	if cfg.ProfessionalServiceURL != "" {
		projects, err = httpx.NewClient(httpx.ClientConfig{BaseURL: cfg.ProfessionalServiceURL, Tokens: cfg.Identity.Signer, Audience: string(platform.ProfessionalServicesService), Timeout: cfg.DownstreamTimeout})
		if err != nil {
			return nil, err
		}
	}
	a.Service, err = usecases.New(usecases.Deps{Suppliers: suppliers, Projects: projects,
		Pool: pool, Outbox: a.Outbox, Passwords: pw, Issuer: issuer, Verifier: verifier,
		Sessions: sessions.Config{MaxSessionLifetime: cfg.SessionLifetime, TokenIdleTTL: cfg.RefreshIdleTTL},
		Hasher:   hasher, Sealer: sealer, TOTP: credentials.TOTP{Issuer: cfg.TOTPIssuer}, Notify: notify, OAuth: oauth.NewRegistry(),
		Authz: engine, Policy: cfg.Policy, Logger: log, Now: now, ClosureHolds: ov.ClosureHolds,
		Verification: verif, Media: med, Payment: ov.Payment, ESign: ov.ESign, CalendarSync: ov.CalendarSync, Financing: ov.Financing, Insurance: ov.Insurance, SmartAccess: ov.SmartAccess, CustomerNotify: ov.CustomerNotify, Managers: managers,
	})
	if err != nil {
		return nil, err
	}
	a.Health = health.New(string(platform.IndividualOwnerService), cfg.Environment, 2*time.Second,
		// Payment wallet provisioning is asynchronous and never blocks readiness.
		health.Check{Name: "postgres", Fn: database.Ping(pool)}, health.Check{Name: "owner_schema", Fn: a.schemaReady})
	if cfg.PaymentWalletServiceURL != "" {
		wc, err := payment.NewWalletProvisioner(cfg.PaymentWalletServiceURL, cfg.Identity.Signer, cfg.PaymentLegalEntity, cfg.Policy.Domain.DefaultCurrency)
		if err != nil {
			return nil, err
		}
		a.Service.SetWalletRegistration(wc)
		a.Service.SupplyPayments = wc.Client
		a.Service.SupplyEntity = wc.LegalEntity
	}
	a.Router = ohttp.NewRouter(ohttp.Config{Service: a.Service, Idempotency: a.Idem, Verifier: cfg.Identity.Verifier, Health: a.Health, Logger: log, JWKS: a.JWKS})
	a.metrics, err = telemetry.Register(pool)
	if err != nil {
		return nil, err
	}
	return a, nil
}

// Close waits for background deliveries and releases resources.
func (a *App) Close() {
	if a.Health != nil {
		a.Health.SetShuttingDown()
	}
	if a.consumerCancel != nil {
		a.consumerCancel()
		a.consumerWG.Wait()
	}
	if a.consumerMetrics != nil {
		_ = a.consumerMetrics.Unregister()
	}
	if a.metrics != nil {
		_ = a.metrics.Unregister()
	}
	a.Service.Wait()
	if a.ownsPool {
		a.Pool.Close()
	}
}

// WorkerRunner builds the background runner around an outbox relay.
func (a *App) WorkerRunner(relay *outbox.Worker, owner string) *workers.Runner {
	return workers.New(workers.Config{Owner: owner, DispatchInterval: a.Cfg.DispatchPollInterval, ClosureInterval: a.Cfg.ClosureInterval,
		SessionRetention: a.Cfg.SessionRetention, DomainInterval: a.Cfg.WorkerInterval, ImportLease: a.Cfg.ImportLease}, a.Service, relay, a.Outbox, a.Idem, a.Log)
}

// Worker builds the background runner and its NATS connection.
func (a *App) Worker(ctx context.Context) (*workers.Runner, *jetstream.Conn, error) {
	conn, err := jetstream.Connect(jetstream.Config{URL: a.Cfg.NATSURL, Name: "individual-owner-service-worker", Logger: a.Log})
	if err != nil {
		return nil, nil, err
	}
	if a.Cfg.EnsureStream {
		if err := conn.EnsureStream(ctx, jetstream.StreamConfig{
			Name:     jetstream.StreamName(a.Cfg.SubjectPrefix, "owner"),
			Subjects: usecases.StreamSubjects(a.Cfg.SubjectPrefix),
		}); err != nil {
			conn.Close()
			return nil, nil, fmt.Errorf("ensure stream: %w", err)
		}
	}
	host, _ := os.Hostname()
	owner := fmt.Sprintf("%s-%s", host, ids.New().String()[24:])
	relay, err := outbox.NewWorker(a.Outbox, conn, outbox.WorkerConfig{Owner: owner, PollInterval: a.Cfg.OutboxPollInterval, Logger: a.Log})
	if err != nil {
		conn.Close()
		return nil, nil, err
	}
	a.Health = health.New(string(platform.IndividualOwnerService), a.Cfg.Environment, 2*time.Second,
		health.Check{Name: "postgres", Fn: database.Ping(a.Pool)}, health.Check{Name: "nats", Fn: conn.Ready},
		health.Check{Name: "owner_schema", Fn: a.schemaReady},
		health.Check{Name: "outbox_stream", Fn: func(ctx context.Context) error {
			_, err := conn.JetStream().Stream(ctx, jetstream.StreamName(a.Cfg.SubjectPrefix, "owner"))
			return err
		}},
		health.Check{Name: "consumers", Fn: func(ctx context.Context) error { return a.consumerReady(ctx, conn) }},
		health.Check{Name: "worker_context", Fn: func(context.Context) error { return ctx.Err() }})
	a.StartConsumers(ctx, conn)
	if err := a.registerConsumerMetrics(conn); err != nil {
		conn.Close()
		return nil, nil, err
	}
	return a.WorkerRunner(relay, owner), conn, nil
}

// StartConsumers starts the §10.1 durable consumers. A producer stream that
// does not exist yet (producer not deployed) is retried in the background
// instead of failing the worker; duplicates and redeliveries are absorbed by
// processed_events inside each handler's transaction.
func (a *App) StartConsumers(ctx context.Context, conn *jetstream.Conn) {
	ctx, a.consumerCancel = context.WithCancel(ctx)
	for _, c := range a.Service.Consumers(a.Cfg.SubjectPrefix) {
		a.consumerWG.Add(1)
		go func(c usecases.ConsumerSpec) {
			defer a.consumerWG.Done()
			defer a.consumers.Store(c.Name, false)
			for {
				cons, err := conn.Consume(ctx, jetstream.ConsumerConfig{Stream: jetstream.StreamName(a.Cfg.SubjectPrefix, c.Stream), Durable: c.Name,
					FilterSubjects: c.Filters, MaxDeliver: 20, Backoff: []time.Duration{time.Second, 5 * time.Second, 30 * time.Second}, OnFailure: a.Service.RetainEventFailure},
					func(ctx context.Context, d events.Delivery) error { return c.Handle(ctx, d.Envelope) })
				if err == nil {
					a.consumers.Store(c.Name, true)
					a.Log.Info("event consumer started", "consumer", c.Name)
					<-ctx.Done()
					cons.Stop()
					return
				}
				a.Log.Warn("event consumer not started; retrying", "consumer", c.Name, "error", err.Error())
				select {
				case <-ctx.Done():
					return
				case <-time.After(30 * time.Second):
				}
			}
		}(c)
	}
}
