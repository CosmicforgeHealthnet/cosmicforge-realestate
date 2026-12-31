// Package business hosts the existing corporate legal context inside
// Property Operations. It neither owns a listener nor opens a second pool.
package business

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/app"
	origin "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/config"
	businessEvents "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/workers"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/professionalclient"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events/jetstream"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/outbox"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Schema is the only allowed startup search path on the parent-owned pool.
const Schema = origin.Schema

// NewAPI expects a Business-only loader with the original service trust
// registry and account keys. Never fall back to another origin's signer.
func NewAPI(ctx context.Context, pool *pgxpool.Pool, loader *config.Loader, log *slog.Logger) (*API, error) {
	cfg, err := origin.Load(loader, false)
	if err != nil {
		return nil, err
	}
	a, err := app.Bind(ctx, pool, cfg)
	if err != nil {
		return nil, err
	}
	if err = a.EnableIdentity(loader); err != nil {
		return nil, err
	}
	if err = loader.Err(); err != nil {
		return nil, err
	}
	if log != nil {
		log.Info("Business API bound", "origin", platform.BusinessOperationsService, "schema", Schema)
	}
	return &API{router: a.Router, professionals: a.Professionals, accounts: a.Accounts, invitations: a.Invitations, may: a.May, bills: a.Bills}, nil
}

// Worker is single-use. Only the Property Operations worker calls Run after
// fencing former Business leases. Creating it starts no subscriptions.
type Worker struct {
	pool    *pgxpool.Pool
	loader  *config.Loader
	cfg     *origin.Config
	log     *slog.Logger
	started atomic.Bool
	broker  atomic.Pointer[jetstream.Conn]
}

// FinishProfessionalPayments completes payments whose payer closed the app.
// It is one run of the worker.
func (w *Worker) FinishProfessionalPayments(ctx context.Context) error {
	g, err := w.professionals()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	return g.Finish(ctx)
}

func (w *Worker) professionals() (g professionalclient.Gateway, err error) {
	service, payment := w.loader.String("PROFESSIONAL_SERVICES_SERVICE_URL", ""), w.loader.String("PAYMENT_SERVICE_URL", "")
	if service == "" || payment == "" {
		return g, w.loader.Err()
	}
	identity, err := serviceauth.LoadIdentity(w.loader, platform.BusinessOperationsService)
	if err != nil {
		return g, err
	}
	g.Now = time.Now
	g.Professionals, err = httpx.NewClient(httpx.ClientConfig{BaseURL: service, Tokens: identity.Signer, Audience: string(platform.ProfessionalServicesService), Timeout: 8 * time.Second})
	if err == nil {
		g.Payment, err = httpx.NewClient(httpx.ClientConfig{BaseURL: payment, Tokens: identity.Signer, Audience: string(platform.PaymentService), Timeout: 8 * time.Second})
	}
	return g, err
}

func NewWorker(ctx context.Context, pool *pgxpool.Pool, loader *config.Loader, log *slog.Logger) (*Worker, error) {
	cfg, err := origin.Load(loader, true)
	if err != nil {
		return nil, err
	}
	if err = origin.ValidatePool(ctx, pool); err != nil {
		return nil, err
	}
	if log == nil {
		return nil, errors.New("business worker logger required")
	}
	return &Worker{pool: pool, loader: loader, cfg: cfg, log: log}, nil
}

// Run keeps the original durable names, subject namespace and producer.
// Failure of one loop cancels the other two before consumers and transport close.
func (w *Worker) Run(ctx context.Context) error {
	if !w.started.CompareAndSwap(false, true) {
		return errors.New("business origin worker already started")
	}
	if err := origin.ValidatePool(ctx, w.pool); err != nil {
		return err
	}
	cfg := w.cfg
	conn, err := jetstream.Connect(jetstream.Config{URL: cfg.NATSURL, Name: string(platform.BusinessOperationsService) + "-worker", Logger: w.log, CredsFile: cfg.NATSCredsFile, Token: cfg.NATSToken})
	if err != nil {
		return fmt.Errorf("business broker: %w", err)
	}
	defer conn.Close()
	if err = conn.EnsureStream(ctx, businessEvents.StreamConfig(cfg.SubjectPrefix)); err != nil {
		return fmt.Errorf("business stream: %w", err)
	}
	relay, err := outbox.NewWorker(outbox.NewStore(w.pool, cfg.SubjectPrefix), conn, outbox.WorkerConfig{Owner: "po-business-" + ids.New().String(), PollInterval: cfg.OutboxPollInterval, Logger: w.log})
	if err != nil {
		return err
	}
	child, cancel := context.WithCancel(ctx)
	defer cancel()
	jobs, err := workers.Start(child, w.pool, conn, cfg.SubjectPrefix, w.loader, w.log)
	if err != nil {
		return fmt.Errorf("business consumers: %w", err)
	}
	defer jobs.Stop()
	w.broker.Store(conn)
	defer w.broker.Store(nil)
	return supervise(child, cancel, jobs.Run, jobs.RunWebhooks, relay.Run)
}

func supervise(ctx context.Context, cancel context.CancelFunc, loops ...func(context.Context) error) error {
	done := make(chan error, len(loops))
	for _, loop := range loops {
		go func() { done <- loop(ctx) }()
	}
	first := <-done
	stopping := ctx.Err() != nil
	cancel()
	if !stopping && (first == nil || errors.Is(first, context.Canceled)) {
		first = errors.New("business worker stopped unexpectedly")
	} else if stopping && errors.Is(first, context.Canceled) {
		first = nil
	}
	for i := 1; i < len(loops); i++ {
		if err := <-done; first == nil && !errors.Is(err, context.Canceled) {
			first = err
		}
	}
	return first
}

func (w *Worker) Ready(ctx context.Context) error {
	conn := w.broker.Load()
	if conn == nil {
		return errors.New("business worker has not established its broker connection")
	}
	if err := conn.Ready(ctx); err != nil {
		return err
	}
	_, err := conn.JetStream().Stream(ctx, businessEvents.StreamConfig(w.cfg.SubjectPrefix).Name)
	return err
}
