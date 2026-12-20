package webhooks

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"math/rand/v2"
	"sync"
	"time"

	businessEvents "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/observability"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/outbox"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel/attribute"
)

// Delivery statuses.
const (
	StatusPending     = "PENDING"
	StatusInFlight    = "IN_FLIGHT"
	StatusDelivered   = "DELIVERED"
	StatusRetry       = "RETRY"
	StatusQuarantined = "QUARANTINED"
	StatusCancelled   = "CANCELLED"
	outcomeFenced     = "FENCED"
)

// HealthEventType is the integration health event (D.36).
const HealthEventType = "integration.health.changed.v1"

var (
	attemptsTotal   = observability.NewCounter("business-operations-webhooks", "partner_webhook_attempts_total", "Partner webhook delivery attempts by outcome and failure class")
	attemptDuration = observability.NewHistogram("business-operations-webhooks", "partner_webhook_attempt_duration_ms", "Partner webhook attempt duration", "ms")
	claimsTotal     = observability.NewCounter("business-operations-webhooks", "partner_webhook_claims_total", "Partner webhook deliveries claimed under a lease")
)

// Dispatcher claims due deliveries with FOR UPDATE SKIP LOCKED under a
// time-bounded lease and a monotonically increasing fencing token, sends
// them with bounded concurrency through the SSRF-safe client and records
// every attempt. Only a 2xx response marks a delivery DELIVERED.
type Dispatcher struct {
	Pool         *pgxpool.Pool
	Outbox       *outbox.Store
	Sender       *Sender
	Owner        string
	Lease        time.Duration // default 2m; must exceed the client total timeout
	Concurrency  int           // default 8
	Batch        int           // default 32
	BaseBackoff  time.Duration // default 10s
	MaxBackoff   time.Duration // default 1h
	PollInterval time.Duration // default 1s
	Now          func() time.Time
	Log          *slog.Logger
}

type claim struct {
	ID, Organisation, Subscription, Client ids.ID
	EventType                              string
	SchemaVersion                          int
	Payload                                []byte
	Attempt, MaxAttempts                   int
	Token                                  int64
	Chain                                  int
}

type result struct {
	outcome, class, detail string
	status                 *int
	signatures             int
	duration               time.Duration
	started                time.Time
}

func (d *Dispatcher) now() time.Time {
	if d.Now != nil {
		return d.Now().UTC()
	}
	return time.Now().UTC()
}

func (d *Dispatcher) defaults() {
	if d.Lease <= 0 {
		d.Lease = 2 * time.Minute
	}
	if d.Concurrency <= 0 {
		d.Concurrency = 8
	}
	if d.Batch <= 0 {
		d.Batch = 32
	}
	if d.BaseBackoff <= 0 {
		d.BaseBackoff = 10 * time.Second
	}
	if d.MaxBackoff <= 0 {
		d.MaxBackoff = time.Hour
	}
	if d.PollInterval <= 0 {
		d.PollInterval = time.Second
	}
	if d.Log == nil {
		d.Log = slog.Default()
	}
}

