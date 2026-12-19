package usecases

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events/jetstream"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// The idempotency claim identifies this operation independently of its
// business events. Never store the caller's key, raw path or body here.
func (s *svc) recordCommand(ctx context.Context, tx pgx.Tx, command ids.ID, method string, code int) error {
	e, err := s.rt.Event(ctx, "artisan.command.committed.v1", "command", command, map[string]any{
		"command_id": command, "method": method, "status_code": code,
	})
	if err != nil {
		return err
	}
	return s.rt.Commit(ctx, tx, domainkit.Change{
		Audit:  &audit.Event{TargetType: "command", TargetID: command, Action: "provider.command_committed", Metadata: map[string]any{"method": method, "status_code": code}},
		Events: []events.Envelope{e},
	})
}

func deliveryPolicy(rt *domainkit.Runtime) *domainkit.EventPolicy {
	return &domainkit.EventPolicy{
		Subject: func(e events.Envelope) string {
			// Business publishes its maintenance types under a separate
			// namespace. Owner maintenance subjects have no extra prefix.
			if e.Producer == string(platform.BusinessOperationsService) {
				return events.Subject(rt.Cfg.SubjectPrefix, "business."+e.EventType)
			}
			return events.Subject(rt.Cfg.SubjectPrefix, e.EventType)
		},
		OnFailure: func(ctx context.Context, f jetstream.Failure) error {
			var event *ids.ID
			if id, err := ids.ParseV7(f.EventID); err == nil {
				event = &id
			}
			_, err := rt.Pool.Exec(ctx, `INSERT INTO provider_event_failures AS f
 (id,consumer,stream,stream_sequence,event_id,digest,failure_class,attempts)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8)
 ON CONFLICT(consumer,stream,stream_sequence,digest) DO UPDATE
 SET attempts=greatest(f.attempts,excluded.attempts),last_observed_at=clock_timestamp()`,
				ids.New(), f.Consumer, f.Stream, f.Sequence, event, f.Digest, f.Class, f.Attempt)
			return err
		},
	}
}
