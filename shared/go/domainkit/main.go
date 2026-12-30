package domainkit

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/buildinfo"
	sharedcfg "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events/jetstream"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/health"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/idempotency"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/logging"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/observability"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/oversight"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/vitals"
)

// App is a domain service's composition over its Runtime.
type App struct {
	// Actor mounts gateway-authenticated actor routes (/api/v1/<domain>).
	Actor func(r chi.Router)
	// ActorAlias routes a second public prefix through the same handlers and
	// idempotency fingerprints as the existing domain prefix.
	ActorAlias string
	// ActorMiddleware is applied to the authenticated account and actor routes.
	ActorMiddleware func(http.Handler) http.Handler
	// AccountView can extend the authenticated account's /me response.
	AccountView http.HandlerFunc
	// Public mounts gateway-authenticated routes under /api/v1/<domain>
	// that need no account (anonymous discovery).
	Public func(r chi.Router)
	// Raw mounts routes on the root router that carry their own
	// authentication (e.g. an existing signed contract surface).
	Raw func(r chi.Router)
	// InternalCallers may call Internal routes (/internal/v1).
	InternalCallers []platform.Service
	Internal        func(r chi.Router)
	// Oversight are the read-only lists for platform administration, served
	// beside Internal. The audit history and the outbox are always offered.
	Oversight []oversight.Source
	// Consumers registers JetStream consumers in the worker.
	Consumers func(ctx context.Context, conn *jetstream.Conn) error
	// WorkerLoops run under the same shutdown boundary as the canonical relay.
	WorkerLoops []func(context.Context) error
	// Measures are the service's own counts for monitoring, read by the worker.
	Measures []vitals.Measure
	// Databases are the ones that the application opened beside the Runtime's.
	Databases []vitals.Source
	// Close releases application resources after the server and worker loops stop.
	Close func()
	// Sweep runs periodically in the worker (expiries, reconciliation).
	Sweep      func(ctx context.Context) error
	SweepEvery time.Duration
}

// Handler builds the API handler for app.
func (rt *Runtime) Handler(app App) http.Handler {
	r := rt.Router()
	if app.Actor != nil || app.Public != nil || rt.Accounts != nil && !rt.Accounts.ExternalRoutes {
		rt.actorRoutes(r, app.Public, app.ActorMiddleware, app.AccountView, func(r chi.Router) {
			if app.Actor != nil {
				app.Actor(r)
			}
		})
	}
	if app.Raw != nil {
		app.Raw(r)
	}
	if app.Internal != nil {
		rt.InternalRoutes(r, app.InternalCallers, app.Internal)
	}
	if rt.Cfg.Identity != nil && rt.Cfg.Identity.Verifier != nil {
		own := oversight.Source{Pool: rt.Pool, Views: []oversight.View{oversight.Trail(), oversight.Deliveries()}}
		if rt.Recovery != nil && rt.Recovery.Pool == rt.Pool {
			own.Views = append(own.Views, RecoveryView())
		}
		oversight.Mount(r, rt.Cfg.Identity.Verifier, append([]oversight.Source{own}, app.Oversight...)...)
		if rt.Accounts != nil && !rt.Accounts.NoAdministration {
			rt.Accounts.administration(r)
		}
	}
	if app.ActorAlias == "" {
		return r
	}
	alias := app.ActorAlias + "/"
	domain := "/api/v1/" + string(rt.Cfg.Domain) + "/"
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		path, ok := strings.CutPrefix(req.URL.Path, alias)
		escaped, escapedOK := strings.CutPrefix(req.URL.EscapedPath(), alias)
		if ok && escapedOK {
			req = req.Clone(req.Context())
			req.URL.Path = domain + path
			if req.URL.RawPath != "" {
				req.URL.RawPath = domain + escaped
			}
		}
		r.ServeHTTP(w, req)
	})
}

// Main runs the api or worker process of svc ("worker" as first argument
// selects the worker; "healthcheck" probes).
func Main(svc platform.Service, mode Mode, build func(rt *Runtime) App) {
	MainWith(svc, mode, func(rt *Runtime) (App, error) { return build(rt), nil })
}

// MainWith supports applications that validate domain-specific configuration
// before starting the API or worker.
func MainWith(svc platform.Service, mode Mode, build func(rt *Runtime) (App, error)) {
	def := ":8080"
	if mode == ModeWorker {
		def = ":8081"
	}
	if v := os.Getenv("HTTP_ADDR"); v != "" {
		def = v
	}
	health.RunProbeIfRequested(os.Args, def)
	if err := run(svc, mode, build); err != nil {
		fmt.Fprintf(os.Stderr, "%s %s: %v\n", svc, mode, err)
		os.Exit(1)
	}
}

