// Package operations shows how the service runs: queues, background tasks,
// readings of other services and missing connections. It holds counts and
// ages only, never a person, a property, an amount or a message.
package operations

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// Task is one background job.
type Task struct {
	Name string
	Run  func(context.Context) error
}

// taskTime bounds one task, so that a silent service cannot hold the others.
const taskTime = time.Minute

// Run performs the tasks in order and records how each one ended. A failed
// task never stops the next.
func Run(ctx context.Context, pool *pgxpool.Pool, tasks []Task) error {
	var errs []error
	for _, t := range tasks {
		if ctx.Err() != nil {
			return errors.Join(append(errs, ctx.Err())...)
		}
		start := time.Now()
		tctx, stop := context.WithTimeout(ctx, taskTime)
		err := t.Run(tctx)
		stop()
		if err != nil {
			errs = append(errs, errors.Join(errors.New("task "+t.Name), err))
		}
		_, err = pool.Exec(ctx, `INSERT INTO sweep_runs AS r VALUES($1,1,$2::boolean::int,$2::boolean::int,$3,statement_timestamp(),CASE WHEN NOT $2 THEN statement_timestamp() END,CASE WHEN $2 THEN statement_timestamp() END)
			ON CONFLICT (task) DO UPDATE SET attempts=r.attempts+1,failures=r.failures+EXCLUDED.failures,consecutive_failures=CASE WHEN EXCLUDED.failures=0 THEN 0 ELSE r.consecutive_failures+1 END,elapsed_ms=EXCLUDED.elapsed_ms,observed_at=EXCLUDED.observed_at,last_success_at=coalesce(EXCLUDED.last_success_at,r.last_success_at),last_failure_at=coalesce(EXCLUDED.last_failure_at,r.last_failure_at)`, t.Name, err != nil, time.Since(start).Milliseconds())
		if err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// Observation is one measured value.
type Observation struct {
	Family string  `json:"family"`
	Kind   string  `json:"kind"`
	State  string  `json:"state"`
	Value  float64 `json:"value"`
}

const snapshot = `SELECT 'events' AS family,'outbox' AS kind,CASE WHEN dead_at IS NULL THEN 'PENDING' ELSE 'DEAD' END AS state,count(*)::float8 AS value FROM outbox_events WHERE published_at IS NULL GROUP BY 3
 UNION ALL SELECT 'events','outbox_oldest_seconds','PENDING',coalesce(extract(epoch FROM now()-min(occurred_at)),0)::float8 FROM outbox_events WHERE published_at IS NULL AND dead_at IS NULL
 UNION ALL SELECT 'delivery','notices',state,count(*)::float8 FROM notices WHERE state IN ('PENDING','FAILED') GROUP BY state
 UNION ALL SELECT 'delivery','notices_oldest_seconds','PENDING',coalesce(extract(epoch FROM now()-min(created_at)),0)::float8 FROM notices WHERE state='PENDING'
 UNION ALL SELECT 'delivery','webhooks',state,count(*)::float8 FROM webhook_deliveries WHERE state IN ('PENDING','DEAD') GROUP BY state
 UNION ALL SELECT 'queue','batch_rows',state,count(*)::float8 FROM batch_rows WHERE state='QUEUED' GROUP BY state
 UNION ALL SELECT 'queue','batch_rows_oldest_seconds','QUEUED',coalesce(extract(epoch FROM now()-min(updated_at)),0)::float8 FROM batch_rows WHERE state='QUEUED'
 UNION ALL SELECT 'queue','ai_jobs',state,count(*)::float8 FROM ai_jobs WHERE state IN ('QUEUED','SENT') GROUP BY state
 UNION ALL SELECT 'money','charges',state,count(*)::float8 FROM charges WHERE state IN ('COLLECTING','UNKNOWN') GROUP BY state
 UNION ALL SELECT 'money','charges_oldest_check_seconds','COLLECTING',coalesce(extract(epoch FROM now()-min(coalesce(checked_at,updated_at))),0)::float8 FROM charges WHERE state IN ('COLLECTING','UNKNOWN')
 UNION ALL SELECT 'money','plan_bills','COLLECTING',count(*)::float8 FROM subscription_bills WHERE state='COLLECTING'
 UNION ALL SELECT 'trust','credentials_expire_30_days','VERIFIED',count(*)::float8 FROM credentials WHERE state='VERIFIED' AND expires_at BETWEEN now() AND now()+interval '30 days'
 UNION ALL SELECT 'trust','credentials_past_expiry','VERIFIED',count(*)::float8 FROM credentials WHERE state='VERIFIED' AND expires_at<now()-interval '1 hour'
 UNION ALL SELECT 'trust','restrictions','ACTIVE',count(*)::float8 FROM restrictions WHERE state='ACTIVE'
 UNION ALL SELECT 'security','evidence_refused_24_hours','DENIED',count(*)::float8 FROM access_log WHERE NOT granted AND created_at>now()-interval '24 hours'
 UNION ALL SELECT 'tasks','failing','CONSECUTIVE_3',count(*)::float8 FROM sweep_runs WHERE consecutive_failures>=3
 UNION ALL SELECT 'tasks','oldest_run_seconds','ANY',coalesce(extract(epoch FROM now()-min(observed_at)),0)::float8 FROM sweep_runs
 UNION ALL SELECT 'db','lock_waiters','WAITING',count(*)::float8 FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock'`

// Snapshot reads the measurements.
func Snapshot(ctx context.Context, pool *pgxpool.Pool) ([]Observation, error) {
	rows, err := pool.Query(ctx, snapshot)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (o Observation, err error) {
		return o, r.Scan(&o.Family, &o.Kind, &o.State, &o.Value)
	})
}

// Register exports the snapshot as gauges. A snapshot that cannot be read is
// reported as unavailable, never as zeros.
func Register(pool *pgxpool.Pool) (metric.Registration, error) {
	meter := otel.Meter("professional-services-service")
	values, err := meter.Float64ObservableGauge("ps_operational_observation", metric.WithDescription("Count or age in seconds by family, kind and state"))
	if err != nil {
		return nil, err
	}
	readable, err := meter.Int64ObservableGauge("ps_operational_observation_available", metric.WithDescription("1 only when the snapshot was read"))
	if err != nil {
		return nil, err
	}
	return meter.RegisterCallback(func(ctx context.Context, o metric.Observer) error {
		ctx, stop := context.WithTimeout(ctx, 3*time.Second)
		defer stop()
		list, err := Snapshot(ctx, pool)
		if err != nil {
			o.ObserveInt64(readable, 0)
			return nil
		}
		o.ObserveInt64(readable, 1)
		for _, v := range list {
			o.ObserveFloat64(values, v.Value, metric.WithAttributes(attribute.String("family", v.Family), attribute.String("kind", v.Kind), attribute.String("state", v.State)))
		}
		return nil
	}, values, readable)
}

// Status is the picture for an administrator.
type Status struct {
	Observations []Observation                `json:"observations"`
	Tasks        []domainkit.SweepObservation `json:"tasks"`
	Missing      []string                     `json:"missing"` // connections that are not configured
	Migration    int64                        `json:"migration"`
	MeasuredAt   time.Time                    `json:"measured_at"`
}

func missing(e *core.Env) []string {
	out := []string{}
	for name, off := range map[string]bool{
		"PAYMENT": e.Payment == nil, "VERIFICATION": e.Verification == nil, "NOTIFICATION": e.Notification == nil, "MEDIA": e.RT.Media == nil, "MARKETPLACE": e.Marketplace == nil,
		"VENDOR_ARTISAN": e.Vendor == nil, "PROPERTY_MANAGER": e.Manager == nil, "COSMICFORGE_AI": e.AI == nil,
	} {
		if off {
			out = append(out, name)
		}
	}
	for name, key := range map[string]string{"REPORT_SIGNING_KEY": "PROFESSIONAL_REPORT_SIGNING_KEY", "MFA_KEY": "PROFESSIONAL_MFA_ENCRYPTION_KEY", "WEBHOOK_KEY": "PROFESSIONAL_WEBHOOK_SECRET_KEY", "CF_MEET": "PROFESSIONAL_CFMEET_API_BASE_URL"} {
		if l := e.RT.Cfg.Loader; l == nil || l.Secret(key, false).Reveal() == "" {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

func status(c *core.C) (Status, error) {
	s := Status{Missing: missing(c.E), MeasuredAt: c.Now()}
	var err error
	if s.Observations, err = Snapshot(c, c.E.RT.Pool); err != nil {
		return s, err
	}
	rows, err := c.E.RT.Pool.Query(c, `SELECT task,attempts,failures,consecutive_failures,elapsed_ms,observed_at,last_success_at,last_failure_at FROM sweep_runs ORDER BY task`)
	if err != nil {
		return s, err
	}
	if s.Tasks, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (o domainkit.SweepObservation, err error) {
		return o, r.Scan(&o.Operation, &o.Attempts, &o.Failures, &o.Consecutive, &o.Elapsed, &o.Observed, &o.LastSuccess, &o.LastFailure)
	}); err != nil {
		return s, err
	}
	_, err = c.Scan([]any{&s.Migration}, `SELECT max(version_id) FROM goose_db_version WHERE is_applied`)
	return s, err
}

// Stuck is a message that is no longer tried.
type Stuck struct {
	ID        ids.ID    `json:"id"`
	Kind      string    `json:"kind"`
	Attempts  int       `json:"attempts"`
	CreatedAt time.Time `json:"created_at"`
}

// Lists are the queues an administrator may start again.
type Lists struct {
	Events  []Stuck `json:"events"`
	Notices []Stuck `json:"notices"`
}

func stuck(c *core.C) (Lists, error) {
	events, err := core.All[Stuck](c, `(SELECT event_id AS id,event_type AS kind,attempts,created_at FROM outbox_events WHERE dead_at IS NOT NULL AND published_at IS NULL ORDER BY created_at LIMIT 100) q`)
	if err != nil {
		return Lists{}, err
	}
	notices, err := core.All[Stuck](c, `(SELECT id,kind,attempts,created_at FROM notices WHERE state='FAILED' ORDER BY created_at DESC LIMIT 100) q`)
	return Lists{events, notices}, err
}

// Again is an audited order of a named administrator.
type Again struct {
	Queue  string `json:"queue" schema:"required,enum=EVENT|NOTICE|CHARGE|PLAN_BILL"`
	ID     ids.ID `json:"id" schema:"required"`
	Reason string `json:"reason" schema:"required,min=5,max=500"`
}

// Done says what was started again.
type Done struct {
	Queue string `json:"queue"`
	ID    ids.ID `json:"id"`
}

// again retries a stuck message, or has money read from Payment at the next
// run. It cannot change an amount, a state or an outcome.
func again(c *core.C, in Again) (Done, error) {
	if c.P.Delegated.ActorID.IsZero() {
		return Done{}, core.Denied("ADMIN_ACTOR_REQUIRED", "A named administrator decides this.")
	}
	q := map[string]string{
		"EVENT":     `UPDATE outbox_events SET dead_at=NULL,attempts=0,next_attempt_at=now(),lease_owner=NULL,lease_expires_at=NULL WHERE event_id=$1 AND dead_at IS NOT NULL AND published_at IS NULL`,
		"NOTICE":    `UPDATE notices SET state='PENDING',attempts=0,next_attempt_at=now() WHERE id=$1 AND state='FAILED'`,
		"CHARGE":    `UPDATE charges SET checked_at=NULL,version=version+1,updated_at=now() WHERE id=$1 AND state IN ('COLLECTING','UNKNOWN','PAID')`,
		"PLAN_BILL": `UPDATE subscription_bills SET checked_at=created_at,version=version+1,updated_at=now() WHERE id=$1 AND state IN ('COLLECTING','PAID')`,
	}[in.Queue]
	n, err := c.Exec(q, in.ID)
	if err != nil {
		return Done{}, err
	}
	if n == 0 {
		return Done{}, core.Refuse("NOTHING_TO_RETRY", "This item is not stuck or does not exist.")
	}
	c.Audit("operations.retried", "queue_item", in.ID, map[string]any{"queue": in.Queue, "reason": in.Reason})
	return Done{in.Queue, in.ID}, nil
}

// Routes declares operations for administrators.
func Routes() []core.Route {
	admins := core.From(platform.AdminService)
	return core.Tagged("Operations",
		core.Get("/professionals/operations", "", "Queues, background tasks and missing connections", status, admins),
		core.Get("/professionals/operations/stuck", "", "Events and notices that are no longer tried", stuck, admins),
		core.Post("/professionals/operations/retry", "", "Try a stuck item again, or read money from Payment again", again, admins),
	)
}
