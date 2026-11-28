package domainkit

import (
	"context"
	"hash/fnv"
)

// Leased runs fn only while this replica holds the named lease, a Postgres
// session advisory lock on a dedicated pooled connection. Another replica
// that asks for the same lease meanwhile skips (false, nil) instead of
// running the same work twice. The lease is released when fn returns, and by
// Postgres when the holder's connection ends, so a crashed replica never
// keeps it.
func (rt *Runtime) Leased(ctx context.Context, name string, fn func(context.Context) error) (bool, error) {
	conn, err := rt.Pool.Acquire(ctx)
	if err != nil {
		return false, err
	}
	defer conn.Release()
	key := leaseKey(string(rt.Cfg.Service) + ":" + name)
	var held bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock($1)`, key).Scan(&held); err != nil {
		return false, err
	}
	if !held {
		return false, nil
	}
	defer func() { _, _ = conn.Exec(context.WithoutCancel(ctx), `SELECT pg_advisory_unlock($1)`, key) }()
	return true, fn(ctx)
}

func leaseKey(name string) int64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(name))
	return int64(h.Sum64())
}
