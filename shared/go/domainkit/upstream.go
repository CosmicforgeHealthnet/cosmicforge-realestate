package domainkit

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events/jetstream"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// UpstreamRetry is how long ConsumeFrom waits before retrying a producer
// stream that does not exist yet.
var UpstreamRetry = 2 * time.Second

// UpstreamHandler wraps h with the checks every consumer of another
// service's events applies before any effect: the envelope producer must be
// the authoritative service and the type one of eventTypes. Violations are
// permanent (terminated, never applied).
func UpstreamHandler(producer platform.Service, eventTypes []string, h Handler) Handler {
	allowed := map[string]bool{}
	for _, t := range eventTypes {
		allowed[t] = true
	}
	return func(ctx context.Context, tx pgx.Tx, e events.Envelope) error {
		if e.Producer != string(producer) {
			return events.Permanent(fmt.Errorf("%s: unexpected producer %q", e.EventType, e.Producer))
		}
		if !allowed[e.EventType] {
			return events.Permanent(fmt.Errorf("unsupported event type %q", e.EventType))
		}
		return h(ctx, tx, e)
	}
}

// ConsumeFrom subscribes durable to eventTypes published by producer on the
// stream of streamArea (subjects <prefix>.<event type>) with exactly-once
// effects (processed_events in the handler transaction). The producer owns
// its stream: this never creates or alters it and retries until it exists.
func (rt *Runtime) ConsumeFrom(ctx context.Context, conn *jetstream.Conn, streamArea string, producer platform.Service, durable string, eventTypes []string, h Handler) {
	subjects := make([]string, 0, len(eventTypes))
	for _, et := range eventTypes {
		subjects = append(subjects, events.Subject(rt.Cfg.SubjectPrefix, et))
	}
	stream := jetstream.StreamName(rt.Cfg.SubjectPrefix, streamArea)
	handler := UpstreamHandler(producer, eventTypes, h)
	go func() {
		for {
			_, err := rt.Consume(ctx, conn, stream, durable, subjects, handler)
			if err == nil {
				return
			}
			if errors.Is(err, context.Canceled) {
				return
			}
			rt.Log.Warn("upstream consumer not ready; retrying", "durable", durable, "stream", stream, "error", err)
			select {
			case <-ctx.Done():
				return
			case <-time.After(UpstreamRetry):
			}
		}
	}()
}