// Run polls until ctx is cancelled. Shutdown stops new claims; attempts
// already in flight finish (bounded by the client timeout) and are recorded,
// so a graceful stop never strands a lease. A crash leaves the lease to
// expire and be reclaimed by any replica with a newer fencing token.
func (d *Dispatcher) Run(ctx context.Context) error {
	d.defaults()
	ticker := time.NewTicker(d.PollInterval)
	defer ticker.Stop()
	for {
		n, err := d.RunOnce(ctx)
		if err != nil && ctx.Err() == nil {
			d.Log.Error("partner webhook dispatch failed", "error", err.Error())
		}
		if ctx.Err() != nil {
			return nil
		}
		if n >= d.Batch {
			continue
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

// RunOnce claims one batch and processes it, returning the number claimed.
func (d *Dispatcher) RunOnce(ctx context.Context) (int, error) {
	d.defaults()
	if d.Owner == "" || d.Sender == nil || d.Sender.Client == nil {
		return 0, errors.New("webhooks: dispatcher owner and sender are required")
	}
	if ctx.Err() != nil {
		return 0, nil
	}
	claims, err := d.claim(ctx)
	if err != nil {
		return 0, err
	}
	claimsTotal.Add(ctx, int64(len(claims)))
	// In-flight attempts outlive a shutdown signal so their outcome is
	// recorded under the lease that sent them.
	work := context.WithoutCancel(ctx)
	sem := make(chan struct{}, d.Concurrency)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var first error
	for _, c := range claims {
		sem <- struct{}{}
		wg.Add(1)
		go func(c claim) {
			defer wg.Done()
			defer func() { <-sem }()
			if err := d.process(work, c); err != nil {
				mu.Lock()
				if first == nil {
					first = err
				}
				mu.Unlock()
			}
		}(c)
	}
	wg.Wait()
	return len(claims), first
}

func (d *Dispatcher) claim(ctx context.Context) ([]claim, error) {
	now := d.now()
	rows, err := d.Pool.Query(ctx, `WITH due AS (
 SELECT id FROM partner_webhook_deliveries WHERE status IN ('PENDING','RETRY') AND next_attempt_at<=$3 ORDER BY next_attempt_at,id LIMIT $4 FOR UPDATE SKIP LOCKED
), expired AS (
 SELECT id FROM partner_webhook_deliveries WHERE status='IN_FLIGHT' AND lease_expires_at<$3 ORDER BY lease_expires_at,id LIMIT $4 FOR UPDATE SKIP LOCKED
)
UPDATE partner_webhook_deliveries d SET status='IN_FLIGHT',lease_owner=$1,lease_expires_at=$2,fencing_token=d.fencing_token+1,attempt_count=d.attempt_count+1,version=d.version+1,updated_at=now()
WHERE d.id IN (SELECT id FROM due UNION ALL SELECT id FROM expired)
RETURNING d.id,d.organisation_id,d.subscription_id,d.integration_client_id,d.source_event_type,d.schema_version,d.payload::text,d.attempt_count,d.max_attempts,d.fencing_token,d.replay_chain`, d.Owner, now.Add(d.Lease), now, d.Batch)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []claim{}
	for rows.Next() {
		var c claim
		var payload string
		if err = rows.Scan(&c.ID, &c.Organisation, &c.Subscription, &c.Client, &c.EventType, &c.SchemaVersion, &payload, &c.Attempt, &c.MaxAttempts, &c.Token, &c.Chain); err != nil {
			return nil, err
		}
		c.Payload = []byte(payload)
		out = append(out, c)
	}
	return out, rows.Err()
}

func (d *Dispatcher) process(ctx context.Context, c claim) error {
	r := result{started: d.now()}
	var state string
	var raw []byte
	err := d.Pool.QueryRow(ctx, `SELECT state,attributes FROM webhook_subscriptions WHERE organisation_id=$1 AND id=$2`, c.Organisation, c.Subscription).Scan(&state, &raw)
	if err != nil {
		return err
	}
	attrs := map[string]any{}
	_ = json.Unmarshal(raw, &attrs)
	switch {
	case state != "ACTIVE":
		// PAUSED, REVOKED (or never verified) subscriptions receive nothing.
		r.outcome, r.class, r.detail = StatusCancelled, ClassSubscriptionClosed, "subscription is "+state
	case c.Attempt > c.MaxAttempts:
		r.outcome, r.class, r.detail = StatusQuarantined, ClassMaxAttempts, "attempt budget exhausted by abandoned leases"
	default:
		d.send(ctx, c, attrs, &r)
	}
	if r.outcome == StatusRetry && c.Attempt >= c.MaxAttempts {
		r.detail = "last failure " + r.class + ": " + r.detail
		r.outcome, r.class = StatusQuarantined, ClassMaxAttempts
	}
	attrsOut := []attribute.KeyValue{attribute.String("outcome", r.outcome), attribute.String("class", r.class)}
	attemptsTotal.Add(ctx, 1, attrsOut...)
	attemptDuration.Record(ctx, float64(r.duration.Milliseconds()), attrsOut...)
	return d.finalize(ctx, c, r)
}

func (d *Dispatcher) send(ctx context.Context, c claim, attrs map[string]any, r *result) {
	endpoint, _ := attrs["url"].(string)
	now := d.now()
	secrets, err := d.Sender.Resolve(ctx, KeysFromAttributes(attrs), now)
	if err != nil {
		r.outcome, r.class, r.detail = StatusRetry, ClassSecretUnavailable, "signing secret reference could not be resolved"
		return
	}
	r.signatures = len(secrets)
	headers := Headers(c.ID, c.EventType, c.SchemaVersion, secrets, now.Unix(), c.Payload)
	res, err := d.Sender.Client.Post(ctx, endpoint, headers, c.Payload, secrets...)
	r.duration = res.Duration
	if err != nil {
		r.class, r.detail = ClassOf(err), DetailOf(err)
		switch r.class {
		case ClassUnsafeDestination, ClassInvalidURL, ClassPayloadTooLarge:
			r.outcome = StatusQuarantined
		default:
			r.outcome = StatusRetry
		}
		return
	}
	status := res.Status
	r.status = &status
	switch {
	case status >= 200 && status <= 299:
		r.outcome = StatusDelivered
	case status >= 300 && status <= 399:
		r.outcome, r.class, r.detail = StatusQuarantined, ClassRedirect, "endpoint answered with a redirect; redirects are never followed"
	case status == 408 || status == 429:
		r.outcome, r.class, r.detail = StatusRetry, ClassHTTPRetryable, "endpoint asked to retry later"
	case status >= 400 && status <= 499:
		r.outcome, r.class, r.detail = StatusQuarantined, ClassHTTPPermanent, "endpoint rejected the delivery"
	default:
		r.outcome, r.class, r.detail = StatusRetry, ClassHTTPServer, "endpoint failed to acknowledge"
	}
}

// Backoff is exponential with jitter in [d/2, d], capped at MaxBackoff.
func (d *Dispatcher) Backoff(attempt int) time.Duration {
	d.defaults()
	delay := d.BaseBackoff
	for i := 1; i < attempt && delay < d.MaxBackoff; i++ {
		delay *= 2
	}
	if delay > d.MaxBackoff {
		delay = d.MaxBackoff
	}
	half := delay / 2
	if half <= 0 {
		return delay
	}
	return half + time.Duration(rand.Int64N(int64(half)+1))
}

func (d *Dispatcher) finalize(ctx context.Context, c claim, r result) error {
	return database.WithTx(ctx, d.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT set_config('business.actor_service','business-operations-service',true)`); err != nil {
			return err
		}
		var status, owner string
		var token int64
		var leaseOwner *string
		if err := tx.QueryRow(ctx, `SELECT status,fencing_token,lease_owner FROM partner_webhook_deliveries WHERE organisation_id=$1 AND id=$2 FOR UPDATE`, c.Organisation, c.ID).Scan(&status, &token, &leaseOwner); err != nil {
			return err
		}
		if leaseOwner != nil {
			owner = *leaseOwner
		}
		outcome := r.outcome
		fenced := status != StatusInFlight || token != c.Token || owner != d.Owner
		if fenced {
			// A newer claim owns the delivery: keep the evidence, change nothing.
			outcome = outcomeFenced
		}
		if _, err := tx.Exec(ctx, `INSERT INTO partner_webhook_delivery_attempts(id,organisation_id,delivery_id,subscription_id,integration_client_id,replay_chain,attempt_no,fencing_token,lease_owner,outcome,http_status,failure_class,failure_detail,signature_count,duration_ms,started_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)`,
			ids.New(), c.Organisation, c.ID, c.Subscription, c.Client, c.Chain, c.Attempt, c.Token, d.Owner, outcome, r.status, r.class, r.detail, r.signatures, r.duration.Milliseconds(), r.started); err != nil {
			return err
		}
		if fenced {
			return nil
		}
		now := d.now()
		var err error
		switch r.outcome {
		case StatusDelivered:
			meta, _ := json.Marshal(map[string]any{"http_status": *r.status, "attempt": c.Attempt, "replay_chain": c.Chain})
			_, err = tx.Exec(ctx, `UPDATE partner_webhook_deliveries SET status='DELIVERED',ack_status=$3,ack_at=$4,ack_metadata=$5,delivered_at=$4,failure_class='',failure_detail='',lease_owner=NULL,lease_expires_at=NULL,version=version+1,updated_at=now() WHERE organisation_id=$1 AND id=$2`, c.Organisation, c.ID, *r.status, now, meta)
		case StatusRetry:
			_, err = tx.Exec(ctx, `UPDATE partner_webhook_deliveries SET status='RETRY',ack_status=$3,next_attempt_at=$4,failure_class=$5,failure_detail=$6,lease_owner=NULL,lease_expires_at=NULL,version=version+1,updated_at=now() WHERE organisation_id=$1 AND id=$2`, c.Organisation, c.ID, r.status, now.Add(d.Backoff(c.Attempt)), r.class, r.detail)
		case StatusQuarantined:
			_, err = tx.Exec(ctx, `UPDATE partner_webhook_deliveries SET status='QUARANTINED',ack_status=$3,quarantined_at=$4,failure_class=$5,failure_detail=$6,lease_owner=NULL,lease_expires_at=NULL,version=version+1,updated_at=now() WHERE organisation_id=$1 AND id=$2`, c.Organisation, c.ID, r.status, now, r.class, r.detail)
		case StatusCancelled:
			_, err = tx.Exec(ctx, `UPDATE partner_webhook_deliveries SET status='CANCELLED',cancelled_at=$3,failure_class=$4,failure_detail=$5,lease_owner=NULL,lease_expires_at=NULL,version=version+1,updated_at=now() WHERE organisation_id=$1 AND id=$2`, c.Organisation, c.ID, now, r.class, r.detail)
		default:
			err = errors.New("webhooks: unknown outcome " + r.outcome)
		}
		if err != nil {
			return err
		}
		return RecomputeHealth(ctx, tx, d.Outbox, c.Organisation, c.Client)
	})
}

// HealthStatus derives delivery health from the latest attempt outcomes
// (newest first): FAILING when the newest is a quarantine or the three newest
// all failed; DEGRADED when any of the ten newest failed; otherwise HEALTHY.
func HealthStatus(outcomes []string) (string, string) {
	if len(outcomes) == 0 {
		return "HEALTHY", "no delivery attempts"
	}
	if outcomes[0] == StatusQuarantined {
		return "FAILING", "latest delivery was quarantined"
	}
	if len(outcomes) >= 3 && outcomes[0] != StatusDelivered && outcomes[1] != StatusDelivered && outcomes[2] != StatusDelivered {
		return "FAILING", "three consecutive delivery attempts failed"
	}
	for _, o := range outcomes {
		if o != StatusDelivered {
			return "DEGRADED", "recent delivery attempts failed"
		}
	}
	return "HEALTHY", "recent deliveries acknowledged"
}

// RecomputeHealth updates the integration's derived delivery health in the
// caller's transaction and emits integration.health.changed.v1 through the
// outbox only when the health state actually changes.
func RecomputeHealth(ctx context.Context, tx pgx.Tx, store *outbox.Store, org, client ids.ID) error {
	rows, err := tx.Query(ctx, `SELECT outcome FROM partner_webhook_delivery_attempts WHERE organisation_id=$1 AND integration_client_id=$2 AND outcome IN ('DELIVERED','RETRY','QUARANTINED') ORDER BY finished_at DESC,id DESC LIMIT 10`, org, client)
	if err != nil {
		return err
	}
	outcomes := []string{}
	for rows.Next() {
		var o string
		if err = rows.Scan(&o); err != nil {
			rows.Close()
			return err
		}
		outcomes = append(outcomes, o)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return err
	}
	status, reason := HealthStatus(outcomes)
	previous, version := "HEALTHY", int64(0)
	err = tx.QueryRow(ctx, `SELECT status,version FROM partner_webhook_health WHERE organisation_id=$1 AND integration_client_id=$2 FOR UPDATE`, org, client).Scan(&previous, &version)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if status == previous {
		return nil
	}
	version++
	if _, err = tx.Exec(ctx, `INSERT INTO partner_webhook_health(organisation_id,integration_client_id,status,version,reason,changed_at) VALUES($1,$2,$3,$4,$5,now())
ON CONFLICT (organisation_id,integration_client_id) DO UPDATE SET status=EXCLUDED.status,version=EXCLUDED.version,reason=EXCLUDED.reason,changed_at=EXCLUDED.changed_at`, org, client, status, version, reason); err != nil {
		return err
	}
	if store == nil {
		return errors.New("webhooks: outbox store required for health events")
	}
	if _, err = tx.Exec(ctx, `SELECT set_config('business.actor_service','business-operations-service',true)`); err != nil {
		return err
	}
	return businessEvents.OperationCommit(ctx, tx, store, org, ids.Nil, client, ids.Nil, "integration_delivery_health", "DELIVERY_HEALTH_CHANGED", previous, status, HealthEventType, version,
		map[string]any{"domain": "integration_client", "integration_id": client, "status": status, "previous_status": previous, "reason": reason})
}

// CancelPending cancels PENDING and RETRY deliveries of the matching
// subscriptions (by subscription id, or every subscription of an integration
// client) when they are paused, suspended or revoked. Deliveries already in
// flight finish under their lease; the dispatcher never sends for an
// inactive subscription.
func CancelPending(ctx context.Context, tx pgx.Tx, org ids.ID, subscription, client *ids.ID, reason string) (int64, error) {
	tag, err := tx.Exec(ctx, `UPDATE partner_webhook_deliveries SET status='CANCELLED',cancelled_at=now(),failure_class='SUBSCRIPTION_INACTIVE',failure_detail=left($4,500),version=version+1,updated_at=now()
WHERE organisation_id=$1 AND status IN ('PENDING','RETRY') AND ($2::uuid IS NULL OR subscription_id=$2) AND ($3::uuid IS NULL OR integration_client_id=$3)`, org, subscription, client, reason)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}
