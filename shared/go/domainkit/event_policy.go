package domainkit

import (
	"context"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events/jetstream"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// EventPolicy adds delivery validation, lineage and durable terminal review for
// services that have installed the corresponding local persistence.
type EventPolicy struct {
	Subject   func(events.Envelope) string
	OnFailure func(context.Context, jetstream.Failure) error
}

type causeKey struct{}
type eventCause struct {
	root, parent ids.ID
}

func withEventCause(ctx context.Context, e events.Envelope) context.Context {
	root, err := ids.ParseV7(e.Metadata["correlation_id"])
	if err != nil {
		root = e.EventID
	}
	return context.WithValue(ctx, causeKey{}, eventCause{root, e.EventID})
}

func stampLineage(ctx context.Context, e *events.Envelope) {
	cause, ok := ctx.Value(causeKey{}).(eventCause)
	if !ok {
		// Treat only a UUIDv7 request reference as an operation ID. A periodic
		// task without a parent delivery has its own initiating operation.
		request, err := ids.ParseV7(e.Metadata["request_id"])
		if err != nil {
			request = ids.New()
		}
		cause = eventCause{request, request}
	}
	if e.Metadata == nil {
		e.Metadata = map[string]string{}
	}
	e.Metadata["correlation_id"] = cause.root.String()
	e.Metadata["causation_id"] = cause.parent.String()
}
