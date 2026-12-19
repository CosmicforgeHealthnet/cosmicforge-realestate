package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	"github.com/jackc/pgx/v5"
)

func (s *svc) requestReport(w http.ResponseWriter, r *http.Request) {
	var in reportFilters
	s.rt.Command(w, r, "report.export", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if e := in.normalize(s.rt.Now().UTC()); e != nil {
			return domainkit.Change{}, e
		}
		if e := requireStaffStepUp(ctx, tx); e != nil {
			return domainkit.Change{}, e
		}
		actor := domainkit.ActorID(ctx)
		if _, e := authorizeReport(ctx, tx, actor, &in); e != nil {
			return domainkit.Change{}, e
		}
		p, _ := serviceauth.PrincipalFrom(ctx)
		id := ids.New()
		var until time.Time
		e := tx.QueryRow(ctx, `INSERT INTO provider_report_requests(id,workspace_id,actor_id,session_id,filters)
 VALUES($1,$2,$3,$4,$5) RETURNING valid_until`, id, in.Workspace, actor, p.Delegation.ActorSessionID, in).Scan(&until)
		return domainkit.Change{Status: 201, Body: map[string]any{"id": id, "valid_until": until}, Audit: &audit.Event{Action: "report.export", TargetType: "report", TargetID: id}}, e
	})
}

func reportStillAllowed(ctx context.Context, tx pgx.Tx, actor ids.ID, f reportFilters) error {
	branch := f.Warehouse
	_, e := authorizeReport(ctx, tx, actor, &f)
	if e == nil && branch == nil && f.Warehouse != nil {
		return reportForbidden()
	}
	return e
}

func (s *svc) readReport(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var out json.RawMessage
	var f reportFilters
	e = database.WithTx(r.Context(), s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		actor := domainkit.ActorID(ctx)
		if e := requireStaffStepUp(ctx, tx); e != nil {
			return e
		}
		p, _ := serviceauth.PrincipalFrom(ctx)
		e := tx.QueryRow(ctx, `SELECT filters,snapshot FROM provider_report_requests WHERE id=$1 AND actor_id=$2 AND session_id=$3 AND state<>'DENIED' AND valid_until>clock_timestamp() FOR SHARE`, id, actor, p.Delegation.ActorSessionID).Scan(&f, &out)
		if errors.Is(e, pgx.ErrNoRows) {
			return apperrors.NotFound("REPORT_NOT_FOUND", "No matching report is available.")
		}
		if e != nil {
			return e
		}
		if e = reportStillAllowed(ctx, tx, actor, f); e != nil {
			return e
		}
		_, e = s.rt.Audit.Record(ctx, tx, audit.Event{Action: "report.read", TargetType: "report", TargetID: id})
		return e
	})
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	if len(out) == 0 {
		domainkit.Data(w, 200, map[string]string{"state": "PENDING"})
		return
	}
	w.Header().Set("Content-Disposition", "attachment; filename=analytics.json")
	domainkit.Data(w, 200, map[string]any{"filters": f, "metrics": out, "time_zone": "UTC"})
}

func deniedReport(e error) bool {
	var app *apperrors.Error
	return errors.As(e, &app) && app.Status == 403
}

func (s *svc) buildReports(ctx context.Context) error {
	return database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		if _, e := tx.Exec(ctx, `DELETE FROM provider_report_requests WHERE id IN (SELECT id FROM provider_report_requests WHERE valid_until<=now() ORDER BY valid_until LIMIT 200 FOR UPDATE SKIP LOCKED)`); e != nil {
			return e
		}
		rows, e := tx.Query(ctx, `SELECT id,actor_id,filters FROM provider_report_requests WHERE valid_until>now() AND state='PENDING' ORDER BY id LIMIT 5 FOR UPDATE SKIP LOCKED`)
		if e != nil {
			return e
		}
		type task struct {
			ID, Actor ids.ID
			Filters   reportFilters
		}
		batch, e := pgx.CollectRows(rows, pgx.RowToStructByPos[task])
		if e != nil {
			return e
		}
		for _, item := range batch {
			if e = reportStillAllowed(ctx, tx, item.Actor, item.Filters); e != nil {
				if !deniedReport(e) {
					return e
				}
				if _, e = tx.Exec(ctx, "UPDATE provider_report_requests SET state='DENIED' WHERE id=$1", item.ID); e != nil {
					return e
				}
				continue
			}
			data, e := queryReport(ctx, tx, item.Filters)
			if e != nil {
				return e
			}
			if _, e = tx.Exec(ctx, "UPDATE provider_report_requests SET state='READY',snapshot=$2 WHERE id=$1", item.ID, data); e != nil {
				return e
			}
			if e = s.emit(ctx, tx, "artisan.report.ready.v1", "report", item.ID, map[string]any{"id": item.ID, "view": item.Filters.View}); e != nil {
				return e
			}
		}
		return nil
	})
}

