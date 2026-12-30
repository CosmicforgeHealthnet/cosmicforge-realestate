// Package vitals exports what a service can say about its own condition:
// events and sign-in codes, database sessions, connections and memory, and the
// counts that the service adds itself. Every service uses the same metric
// names, so that one set of alert rules covers all of them.
//
// Labels are fixed words. A person, an account, an amount or a message is never
// exported. A snapshot that cannot be read is reported as unavailable, never as
// zeros.
package vitals

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

const (
	// readTime bounds the read of one database.
	readTime = 3 * time.Second
	// keepTime is how long a snapshot serves, whatever the export interval is.
	keepTime = 25 * time.Second
)

// Measure is one query of a service. It returns family, kind, state (text) and
// value (float8). ":hour" and ":day" stand for the smallest time-ordered ID of
// the last hour and the last 24 hours, so that recent rows are found through the
// primary key.
type Measure string

// Source is one database of a process.
type Source struct {
	// Database is the word that tells the databases of one process apart.
	Database string
	Pool     *pgxpool.Pool
	// Measures are read beside the ones that every database has.
	Measures []Measure
	// ConnectionsOnly leaves the tables to the worker, so that they are read once.
	ConnectionsOnly bool
}

// Observation is one measured value.
type Observation struct {
	Family, Kind, State string
	Value               float64
}

// common are the measures of every database that has the table.
var common = []struct {
	table string
	sql   Measure
}{
	{"outbox_events", `SELECT 'events','outbox_dead','DEAD',count(*)::float8 FROM outbox_events WHERE published_at IS NULL AND dead_at IS NOT NULL
 UNION ALL SELECT 'events','outbox_waiting','PENDING',count(*)::float8 FROM outbox_events WHERE published_at IS NULL AND dead_at IS NULL
 UNION ALL SELECT 'events','outbox_oldest_seconds','PENDING',coalesce(extract(epoch FROM now()-min(occurred_at)),0)::float8 FROM outbox_events WHERE published_at IS NULL AND dead_at IS NULL`},
	{"sign_in_codes", `SELECT 'sign_in','codes_1h','SENT',count(*)::float8 FROM sign_in_codes WHERE id>':hour'::uuid
 UNION ALL SELECT 'sign_in','codes_1h','WRONG_5_TIMES',count(*)::float8 FROM sign_in_codes WHERE id>':hour'::uuid AND attempts>=5`},
	{"ownesto_profiles", `SELECT 'linking','reports_oldest_seconds','PENDING',coalesce(extract(epoch FROM now()-min(updated_at)),0)::float8 FROM ownesto_profiles WHERE synced_revision<revision`},
	{"", `SELECT 'database','lock_waiters','WAITING',count(*)::float8 FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock'
 UNION ALL SELECT 'database','oldest_transaction_seconds','OPEN',greatest(coalesce(extract(epoch FROM now()-min(xact_start)),0),0)::float8 FROM pg_stat_activity WHERE datname=current_database() AND pid<>pg_backend_pid() AND backend_type='client backend'
 UNION ALL SELECT 'database','server_connections_ratio','USED',(SELECT sum(numbackends) FROM pg_stat_database)::float8/current_setting('max_connections')::float8
 UNION ALL SELECT 'database','deadlocks_total','ALL',deadlocks::float8 FROM pg_stat_database WHERE datname=current_database()
 UNION ALL SELECT 'database','size_bytes','ALL',pg_database_size(current_database())::float8`},
}

// since is the smallest UUIDv7 of a moment.
func since(t time.Time) string {
	h := fmt.Sprintf("%012x", t.UnixMilli())
	return h[:8] + "-" + h[8:] + "-7000-8000-000000000000"
}

