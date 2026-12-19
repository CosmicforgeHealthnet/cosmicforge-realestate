package usecases

import (
	"context"
	"errors"
	"net/url"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

type supplyObservation struct {
	id       ids.ID
	schedule domainkit.ProjectSchedule
}

// Lease before calling another service. A slow response cannot overwrite a
// newer poll, an inspector's revision or a final handover.
func (s *svc) reconcileProjects(ctx context.Context) error {
	lease := ids.New()
	rows, err := s.rt.Pool.Query(ctx, `WITH due AS (
 SELECT q.id,b.schedule FROM professional_supply_observations q
 JOIN professional_supply_contracts c ON c.id=q.contract_id AND c.boq_version=q.revision AND c.state='APPROVED'
 JOIN professional_supply_boq b ON b.contract_id=q.contract_id AND b.revision=q.revision
 WHERE q.next_at<=clock_timestamp() AND q.state<>'EXPIRED'
 AND NOT EXISTS(SELECT FROM professional_supply_handovers h WHERE h.contract_id=c.id AND h.state='APPROVED')
 ORDER BY q.next_at,q.id LIMIT 6 FOR UPDATE OF q SKIP LOCKED)
 UPDATE professional_supply_observations q SET lease_id=$1,next_at=clock_timestamp()+interval '90 seconds'
 FROM due WHERE q.id=due.id RETURNING q.id,due.schedule`, lease)
	if err != nil {
		return err
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (supplyObservation, error) {
		var o supplyObservation
		e := row.Scan(&o.id, &o.schedule)
		return o, e
	})
	if err != nil {
		return err
	}
	for _, item := range items {
		request, cancel := context.WithTimeout(ctx, 4*time.Second)
		state, progress := s.pollProject(request, item.schedule)
		cancel()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err = s.saveProjectProgress(ctx, item.id, lease, state, progress); err != nil {
			return err
		}
	}
	return nil
}

func projectPollError(err error) string {
	var app *apperrors.Error
	if errors.As(err, &app) && (app.Status == 403 || app.Status == 404 || app.Status == 409) {
		return "AUTHORITY_CHANGED"
	}
	return "UNAVAILABLE"
}

func (s *svc) pollProject(ctx context.Context, p domainkit.ProjectSchedule) (string, *domainkit.ProjectProgress) {
	if !p.Grant.Expires.After(s.rt.Now()) {
		return "EXPIRED", nil
	}
	if !p.Valid(s.rt.Now()) {
		return "REVIEW", nil
	}
	g, e := s.projectGrant(ctx, p.Grant.Source, p.Grant.ID)
	if e != nil {
		return projectPollError(e), nil
	}
	if g.Digest != p.Grant.Digest {
		return "AUTHORITY_CHANGED", nil
	}
	if s.provider == nil {
		return "UNAVAILABLE", nil
	}
	// Provider calls the live signed schedule readback, which also verifies
	// credentials, design binding and source approval before serving the
	// counters. Never persist raw HTTP data or error messages.
	var env struct{ Data domainkit.ProjectProgress }
	e = s.provider.Do(ctx, httpx.Request{Method: "GET", Path: "/internal/v1/vendor-artisan/project-supply/contracts/" + g.Contract.String() + "/progress", Query: url.Values{"digest": {p.Digest}}}, &env)
	if e != nil {
		return projectPollError(httpx.ToAppError(e)), nil
	}
	state, ok := env.Data.Check(p)
	if !ok {
		return "REVIEW", nil
	}
	return state, &env.Data
}

func (s *svc) saveProjectProgress(ctx context.Context, id, lease ids.ID, state string, progress *domainkit.ProjectProgress) error {
	return database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		var current int64
		e := tx.QueryRow(ctx, `SELECT q.version FROM professional_supply_observations q JOIN professional_supply_contracts c
 ON c.id=q.contract_id AND c.boq_version=q.revision AND c.state='APPROVED'
 WHERE q.id=$1 AND q.lease_id=$2 AND NOT EXISTS(SELECT FROM professional_supply_handovers h WHERE h.contract_id=c.id AND h.state='APPROVED')
 FOR SHARE OF c FOR UPDATE OF q`, id, lease).Scan(&current)
		if errors.Is(e, pgx.ErrNoRows) {
			return nil
		}
		if e != nil {
			return e
		}
		var revision int64
		e = tx.QueryRow(ctx, `UPDATE professional_supply_observations
 SET state=$2,progress=$3::jsonb,observed_at=clock_timestamp(),lease_id=NULL,
 version=version+CASE WHEN state<>$2 OR progress IS DISTINCT FROM $3::jsonb THEN 1 ELSE 0 END,
 failures=CASE WHEN $2 IN ('UNAVAILABLE','AUTHORITY_CHANGED','REVIEW') THEN least(failures+1,6) ELSE 0 END,
 next_at=clock_timestamp()+interval '1 minute'*CASE WHEN $2 IN ('UNAVAILABLE','AUTHORITY_CHANGED','REVIEW') THEN least(1<<failures,60) ELSE 2 END
 WHERE id=$1 RETURNING version`, id, state, progress).Scan(&revision)
		if e != nil || revision == current {
			return e
		}
		if _, e = tx.Exec(ctx, `INSERT INTO professional_progress_history(observation_id,version,state,progress,observed_at)
 SELECT id,version,state,progress,observed_at FROM professional_supply_observations WHERE id=$1`, id); e != nil {
			return e
		}
		ev, e := s.rt.Event(ctx, "professional.project_progress.changed.v1", "project_progress", id, map[string]any{"id": id, "version": revision, "state": state})
		if e != nil {
			return e
		}
		return s.rt.Outbox.Add(ctx, tx, ev)
	})
}
