package usecases

import (
	"context"
	"encoding/json"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

type installationRoster struct {
	scheduledRoster
	CategoryCase  ids.ID
	RequiresCover bool
}

type rosterReader interface {
	querier
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

func readInstallationRoster(ctx context.Context, db rosterReader, slot ids.ID, service domainkit.PublicService, lock bool) (installationRoster, error) {
	var p installationRoster
	sql := `SELECT t.worker_id,t.id,s.workspace_id,t.region,c.category_key,t.starts_at,t.ends_at,
 c.id,coalesce(policy.policy->'required_cover' ? 'EMPLOYEE',false),
 ARRAY(SELECT shift_id FROM artisan_slot_rosters r WHERE r.slot_id=t.id ORDER BY position)
 FROM artisan_service_slots t JOIN artisan_services s ON s.id=t.service_id
 JOIN provider_workspaces w ON w.id=s.workspace_id AND w.legal_type='BUSINESS' AND w.created_by=t.worker_id AND w.closed_at IS NULL
 JOIN artisan_service_reviews v ON v.service_id=t.service_id AND v.version=t.service_version
 JOIN provider_category_verification_cases c ON c.id=v.category_case_id AND c.workspace_id=w.id
 JOIN provider_publication_policies policy ON policy.id=v.policy_id
 WHERE t.id=$1 AND s.id=$2 AND t.service_version=$3 AND t.series_id IS NULL AND t.closed_at IS NULL AND t.starts_at>now()`
	if lock {
		sql += " FOR UPDATE OF t FOR SHARE OF w,v,policy"
	}
	j := &p.Job
	err := db.QueryRow(ctx, sql, slot, service.ID, service.Version).Scan(&p.Owner, &j.Slot, &j.Workspace, &j.Region, &j.Category, &j.Start, &j.End, &p.CategoryCase, &p.RequiresCover, &p.Shifts)
	if err != nil {
		return p, mixedError(err)
	}
	j.Start, j.End = j.Start.UTC(), j.End.UTC()
	j.Required = service.Crew
	if len(p.Shifts) != service.Crew || service.Crew < 2 || service.Crew > 20 {
		return p, workerChanged()
	}
	p.Workers, err = crewCandidates(ctx, db, p.Shifts, p.Job, lock)
	if err != nil {
		return p, err
	}
	seen := map[ids.ID]bool{}
	for _, w := range p.Workers {
		if seen[w.Worker] {
			return p, workerChanged()
		}
		seen[w.Worker] = true
	}
	return p, nil
}

func (p installationRoster) digest() (string, error) {
	raw, e := json.Marshal(p)
	if e != nil {
		return "", e
	}
	return security.SHA256Hex(raw), nil
}

// Use the same signed worker and cover checks as normal service bookings.
// During quoting no booking exists, so the slot supplies the policy binding.
func (s *svc) reviewInstallationCrew(ctx context.Context, slot ids.ID, service domainkit.PublicService) (string, error) {
	p, e := readInstallationRoster(ctx, s.rt.Pool, slot, service, false)
	if e != nil {
		return "", e
	}
	for _, w := range p.Workers {
		if _, e = s.verifyWorker(ctx, w, p.Job.End); e != nil {
			return "", e
		}
		if p.RequiresCover {
			until, e := s.activeCover(ctx, p.CategoryCase, "EMPLOYEE", &w.Member)
			if e != nil {
				return "", e
			}
			if !until.After(p.Job.End) {
				return "", coverRequired()
			}
		}
	}
	return p.digest()
}

func compareInstallationCrew(ctx context.Context, db querier, q domainkit.CommerceQuote, digest string) error {
	var ok bool
	err := db.QueryRow(ctx, `SELECT true FROM provider_package_crews
 WHERE quote_id=$1 AND slot_id=$2 AND crew_size=$3 AND roster_digest=$4`, q.ID, q.Visit.Terms.Slot.ID, q.Visit.Terms.Service.Crew, digest).Scan(&ok)
	return mixedError(err)
}

func lockInstallationCrew(ctx context.Context, tx pgx.Tx, q domainkit.CommerceQuote) (installationRoster, error) {
	p, e := readInstallationRoster(ctx, tx, q.Visit.Terms.Slot.ID, q.Visit.Terms.Service, true)
	if e != nil {
		return p, e
	}
	digest, e := p.digest()
	if e != nil {
		return p, e
	}
	return p, compareInstallationCrew(ctx, tx, q, digest)
}
