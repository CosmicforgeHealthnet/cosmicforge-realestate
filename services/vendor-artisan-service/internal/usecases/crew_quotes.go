package usecases

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

// A quote commits to headcount and pricing. Its shift roster stays private.
// Only the accepted revision can consume capacity, under the shift locks.
type proposedCrew struct {
	quote   ids.ID
	job     crewJob
	shifts  []ids.ID
	workers []workerCheck
}

func quotedJob(ctx context.Context, db querier, q domainkit.JobQuote) (crewJob, error) {
	j := crewJob{Start: q.Start, End: q.Start.Add(time.Duration(q.Duration) * time.Minute), Region: q.Demand.Region, Required: q.CrewSize}
	e := db.QueryRow(ctx, `SELECT s.workspace_id,c.category_key FROM artisan_services s
 JOIN provider_workspaces w ON w.id=s.workspace_id AND w.legal_type='BUSINESS'
 JOIN artisan_service_reviews v ON v.service_id=s.id AND v.version=$2
 JOIN provider_category_verification_cases c ON c.id=v.category_case_id WHERE s.id=$1`, q.Demand.Service, q.Demand.Revision).Scan(&j.Workspace, &j.Category)
	if errors.Is(e, pgx.ErrNoRows) {
		e = workerChanged()
	}
	return j, e
}

func (s *svc) reviewQuotedCrew(ctx context.Context, q domainkit.JobQuote) (proposedCrew, error) {
	p := proposedCrew{quote: q.ID}
	var e error
	p.job, e = quotedJob(ctx, s.rt.Pool, q)
	if e != nil {
		return p, e
	}
	rows, e := s.rt.Pool.Query(ctx, "SELECT shift_id FROM artisan_quoted_shifts WHERE quote_id=$1 ORDER BY position", q.ID)
	if e != nil {
		return p, e
	}
	p.shifts, e = pgx.CollectRows(rows, pgx.RowTo[ids.ID])
	if e != nil {
		return p, e
	}
	if len(p.shifts) != q.CrewSize {
		return p, workerChanged()
	}
	p.workers, e = crewCandidates(ctx, s.rt.Pool, p.shifts, p.job, false)
	if e != nil {
		return p, e
	}
	for _, w := range p.workers {
		if _, e = s.verifyWorker(ctx, w, p.job.End); e != nil {
			return p, e
		}
	}
	return p, nil
}
func (p proposedCrew) assign(ctx context.Context, tx pgx.Tx, q domainkit.JobQuote, booking, owner, slot ids.ID, required int) error {
	if p.quote != q.ID || len(p.shifts) != q.CrewSize || required > 1 && q.CrewSize != required {
		return workerChanged()
	}
	live, e := crewCandidates(ctx, tx, p.shifts, p.job, true)
	if e != nil {
		return e
	}
	if !slices.Equal(live, p.workers) {
		return workerChanged()
	}
	p.job.Slot = slot
	return insertCrew(ctx, tx, booking, owner, p.job, p.shifts)
}
