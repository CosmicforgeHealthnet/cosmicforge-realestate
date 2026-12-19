package usecases

import (
	"context"
	"slices"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

func fixedVisit(offer domainkit.PublicService, repeat bool) bool {
	if offer.Assessment || offer.Duration <= 0 || offer.Rate <= 0 || offer.Crew > 20 {
		return false
	}
	if offer.Mode == "RECURRING" {
		return repeat && (offer.Model == "FIXED" || offer.Model == "RECURRING")
	}
	return offer.Mode == "BOOKING" && offer.Model == "FIXED"
}

func recordSlotRoster(ctx context.Context, tx pgx.Tx, slot domainkit.ServiceSlot, service domainkit.PublicService, workspace ids.ID, shifts []ids.ID) error {
	if len(shifts) != service.Crew || len(shifts) < 2 || len(shifts) > 20 {
		return workerChanged()
	}
	var category string
	err := tx.QueryRow(ctx, `SELECT c.category_key FROM artisan_service_reviews v
 JOIN provider_category_verification_cases c ON c.id=v.category_case_id
 JOIN provider_workspaces w ON w.id=c.workspace_id AND w.legal_type='BUSINESS'
 WHERE v.service_id=$1 AND v.version=$2 AND w.id=$3`, service.ID, service.Version, workspace).Scan(&category)
	if err == pgx.ErrNoRows {
		return workerChanged()
	}
	if err != nil {
		return err
	}
	job := crewJob{Slot: slot.ID, Workspace: workspace, Start: slot.Start, End: slot.End, Region: slot.Region, Category: category, Required: len(shifts)}
	if _, err = crewCandidates(ctx, tx, shifts, job, true); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO artisan_slot_rosters(slot_id,position,shift_id)
 SELECT $1,n,id FROM unnest($2::uuid[]) WITH ORDINALITY AS roster(id,n)`, slot.ID, shifts)
	return err
}

type scheduledRoster struct {
	Booking, Owner ids.ID
	Job            crewJob
	Shifts         []ids.ID
	Workers        []workerCheck
}

// Preflight the complete series without holding a transaction while checking
// identity, licence and any mandatory employee cover. Recheck the latest
// required date for each distinct worker, including future occurrences.
func (s *svc) reviewSlotRosters(ctx context.Context, booking, buyer ids.ID) ([]scheduledRoster, error) {
	rows, err := s.rt.Pool.Query(ctx, `SELECT b.id,t.worker_id,t.id,s.workspace_id,t.region,c.category_key,t.starts_at,t.ends_at,
 (b.snapshot->'service'->>'crew_size')::int,ARRAY(SELECT shift_id FROM artisan_slot_rosters r WHERE r.slot_id=t.id ORDER BY position)
 FROM artisan_service_bookings b JOIN artisan_service_slots t ON t.id=b.slot_id JOIN artisan_services s ON s.id=t.service_id
 JOIN artisan_service_reviews v ON v.service_id=s.id AND v.version=t.service_version
 JOIN provider_category_verification_cases c ON c.id=v.category_case_id
 WHERE (b.id=$1 OR b.contract_id=$1) AND b.buyer_ref=$2 AND b.state='HELD'
 AND (b.snapshot->'service'->>'crew_size')::int>1 ORDER BY t.starts_at,t.id`, booking, buyer)
	if err != nil {
		return nil, err
	}
	plans, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (scheduledRoster, error) {
		var p scheduledRoster
		j := &p.Job
		e := row.Scan(&p.Booking, &p.Owner, &j.Slot, &j.Workspace, &j.Region, &j.Category, &j.Start, &j.End, &j.Required, &p.Shifts)
		return p, e
	})
	if err != nil {
		return nil, err
	}
	checked := map[ids.ID]time.Time{}
	for i := len(plans) - 1; i >= 0; i-- {
		p := &plans[i]
		if len(p.Shifts) != p.Job.Required {
			return nil, workerChanged()
		}
		if p.Workers, err = crewCandidates(ctx, s.rt.Pool, p.Shifts, p.Job, false); err != nil {
			return nil, err
		}
		if err = s.crewCover(ctx, p.Booking, p.Workers, p.Job.End); err != nil {
			return nil, err
		}
		for _, q := range p.Workers {
			if !checked[q.ID].Before(p.Job.End) {
				continue
			}
			if _, err = s.verifyWorker(ctx, q, p.Job.End); err != nil {
				return nil, err
			}
			checked[q.ID] = p.Job.End
		}
	}
	return plans, nil
}

func assignSlotRosters(ctx context.Context, tx pgx.Tx, b domainkit.Booking, plans []scheduledRoster) error {
	if b.Terms.Service.Crew <= 1 {
		return nil
	}
	count := 1
	if b.Terms.Slot.Schedule != nil {
		count = b.Terms.Slot.Schedule.Count
	}
	if len(plans) != count || len(plans) == 0 || plans[0].Booking != b.ID {
		return workerChanged()
	}
	for _, p := range plans {
		if p.Job.Required != b.Terms.Service.Crew {
			return workerChanged()
		}
		live, err := crewCandidates(ctx, tx, p.Shifts, p.Job, true)
		if err != nil {
			return err
		}
		if !slices.Equal(live, p.Workers) {
			return workerChanged()
		}
		if err = insertCrew(ctx, tx, p.Booking, p.Owner, p.Job, p.Shifts); err != nil {
			return err
		}
	}
	return nil
}
