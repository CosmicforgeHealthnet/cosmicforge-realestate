package usecases

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// Time off belongs to the individual. A company can only see availability
// offered to it, never another company's shifts or a reason for absence.
func (s *svc) workerLeave(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		ctx := r.Context()
		rows, err := s.rt.Pool.Query(ctx, `SELECT jsonb_build_object('id',id,'starts_at',starts_at,'ends_at',ends_at)
 FROM artisan_worker_leave WHERE worker_id=$1 AND cancelled_at IS NULL AND ends_at>clock_timestamp() ORDER BY starts_at,id LIMIT 100`, domainkit.ActorID(ctx))
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		list, err := pgx.CollectRows(rows, pgx.RowTo[json.RawMessage])
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		domainkit.Data(w, http.StatusOK, map[string]any{"items": list})
		return
	}
	var in struct {
		Start time.Time `json:"starts_at"`
		End   time.Time `json:"ends_at"`
	}
	s.rt.Command(w, r, "worker.leave", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		actor := domainkit.ActorID(ctx)
		start, end := in.Start.UTC().Truncate(time.Microsecond), in.End.UTC().Truncate(time.Microsecond)
		if !end.After(start) || !end.After(s.rt.Now()) || start.Before(s.rt.Now().Add(-24*time.Hour)) {
			return domainkit.Change{}, apperrors.InvalidRequest("Choose a current or future leave period with an end after its start.")
		}
		if _, err := tx.Exec(ctx, "SELECT id FROM domain_accounts WHERE id=$1 FOR UPDATE", actor); err != nil {
			return domainkit.Change{}, err
		}
		id := ids.New()
		tag, err := tx.Exec(ctx, `INSERT INTO artisan_worker_leave(id,worker_id,starts_at,ends_at)
 SELECT $1,$2,$3,$4 WHERE $4::timestamptz>clock_timestamp()
 AND (EXISTS(SELECT FROM provider_staff WHERE account_id=$2 AND state='ACTIVE' AND 'ARTISAN_FIELD'=ANY(permissions))
 OR EXISTS(SELECT FROM provider_workspace_memberships m JOIN provider_role_grants r ON r.workspace_id=m.workspace_id
 WHERE m.account_id=$2 AND m.membership='OWNER' AND r.role='ARTISAN' AND r.state='ACTIVE'))
 AND (SELECT count(*) FROM artisan_worker_leave WHERE worker_id=$2 AND cancelled_at IS NULL AND ends_at>clock_timestamp())<100
 AND NOT EXISTS(SELECT FROM artisan_worker_leave WHERE worker_id=$2 AND cancelled_at IS NULL AND starts_at<$4 AND ends_at>$3)
 AND NOT EXISTS(SELECT FROM artisan_service_slots WHERE worker_id=$2 AND closed_at IS NULL AND starts_at<$4 AND ends_at>$3)
 AND NOT EXISTS(SELECT FROM artisan_worker_shifts sh JOIN artisan_worker_checks q ON q.id=sh.qualification_id JOIN provider_staff g ON g.id=q.membership_id
 WHERE g.account_id=$2 AND g.state='ACTIVE' AND sh.withdrawn_at IS NULL AND sh.starts_at<$4 AND sh.ends_at>$3)`, id, actor, start, end)
		if err != nil {
			return domainkit.Change{}, err
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, workerChanged()
		}
		return domainkit.Change{Status: http.StatusCreated, Body: map[string]any{"id": id, "starts_at": start, "ends_at": end}, Audit: &audit.Event{Action: "worker.leave_recorded", TargetType: "worker_leave", TargetID: id}}, nil
	})
}

func (s *svc) cancelWorkerLeave(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	s.rt.Command(w, r, "worker.leave_cancel", nil, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		actor := domainkit.ActorID(ctx)
		if _, err := tx.Exec(ctx, "SELECT id FROM domain_accounts WHERE id=$1 FOR UPDATE", actor); err != nil {
			return domainkit.Change{}, err
		}
		tag, err := tx.Exec(ctx, `UPDATE artisan_worker_leave SET cancelled_at=clock_timestamp()
 WHERE id=$1 AND worker_id=$2 AND ends_at>clock_timestamp() AND cancelled_at IS NULL`, id, actor)
		if err != nil {
			return domainkit.Change{}, err
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, apperrors.NotFound("LEAVE_NOT_FOUND", "No current leave record.")
		}
		return domainkit.Change{Body: map[string]any{"id": id, "cancelled": true}, Audit: &audit.Event{Action: "worker.leave_cancelled", TargetType: "worker_leave", TargetID: id}}, nil
	})
}