// Refresh recently requested workspaces with a rolling reconciliation
// snapshot. Interactive views always query fresh, currently authorized data.
func (s *svc) refreshReports(ctx context.Context) error {
	return database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		if _, e := tx.Exec(ctx, `DELETE FROM provider_metric_projections
 WHERE workspace_id IN (SELECT workspace_id FROM provider_metric_projections WHERE requested_at<now()-interval '24 hours'
 ORDER BY requested_at,workspace_id LIMIT 100 FOR UPDATE SKIP LOCKED)`); e != nil {
			return e
		}
		// Invalidations belong to active dashboards only. Orphans can remain
		// after authorization loss or a concurrent expiry until this bounded cleanup.
		if _, e := tx.Exec(ctx, `DELETE FROM provider_metric_invalidations WHERE event_id IN
 (SELECT event_id FROM provider_metric_invalidations WHERE created_at<now()-interval '24 hours' ORDER BY created_at LIMIT 500 FOR UPDATE SKIP LOCKED)`); e != nil {
			return e
		}
		rows, e := tx.Query(ctx, `SELECT p.workspace_id,w.created_by,p.revision FROM provider_metric_projections p JOIN provider_workspaces w ON w.id=p.workspace_id
 WHERE p.next_build<=now() OR EXISTS(SELECT FROM provider_metric_invalidations i WHERE i.workspace_id=p.workspace_id)
 ORDER BY p.next_build,p.workspace_id LIMIT 3 FOR UPDATE OF p SKIP LOCKED`)
		if e != nil {
			return e
		}
		type item struct {
			ID, Owner ids.ID
			Revision  int64
		}
		batch, e := pgx.CollectRows(rows, pgx.RowToStructByPos[item])
		if e != nil {
			return e
		}
		for _, job := range batch {
			// Consume only visible events before reading authoritative metrics.
			// Anything committed later stays queued. A failed rebuild rolls both back.
			if _, e = tx.Exec(ctx, "DELETE FROM provider_metric_invalidations WHERE workspace_id=$1", job.ID); e != nil {
				return e
			}
			f := reportFilters{Workspace: job.ID}
			if e = f.normalize(s.rt.Now().UTC()); e != nil {
				return e
			}
			access, e := authorizeReport(ctx, tx, job.Owner, &f)
			if e != nil {
				if !deniedReport(e) {
					return e
				}
				if _, e = tx.Exec(ctx, "DELETE FROM provider_metric_projections WHERE workspace_id=$1", job.ID); e != nil {
					return e
				}
				continue
			}
			if len(access.Allowed) == 3 {
				f.View = "ALL"
			}
			metrics, e := queryReport(ctx, tx, f)
			if e != nil {
				return e
			}
			if _, e = tx.Exec(ctx, `UPDATE provider_metric_projections SET as_of=now(),revision=revision+1,next_build=now()+interval '5 minutes',
 snapshot=jsonb_build_object('filters',$2::jsonb,'metrics',$3::jsonb) WHERE workspace_id=$1`, job.ID, f, metrics); e != nil {
				return e
			}
			if e = s.emit(ctx, tx, "artisan.metric_projection.updated.v1", "workspace", job.ID, map[string]any{"id": job.ID, "version": job.Revision + 1}); e != nil {
				return e
			}
		}
		return nil
	})
}
