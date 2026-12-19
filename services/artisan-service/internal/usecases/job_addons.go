package usecases

import (
	"context"
	"slices"
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

type jobAddon struct {
	Name    string                `json:"name"`
	Minutes int                   `json:"additional_minutes"`
	Lines   []domainkit.QuoteItem `json:"lines"`
}

// Materialize each permitted selection before acceptance. The client
// chooses a whole signed option. It never sets a surcharge or combines
// lines after the customer and provider agree to the work.
func addonOptions(ctx context.Context, tx pgx.Tx, j domainkit.JobRequest, base domainkit.JobEstimate, extras []jobAddon) ([]domainkit.JobEstimate, *ids.ID, error) {
	invalid := apperrors.InvalidRequest("Choose at most two distinct service add-ons with itemized labour or consumables.")
	if len(extras) == 0 || len(extras) > 2 || j.Demand.Urgent != nil || base.Milestone != "" {
		return nil, nil, invalid
	}
	var direct bool
	if e := tx.QueryRow(ctx, `SELECT buyer_ref<>id FROM artisan_job_requests WHERE id=$1`, j.ID).Scan(&direct); e != nil {
		return nil, nil, e
	}
	if !direct {
		return nil, nil, invalid
	}
	if _, e := estimateTotal(base); e != nil {
		return nil, nil, e
	}
	seen := map[string]bool{}
	key := func(line domainkit.QuoteItem) string {
		return line.Kind + ":" + strings.ToLower(strings.TrimSpace(line.Description))
	}
	for _, line := range base.Lines {
		seen[key(line)] = true
	}
	names := slices.Clone(base.Steps)
	for _, x := range extras {
		names = append(names, x.Name)
		if !validStepNames(names) || directContact.MatchString(x.Name) || x.Minutes < 0 || x.Minutes > 10080 || len(x.Lines) < 1 || len(x.Lines) > 10 {
			return nil, nil, invalid
		}
		for _, line := range x.Lines {
			if seen[key(line)] || (line.Kind != "LABOUR" && line.Kind != "MATERIAL") || directContact.MatchString(line.Description) {
				return nil, nil, invalid
			}
			seen[key(line)] = true
		}
	}
	out := []domainkit.JobEstimate{base}
	for mask := 1; mask < 1<<len(extras); mask++ {
		q := base
		q.Lines = slices.Clone(base.Lines)
		q.Steps = slices.Clone(base.Steps)
		for i, x := range extras {
			if mask&(1<<i) != 0 {
				q.Duration += x.Minutes
				q.Lines = append(q.Lines, x.Lines...)
				q.Steps = append(q.Steps, x.Name)
			}
		}
		if _, e := estimateTotal(q); e != nil {
			return nil, nil, e
		}
		out = append(out, q)
	}
	group := ids.New()
	return out, &group, nil
}
