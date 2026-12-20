package businesshttp

import (
	"context"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/workforce"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

// Aftercare is governed by current operational capabilities, independent of
// the expired contractor authority. A link does not reopen a commitment.
func (h *Handler) aftercareScope(ctx context.Context, tx pgx.Tx, t tenant, id ids.ID, write bool) (businessProject, error) {
	p, e := projectLookup(ctx, tx, id, t.Organisation, write)
	if e != nil {
		return p, e
	}
	permission := ":read"
	if write {
		permission = ":write"
	}
	for _, area := range []string{"projects", "housekeeping", "maintenance"} {
		if _, _, e = h.authorize(ctx, tx, area+permission, "PROPERTY", p.Grant.Property, write); e != nil {
			return p, e
		}
	}
	if p.Receipt == nil {
		return p, projectMissing()
	}
	return p, nil
}

func readAftercare(ctx context.Context, tx pgx.Tx, org, id ids.ID) (domainkit.ProjectAftercare, error) {
	var a domainkit.ProjectAftercare
	e := tx.QueryRow(ctx, `SELECT a.authorization_id,c.property_id,a.linked_at,a.acceptance_id,a.digest,a.cleaning_id,a.schedule_id,
 c.state,s.state,coalesce((s.attributes->>'interval_days')::integer,30),
 coalesce((s.attributes->>'next_due_on')::date,s.starts_at::date)::text,
 w.id,o.due_on::text,w.state
 FROM business_project_aftercare a
 JOIN housekeeping_tasks c ON c.id=a.cleaning_id AND c.organisation_id=$2
 JOIN preventive_schedules s ON s.id=a.schedule_id AND s.organisation_id=$2 AND s.property_id=c.property_id
 LEFT JOIN LATERAL (SELECT work_order_id,due_on FROM preventive_occurrences
 WHERE schedule_id=s.id AND property_id=s.property_id AND organisation_id=$2 ORDER BY due_on DESC LIMIT 1) o ON true
 LEFT JOIN work_orders w ON w.id=o.work_order_id AND w.organisation_id=$2 AND w.property_id=s.property_id
 WHERE a.authorization_id=$1`, id, org).Scan(&a.Project, &a.Property, &a.LinkedAt, &a.Work.Acceptance, &a.Work.Digest, &a.Work.Cleaning, &a.Work.Schedule, &a.CleaningState, &a.ScheduleState, &a.IntervalDays, &a.NextDue, &a.Occurrence, &a.DueOn, &a.OccurrenceState)
	if e == pgx.ErrNoRows {
		e = projectMissing()
	}
	return a, e
}

func (h *Handler) projectAftercare(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	id, e := pathCommercialID(r)
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	var out domainkit.ProjectAftercare
	write := r.Method == http.MethodPost
	e = database.WithTx(r.Context(), h.Auth.Service.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		t, _, err := h.authorize(ctx, tx, "finance:read", "COMPANY", ids.Nil, write)
		if err != nil {
			return err
		}
		if _, err = h.aftercareScope(ctx, tx, t, id, write); err != nil {
			return err
		}
		if write {
			return nil
		}
		out, err = readAftercare(ctx, tx, t.Organisation, id)
		return err
	})
	if !write || e != nil {
		reply(w, r, 200, out, e)
		return
	}
	var in domainkit.ProjectAftercareInput
	if !decode(w, r, &in) {
		return
	}
	h.financeCommand(w, r, "project-aftercare:"+id.String(), "finance:read", true, in, func(ctx context.Context, tx pgx.Tx, t tenant, _ workforce.Target) (int, any, error) {
		p, e := h.aftercareScope(ctx, tx, t, id, true)
		if e != nil {
			return 0, nil, e
		}
		if p.Schedule == nil || !in.Matches(p.Receipt) {
			return 0, nil, projectConflict()
		}
		g := p.Grant
		tag, e := tx.Exec(ctx, `WITH eligible AS (
 SELECT c.id AS cleaning,s.id AS schedule FROM housekeeping_tasks c JOIN preventive_schedules s
 ON s.organisation_id=c.organisation_id AND s.property_id=c.property_id
 WHERE c.organisation_id=$1 AND c.property_id=$2 AND c.id=$3 AND s.id=$4
 AND c.kind='DEEP_CLEAN' AND c.state<>'CANCELLED' AND s.state='ACTIVE'
 AND c.created_at >= $5 AND s.created_at >= $5 AND (s.ends_at IS NULL OR s.ends_at>now())
 FOR SHARE OF c,s)
 INSERT INTO business_project_aftercare(authorization_id,acceptance_id,digest,cleaning_id,schedule_id,linked_by,linked_at)
 SELECT $6,$7,$8,cleaning,schedule,$9,now() FROM eligible ON CONFLICT DO NOTHING`,
			t.Organisation, g.Property, in.Cleaning, in.Schedule, *p.Receipt.AcceptedAt, id, in.Acceptance, in.Digest, t.Account)
		if e != nil {
			return 0, nil, e
		}
		if tag.RowsAffected() != 1 {
			return 0, nil, projectConflict()
		}
		out, e := readAftercare(ctx, tx, t.Organisation, id)
		if e != nil {
			return 0, nil, e
		}
		return 201, out, h.projectEvent(ctx, tx, t, g, "HANDOVER_ACCEPTED", "AFTERCARE_LINKED", g.Version+p.Schedule.Version+2)
	})
}