func run(svc platform.Service, mode Mode, build func(rt *Runtime) (App, error)) error {
	cfg, err := Load(sharedcfg.New(), svc, mode)
	if err != nil {
		return err
	}
	log := logging.New(logging.Config{Service: string(svc), Environment: cfg.Environment, Version: buildinfo.Version, Level: cfg.LogLevel})
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	shutdown, err := observability.Setup(ctx, observability.Config{ServiceName: string(svc) + map[Mode]string{ModeWorker: "-worker"}[mode], ServiceVersion: buildinfo.Version, Environment: cfg.Environment, OTLPEndpoint: cfg.OTLPEndpoint, OTLPInsecure: cfg.OTLPInsecure, SampleRatio: cfg.SampleRatio})
	if err != nil {
		return err
	}
	defer func() { _ = shutdown(context.Background()) }()
	rt, err := Open(ctx, cfg, log)
	if err != nil {
		return err
	}
	defer rt.Close()
	app, err := build(rt)
	if err != nil {
		return err
	}
	if app.Close != nil {
		defer app.Close()
	}
	if rt.recoveryErr != nil {
		return rt.recoveryErr
	}
	reg, err := vitals.Register(databases(rt, app, mode)...)
	if err != nil {
		return err
	}
	defer func() { _ = reg.Unregister() }()
	log.Info(string(svc)+" "+string(mode)+" starting", "commit", buildinfo.Get().Commit)
	if mode == ModeWorker {
		if app.Sweep != nil {
			every := app.SweepEvery
			if every <= 0 {
				every = time.Minute
			}
			go func() {
				t := time.NewTicker(every)
				defer t.Stop()
				for {
					// One replica sweeps at a time; the others skip this tick.
					if _, err := rt.Leased(ctx, "sweep", app.Sweep); err != nil && !errors.Is(err, context.Canceled) {
						log.Warn("sweep failed", "error", err)
					}
					select {
					case <-ctx.Done():
						return
					case <-t.C:
					}
				}
			}()
		}
		if rt.Recovery != nil {
			app.WorkerLoops = append(app.WorkerLoops, rt.Recovery.Run)
		}
		if rt.Links != nil {
			app.WorkerLoops = append(app.WorkerLoops, rt.Links.Run)
		}
		return rt.RunWorker(ctx, app.Consumers, app.WorkerLoops...)
	}
	return httpx.ListenAndServe(ctx, httpx.ServerConfig{Addr: cfg.HTTPAddr, Handler: rt.Handler(app), Logger: log, ShutdownTimeout: cfg.ShutdownTimeout, BeforeShutdown: rt.Health.SetShuttingDown})
}

// databases lists what the process watches. Only the worker reads the tables.
func databases(rt *Runtime, app App, mode Mode) []vitals.Source {
	name := strings.TrimSuffix(string(rt.Cfg.Service), "-service")
	out := append([]vitals.Source{{Database: name, Pool: rt.Pool, Measures: app.Measures}}, app.Databases...)
	for i := range out {
		out[i].ConnectionsOnly = mode != ModeWorker
	}
	return out
}

// CommandWithPre is Command with a pre step that runs after the idempotency
// key is claimed and before the local transaction: the place for the
// authoritative call to an owning service (e.g. reporting to Business).
// A replayed key returns the stored response without repeating either step.
func (rt *Runtime) CommandWithPre(w http.ResponseWriter, r *http.Request, scope string, in any, pre func(ctx context.Context) error, fn func(ctx context.Context, tx pgx.Tx) (Change, error)) {
	body, err := readBody(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if in != nil {
		if err = httpx.DecodeJSONBytes(body, in); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
	}
	rt.Idem.ServeCommand(w, r, scope, body, pre, func(ctx context.Context, tx pgx.Tx) (idempotency.Result, error) {
		c, err := fn(ctx, tx)
		if err != nil {
			return idempotency.Result{}, err
		}
		if err = rt.Commit(ctx, tx, c); err != nil {
			return idempotency.Result{}, err
		}
		if c.Status == 0 {
			c.Status = http.StatusOK
		}
		return idempotency.Result{Status: c.Status, Body: httpx.DataEnvelope{Data: c.Body}}, nil
	})
}
