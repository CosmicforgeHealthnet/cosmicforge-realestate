package usecases

import (
	"context"
	"encoding/json"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

// A revision may offer mutually exclusive estimates. Keep the primary
// first in newest-first reads, preserving the original single-quote API.
func quoteOptions(ctx context.Context, tx pgx.Tx, j domainkit.JobRequest, primary domainkit.JobEstimate, others []domainkit.JobEstimate) ([]domainkit.JobEstimate, *ids.ID, error) {
	estimates := []domainkit.JobEstimate{primary}
	if len(others) == 0 {
		return estimates, nil, nil
	}
	if j.Demand.Urgent != nil || len(others) > 2 {
		return nil, nil, apperrors.InvalidRequest("Choose at most two alternatives on a standard customer request.")
	}
	var direct bool
	if err := tx.QueryRow(ctx, `SELECT buyer_ref<>id FROM artisan_job_requests WHERE id=$1`, j.ID).Scan(&direct); err != nil {
		return nil, nil, err
	}
	if !direct {
		return nil, nil, apperrors.InvalidRequest("Submit a single estimate for a governed source request.")
	}
	estimates = append(estimates, others...)
	seen := map[string]bool{}
	for _, q := range estimates {
		if !q.Until.Equal(primary.Until) {
			return nil, nil, apperrors.InvalidRequest("All options must have the same acceptance deadline.")
		}
		q.Start, q.Until = q.Start.UTC(), q.Until.UTC()
		raw, err := json.Marshal(q)
		if err != nil {
			return nil, nil, err
		}
		if seen[string(raw)] {
			return nil, nil, apperrors.InvalidRequest("Use distinct alternatives.")
		}
		seen[string(raw)] = true
	}
	group := ids.New()
	return estimates, &group, nil
}
