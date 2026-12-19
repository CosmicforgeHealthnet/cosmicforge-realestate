package usecases

import (
	"context"
	"net/http"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

type workforceRisk struct {
	Workspace, Owner, Qualification ids.ID
	Assignment                      *ids.ID
	Kind                            string
	Deadline                        time.Time
}

// The activity worker and the supervisor view share the same live readback.
// An old queued notice cannot follow a released, replaced or finished visit.
const workforceRiskMatch = `risk.workspace_id=wa.workspace_id AND risk.qualification_id=wa.qualification_id
 AND risk.assignment_id IS NOT DISTINCT FROM wa.assignment_id AND risk.kind=wa.kind AND risk.deadline=wa.deadline`
const workforceNoticeAuthority = ` AND NOT EXISTS(SELECT FROM artisan_workforce_alerts wa WHERE wa.event_id=n.event_id
 AND NOT EXISTS(SELECT FROM artisan_workforce_risks risk WHERE risk.owner_id=n.recipient_id AND ` + workforceRiskMatch + `))`

func (s *svc) workforceAlerts(w http.ResponseWriter, r *http.Request) {
	workspace, err := ids.ParseV7(r.URL.Query().Get("workspace_id"))
	if err != nil {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a workspace."))
		return
	}
	if err = businessOwner(r.Context(), s.rt.Pool, workspace, domainkit.ActorID(r.Context())); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	s.privatePage(w, r, `SELECT wa.id,jsonb_strip_nulls(jsonb_build_object('id',wa.id,'kind',wa.kind,'deadline',wa.deadline,
 'worker_name',q.worker_name,'category_key',q.category_key,'assignment_id',wa.assignment_id,'booking_id',ca.booking_id,
 'version',b.version,'created_at',wa.created_at))
 FROM artisan_workforce_alerts wa JOIN artisan_worker_checks q ON q.id=wa.qualification_id
 LEFT JOIN artisan_crew_assignments ca ON ca.id=wa.assignment_id
 LEFT JOIN artisan_service_bookings b ON b.id=ca.booking_id
 WHERE wa.workspace_id=$3 AND ($2::uuid IS NULL OR wa.id<$2)
 AND EXISTS(SELECT FROM artisan_workforce_risks risk WHERE risk.owner_id=$1 AND `+workforceRiskMatch+`)
 ORDER BY wa.id DESC LIMIT 51`, workspace)
}

func (s *svc) sweepWorkforce(ctx context.Context) error {
	return database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT risk.* FROM artisan_workforce_risks risk
 WHERE NOT EXISTS(SELECT FROM artisan_workforce_alerts wa WHERE `+workforceRiskMatch+`)
 ORDER BY risk.deadline,risk.qualification_id,risk.assignment_id LIMIT 50`)
		if err != nil {
			return err
		}
		risks, err := pgx.CollectRows(rows, pgx.RowToStructByPos[workforceRisk])
		if err != nil {
			return err
		}
		for _, risk := range risks {
			id := ids.New()
			ev, e := s.rt.Event(ctx, "artisan.workforce_alert.changed.v1", "workforce_alert", id, map[string]any{"id": id, "kind": risk.Kind})
			if e != nil {
				return e
			}
			tag, e := tx.Exec(ctx, `INSERT INTO artisan_workforce_alerts(id,event_id,workspace_id,qualification_id,assignment_id,kind,deadline)
 VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT DO NOTHING`, id, ev.EventID, risk.Workspace, risk.Qualification, risk.Assignment, risk.Kind, risk.Deadline)
			if e != nil {
				return e
			}
			if tag.RowsAffected() != 1 {
				continue
			}
			if e = s.rt.Outbox.Add(ctx, tx, ev); e != nil {
				return e
			}
			template, category := "artisan.provider_job", "TRANSACTIONAL"
			if risk.Assignment == nil {
				template, category = "artisan.provider_role", "ACCOUNT"
			}
			_, e = tx.Exec(ctx, `INSERT INTO provider_activity_notices(event_id,recipient_id,workspace_id,template_key,category,expires_at)
 VALUES($1,$2,$3,$4,$5,$6)`, ev.EventID, risk.Owner, risk.Workspace, template, category, risk.Deadline)
			if e != nil {
				return e
			}
		}
		return nil
	})
}
