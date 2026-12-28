// Package owner hosts the individual legal context in Property Operations.
package owner

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"sync/atomic"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/app"
	origin "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/config"
	ownerHTTP "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events/jetstream"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Schema is the only permitted startup search path for Owner.
const Schema = "po_owner"

type Origin struct {
	app    *app.App
	broker atomic.Pointer[jetstream.Conn]
}

func NewAPI(ctx context.Context, pool *pgxpool.Pool, loader *config.Loader, log *slog.Logger) (*Origin, error) {
	return bind(ctx, pool, loader, log, origin.ModeAPI)
}

func NewWorker(ctx context.Context, pool *pgxpool.Pool, loader *config.Loader, log *slog.Logger) (*Origin, error) {
	return bind(ctx, pool, loader, log, origin.ModeWorker)
}

func bind(ctx context.Context, pool *pgxpool.Pool, loader *config.Loader, log *slog.Logger, mode origin.Mode) (*Origin, error) {
	if pool == nil || loader == nil || log == nil {
		return nil, fmt.Errorf("owner pool, loader and logger are required")
	}
	var databaseName, schema, searchPath string
	if err := pool.QueryRow(ctx, "SELECT current_database(), current_schema(), current_setting('search_path')").Scan(&databaseName, &schema, &searchPath); err != nil {
		return nil, fmt.Errorf("validate Owner pool: %w", err)
	}
	if databaseName != string(platform.PropertyOperationsDatabase) || schema != Schema || searchPath != Schema {
		return nil, fmt.Errorf("owner requires the Property Operations database with search_path %s", Schema)
	}
	cfg, err := origin.Load(loader, mode)
	if err != nil {
		return nil, err
	}
	a, err := app.BuildOnPool(cfg, log, app.Overrides{}, pool)
	if err != nil {
		return nil, err
	}
	return &Origin{app: a}, nil
}

func (o *Origin) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	o.app.Router.ServeHTTP(w, r)
}

// Professionals serves the owner's work with Professional Services.
func (o *Origin) Professionals(prefix string) http.Handler {
	return ownerHTTP.NewProfessionalRouter(ownerHTTP.Config{Service: o.app.Service, Verifier: o.app.Cfg.Identity.Verifier, Logger: o.app.Log}, prefix)
}

// CanonicalProfessionals serves the same work for a person whom the parent
// authenticated in their personal workspace.
func (o *Origin) CanonicalProfessionals(prefix string) func(w http.ResponseWriter, r *http.Request, account, session, organization ids.ID) {
	h := o.Professionals(prefix)
	return func(w http.ResponseWriter, r *http.Request, account, session, _ ids.ID) {
		h.ServeHTTP(w, r.WithContext(ownerHTTP.WithCanonicalSession(r.Context(), account, session)))
	}
}

// FinishProfessionalPayments is one run of the worker.
func (o *Origin) FinishProfessionalPayments(ctx context.Context) error {
	return o.app.Service.FinishProfessionalPayments(ctx)
}

func (o *Origin) Run(ctx context.Context) error {
	runner, conn, err := o.app.Worker(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	o.broker.Store(conn)
	defer o.broker.Store(nil)
	runner.Run(ctx)
	return ctx.Err()
}

func (o *Origin) Close() { o.app.Close() }

// ServeCanonical is called after the parent verifies the selected canonical
// workspace, property grant and source binding.
func (o *Origin) ServeCanonical(w http.ResponseWriter, r *http.Request, account, session, _ ids.ID) {
	o.ServeHTTP(w, r.WithContext(ownerHTTP.WithCanonicalSession(r.Context(), account, session)))
}

// ServeInternal retains the original service subject from a verified,
// allow-listed canonical request.
func (o *Origin) ServeInternal(w http.ResponseWriter, r *http.Request) {
	o.ServeHTTP(w, r.WithContext(ownerHTTP.WithCanonicalCaller(r.Context())))
}

func (o *Origin) WorkerReady(ctx context.Context) error {
	conn := o.broker.Load()
	if conn == nil {
		return fmt.Errorf("owner worker has not established its broker connection")
	}
	if err := conn.Ready(ctx); err != nil {
		return err
	}
	return o.app.WorkerDependenciesReady(ctx, conn)
}
