package domainkit

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events/jetstream"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/health"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
)

// StreamConfig is the service's own event stream (subjects <prefix>.<area>.>
// plus the domain's ExtraSubjects families).
func (rt *Runtime) StreamConfig() jetstream.StreamConfig {
	return jetstream.StreamConfig{Name: jetstream.StreamName(rt.Cfg.SubjectPrefix, rt.Cfg.Area), Subjects: StreamSubjects(rt.Cfg.SubjectPrefix, rt.Cfg.Area, rt.Cfg.Domain)}
}

// RunWorker connects JetStream, ensures the service's own stream, starts the
// consumers registered by setup and the outbox relay, and serves health on
// the worker address until ctx ends (graceful shutdown).
func (rt *Runtime) RunWorker(ctx context.Context, setup func(ctx context.Context, conn *jetstream.Conn) error, loops ...func(context.Context) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	conn, err := jetstream.Connect(jetstream.Config{URL: rt.Cfg.NATSURL, Name: string(rt.Cfg.Service) + "-worker", Logger: rt.Log})
	if err != nil {
		return err
	}
	defer conn.Close()
	if err = conn.EnsureStream(ctx, rt.StreamConfig()); err != nil {
		return fmt.Errorf("ensure stream: %w", err)
	}
	checks := []health.Check{
		{Name: "postgres", Fn: database.Ping(rt.Pool)}, {Name: "nats", Fn: conn.Ready},
	}
	rt.Health = health.New(string(rt.Cfg.Service), rt.Cfg.Environment, 2*time.Second, append(checks, rt.AdditionalReadiness...)...)
	if setup != nil {
		if err = setup(ctx, conn); err != nil {
			return err
		}
	}
	r := chi.NewRouter()
	rt.Health.Register(r)
	loops = append(append([]func(context.Context) error{}, loops...),
		func(ctx context.Context) error { return rt.Relay(ctx, conn) },
		func(ctx context.Context) error {
			return httpx.ListenAndServe(ctx, httpx.ServerConfig{Addr: rt.Cfg.HTTPAddr, Handler: r, Logger: rt.Log,
				ShutdownTimeout: rt.Cfg.ShutdownTimeout, BeforeShutdown: rt.Health.SetShuttingDown})
		})
	done := make(chan error, len(loops))
	for _, loop := range loops {
		go func() { done <- loop(ctx) }()
	}
	first := <-done
	normalExit := first == nil || errors.Is(first, context.Canceled) || errors.Is(first, http.ErrServerClosed)
	if ctx.Err() == nil && normalExit {
		first = errors.New("worker loop exited unexpectedly")
	} else if normalExit {
		first = nil
	}
	cancel()
	for i := 1; i < len(loops); i++ {
		err := <-done
		if err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, http.ErrServerClosed) {
			first = errors.Join(first, err)
		}
	}
	return first
}
