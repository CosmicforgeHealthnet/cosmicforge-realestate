package usecases

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
)

type sweepStep struct {
	name string
	run  func(context.Context) error
}

// The shared runtime holds the worker lease. Individual operations own their
// transaction and retry policy. Keep only the outcome and duration here.
// Never store a downstream response, error message or business identifier.
func (s *svc) runSweepSteps(ctx context.Context, steps []sweepStep) error {
	var failures []error
	names := make([]string, 0, len(steps))
	failed := make([]bool, 0, len(steps))
	elapsed := make([]int64, 0, len(steps))
	for _, step := range steps {
		if ctx.Err() != nil {
			return errors.Join(append(failures, ctx.Err())...)
		}
		start := time.Now()
		err := step.run(ctx)
		elapsed = append(elapsed, time.Since(start).Milliseconds())
		names = append(names, step.name)
		failed = append(failed, err != nil)
		if err != nil {
			failures = append(failures, err)
		}
	}
	_, err := s.rt.Pool.Exec(ctx, `INSERT INTO provider_sweep_observations AS o(operation,attempts,failures,consecutive_failures,elapsed_ms,observed_at,last_success_at,last_failure_at)
 SELECT op,1,bad::int,bad::int,ms,statement_timestamp(),
 CASE WHEN NOT bad THEN statement_timestamp() END,CASE WHEN bad THEN statement_timestamp() END
 FROM unnest($1::text[],$2::boolean[],$3::bigint[]) AS input(op,bad,ms) ORDER BY op
 ON CONFLICT(operation) DO UPDATE SET attempts=o.attempts+1,failures=o.failures+excluded.failures,
 consecutive_failures=CASE WHEN excluded.failures=0 THEN 0 ELSE o.consecutive_failures+1 END,
 observed_at=excluded.observed_at,elapsed_ms=excluded.elapsed_ms,
 last_success_at=coalesce(excluded.last_success_at,o.last_success_at),
 last_failure_at=coalesce(excluded.last_failure_at,o.last_failure_at)`, names, failed, elapsed)
	return errors.Join(append(failures, err)...)
}

func (s *svc) workerObservations(w http.ResponseWriter, r *http.Request) {
	rows, err := s.rt.Pool.Query(r.Context(), `SELECT operation,attempts,failures,consecutive_failures,elapsed_ms,observed_at,last_success_at,last_failure_at FROM provider_sweep_observations ORDER BY operation`)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	defer rows.Close()
	items := []domainkit.SweepObservation{}
	for rows.Next() {
		var item domainkit.SweepObservation
		if err = rows.Scan(&item.Operation, &item.Attempts, &item.Failures, &item.Consecutive, &item.Elapsed, &item.Observed, &item.LastSuccess, &item.LastFailure); err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, http.StatusOK, map[string]any{"items": items})
}