// Snapshot reads the measures of one source.
func Snapshot(ctx context.Context, s Source) ([]Observation, error) {
	if s.Pool == nil {
		return nil, errors.New("vitals: no database")
	}
	all := s.Measures
	for _, c := range common {
		if c.table != "" {
			var there bool
			if err := s.Pool.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, c.table).Scan(&there); err != nil {
				return nil, err
			}
			if !there {
				continue
			}
		}
		all = append(all[:len(all):len(all)], c.sql)
	}
	now := time.Now()
	windows := strings.NewReplacer(":hour", since(now.Add(-time.Hour)), ":day", since(now.Add(-24*time.Hour)))
	var out []Observation
	for _, m := range all {
		rows, err := s.Pool.Query(ctx, windows.Replace(string(m)))
		if err != nil {
			return nil, err
		}
		list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Observation])
		if err != nil {
			return nil, err
		}
		out = append(out, list...)
	}
	return out, nil
}

// kept is the last snapshot of a source. Exporters may ask at any pace.
type kept struct {
	Source
	mu   sync.Mutex
	at   time.Time
	list []Observation
	err  error
}

func (k *kept) read(ctx context.Context) ([]Observation, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if !k.at.IsZero() && time.Since(k.at) < keepTime {
		return k.list, k.err
	}
	ctx, stop := context.WithTimeout(ctx, readTime)
	defer stop()
	k.list, k.err = Snapshot(ctx, k.Source)
	k.at = time.Now()
	return k.list, k.err
}

var started = time.Now()

// Register exports the vital signs of this process and its databases through
// the configured meter provider. Unregister before closing the pools.
func Register(sources ...Source) (metric.Registration, error) {
	m := otel.Meter("vitals")
	var errs []error
	float := func(name, unit, about string) metric.Float64ObservableGauge {
		g, err := m.Float64ObservableGauge(name, metric.WithDescription(about), metric.WithUnit(unit))
		errs = append(errs, err)
		return g
	}
	values := float("cf_observation", "", "Count or age in seconds by database, family, kind and state")
	readable := float("cf_observation_available", "", "1 only when the snapshot of the database was read")
	pools := float("cf_database_pool_connections", "", "Connections of this process by state")
	memory := float("cf_process_memory_bytes", "", "Memory that the Go runtime holds")
	routines := float("cf_process_goroutines", "", "Goroutines")
	start := float("cf_process_start_time_seconds", "", "Start of the process, Unix time")
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	list := make([]*kept, len(sources))
	for i, s := range sources {
		if s.Pool == nil || s.Database == "" {
			return nil, errors.New("vitals: name each database and give its pool")
		}
		list[i] = &kept{Source: s}
	}
	return m.RegisterCallback(func(ctx context.Context, o metric.Observer) error {
		var mem runtime.MemStats
		runtime.ReadMemStats(&mem)
		o.ObserveFloat64(memory, float64(mem.Sys-mem.HeapReleased))
		o.ObserveFloat64(routines, float64(runtime.NumGoroutine()))
		o.ObserveFloat64(start, float64(started.UnixMilli())/1000)
		for _, k := range list {
			db := attribute.String("database", k.Database)
			st := k.Pool.Stat()
			for state, n := range map[string]int32{"ACQUIRED": st.AcquiredConns(), "IDLE": st.IdleConns(), "MAXIMUM": st.MaxConns()} {
				o.ObserveFloat64(pools, float64(n), metric.WithAttributes(db, attribute.String("state", state)))
			}
			if k.ConnectionsOnly {
				continue
			}
			seen, err := k.read(ctx)
			if err != nil {
				o.ObserveFloat64(readable, 0, metric.WithAttributes(db))
				continue
			}
			o.ObserveFloat64(readable, 1, metric.WithAttributes(db))
			for _, v := range seen {
				o.ObserveFloat64(values, v.Value, metric.WithAttributes(db, attribute.String("family", v.Family), attribute.String("kind", v.Kind), attribute.String("state", v.State)))
			}
		}
		return nil
	}, values, readable, pools, memory, routines, start)
}
