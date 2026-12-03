// Package observability is PM-14 operational telemetry (spec §26, S26-02):
// bounded, reference-free measurements read from property-manager-service's
// own rows — outbox lag, source projection freshness, denied and unknown
// delegated commands, quote expiry, capacity exhaustion, notification
// delivery, fee reconciliation, payouts, overdue handovers, admin case
// delivery and audit denials. Labels are fixed families, kinds and states:
// never an account, property, organisation, email or amount of one party.
// A failed snapshot is reported as unavailable, never as all zeros.
package observability

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

// Observation is one measured value.
type Observation struct {
	Family, Kind, State string
	Value               float64
}

const snapshotSQL = `
 SELECT 'events' AS family,'outbox' AS kind,CASE WHEN dead_at IS NULL THEN 'PENDING' ELSE 'DEAD' END AS state,count(*)::float8 AS value FROM outbox_events WHERE published_at IS NULL GROUP BY 3
 UNION ALL SELECT 'events','oldest_pending_age_seconds','PENDING',coalesce(extract(epoch FROM now()-min(occurred_at)),0)::float8 FROM outbox_events WHERE published_at IS NULL AND dead_at IS NULL
 UNION ALL SELECT 'freshness','owner_mandate_oldest_sync_age_seconds','LIVE',coalesce(extract(epoch FROM now()-min(greatest(updated_at,coalesce(last_verified_at,updated_at)))),0)::float8 FROM owner_mandates WHERE owner_status IN ('ACTIVE','EXPIRING')
 UNION ALL SELECT 'freshness','business_mandate_oldest_sync_age_seconds','LIVE',coalesce(extract(epoch FROM now()-min(greatest(updated_at,coalesce(last_verified_at,updated_at)))),0)::float8 FROM mandates WHERE state='ACTIVE'
 UNION ALL SELECT 'freshness','stale_mandates','STALE',(SELECT count(*) FROM owner_mandates WHERE owner_status IN ('ACTIVE','EXPIRING') AND greatest(updated_at,coalesce(last_verified_at,updated_at))<now()-interval '24 hours')::float8
   +(SELECT count(*) FROM mandates WHERE state='ACTIVE' AND greatest(updated_at,coalesce(last_verified_at,updated_at))<now()-interval '24 hours')::float8
 UNION ALL SELECT 'commands','delegated_commands',state,count(*)::float8 FROM delegated_commands WHERE created_at>now()-interval '24 hours' GROUP BY state
 UNION ALL SELECT 'commands','unknown_outcome_oldest_age_seconds','UNKNOWN_PENDING_READBACK',coalesce(extract(epoch FROM now()-min(created_at)),0)::float8 FROM delegated_commands WHERE state='UNKNOWN_PENDING_READBACK'
 UNION ALL SELECT 'commerce','quotes',state,count(*)::float8 FROM fee_quotes WHERE created_at>now()-interval '24 hours' GROUP BY state
 UNION ALL SELECT 'commerce','quotes_expiring_1h','LOCKED',count(*)::float8 FROM fee_quotes WHERE state='LOCKED' AND expires_at<now()+interval '1 hour'
 UNION ALL SELECT 'commerce','capacity_rules_exhausted','FULL',count(*)::float8 FROM capacity_rules r WHERE r.active AND r.max_units<=(SELECT coalesce(sum(units),0) FROM capacity_reservations c WHERE c.rule_id=r.id AND c.state IN ('HELD','CONFIRMED'))
 UNION ALL SELECT 'delivery','notifications',state,count(*)::float8 FROM notification_requests GROUP BY state
 UNION ALL SELECT 'delivery','admin_cases',state,count(*)::float8 FROM admin_case_requests GROUP BY state
 UNION ALL SELECT 'fees','obligations',state,count(*)::float8 FROM fee_obligations GROUP BY state
 UNION ALL SELECT 'fees','reconciliation_oldest_age_seconds','COLLECTION_PENDING',coalesce(extract(epoch FROM now()-min(updated_at)),0)::float8 FROM fee_obligations WHERE state IN ('COLLECTION_PENDING','PENDING_READBACK','VERIFIED')
 UNION ALL SELECT 'fees','payouts',state,count(*)::float8 FROM fee_payouts GROUP BY state
 UNION ALL SELECT 'handover','overdue','OPEN',count(*)::float8 FROM handover_cases WHERE state='OPEN' AND due_at<now()
 UNION ALL SELECT 'security','audit_denials','DENIED',count(*)::float8 FROM audit_events WHERE result='DENIED' AND occurred_at>now()-interval '24 hours'
 UNION ALL SELECT 'db','lock_waiters','WAITING',count(*)::float8 FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock'`

// Snapshot reads the measurements (bounded aggregate queries only).
func Snapshot(ctx context.Context, pool *pgxpool.Pool) ([]Observation, error) {
	rows, err := pool.Query(ctx, snapshotSQL)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Observation{}
	for rows.Next() {
		var v Observation
		if err := rows.Scan(&v.Family, &v.Kind, &v.State, &v.Value); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// Register exports the snapshot as observable gauges through the configured
// OpenTelemetry meter provider (a no-op without an exporter).
func Register(pool *pgxpool.Pool) (metric.Registration, error) {
	meter := otel.Meter("property-manager-service")
	values, err := meter.Float64ObservableGauge("pm_operational_observation", metric.WithDescription("Local count or age in seconds, identified by family, kind and state"))
	if err != nil {
		return nil, err
	}
	available, err := meter.Int64ObservableGauge("pm_operational_observation_available", metric.WithDescription("1 only when the local snapshot could be read"))
	if err != nil {
		return nil, err
	}
	return meter.RegisterCallback(func(ctx context.Context, o metric.Observer) error {
		qctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		snapshot, err := Snapshot(qctx, pool)
		if err != nil {
			o.ObserveInt64(available, 0)
			return nil
		}
		o.ObserveInt64(available, 1)
		for _, v := range snapshot {
			o.ObserveFloat64(values, v.Value, metric.WithAttributes(attribute.String("family", v.Family), attribute.String("kind", v.Kind), attribute.String("state", v.State)))
		}
		return nil
	}, values, available)
}
