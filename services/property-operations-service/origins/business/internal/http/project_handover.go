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

func (h *Handler) projectHandover(w http.ResponseWriter, r *http.Request) {
	id, e := pathCommercialID(r)
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	var p businessProject
	var link *DevelopmentMilestone
	e = database.WithTx(r.Context(), h.Auth.Service.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		t, _, err := h.authorize(ctx, tx, "finance:read", "COMPANY", ids.Nil, false)
		if err != nil {
			return err
		}
		p, err = projectLookup(ctx, tx, id, t.Organisation, false)
		if err != nil {
			return err
		}
		_, _, err = h.authorize(ctx, tx, "projects:read", "PROPERTY", p.Grant.Property, false)
		if err != nil || p.Receipt == nil {
			return err
		}
		if err = tx.QueryRow(ctx, `SELECT handover->'development_milestone' FROM business_project_authorizations WHERE id=$1 AND organisation_id=$2`, id, t.Organisation).Scan(&link); err != nil || link == nil {
			return err
		}
		_, _, err = h.authorize(ctx, tx, "projects:read", "DEVELOPMENT", link.Development, false)
		return err
	})
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	if p.Receipt != nil {
		reply(w, r, 200, BusinessHandoverReceipt{ProjectReceipt: *p.Receipt, Development: link}, nil)
		return
	}
	p, e = h.projectSnapshot(r.Context(), id, false)
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	receipt, e := domainkit.ReadProjectHandover(r.Context(), h.Projects, p.Schedule, h.Auth.Service.Now)
	reply(w, r, 200, receipt, e)
}
func (h *Handler) projectPhoto(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	id, e := pathCommercialID(r)
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	var photo domainkit.ProjectPhoto
	if !decode(w, r, &photo) {
		return
	}
	p, e := h.projectSnapshot(r.Context(), id, false)
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	if p.Receipt != nil {
		reply(w, r, 0, nil, projectMissing())
		return
	}
	receipt, e := domainkit.ReadProjectHandover(r.Context(), h.Projects, p.Schedule, h.Auth.Service.Now)
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	link, e := photo.Read(r.Context(), h.Suppliers, &receipt, h.Auth.Service.Now)
	reply(w, r, 200, link, e)
}

func (h *Handler) acceptProjectHandover(w http.ResponseWriter, r *http.Request) {
	id, e := pathCommercialID(r)
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	var in BusinessHandoverDecision
	if !decode(w, r, &in) {
		return
	}
	if !validStaffReason(in.Reason) || in.Version < 1 || len(in.Digest) != 64 {
		reply(w, r, 0, nil, projectConflict())
		return
	}
	if in.Development != nil {
		if !in.Development.valid() {
			reply(w, r, 0, nil, projectConflict())
			return
		}
		// Check both scopes before any idempotent response can be replayed.
		if _, _, e = h.authorize(r.Context(), h.Auth.Service.Pool, "projects:write", "DEVELOPMENT", in.Development.Development, true); e != nil {
			reply(w, r, 0, nil, e)
			return
		}
	}
	// Match the source commitment and reviewed schedule before crossing any service boundary.
	snapshot, e := h.projectSnapshot(r.Context(), id, false)
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	if in.Development != nil {
		if _, _, e = h.authorize(r.Context(), h.Auth.Service.Pool, "projects:write", "PROPERTY", snapshot.Grant.Property, true); e != nil {
			reply(w, r, 0, nil, e)
			return
		}
	}
	receipt := snapshot.Receipt
	if receipt == nil {
		v, err := domainkit.ReadProjectHandover(r.Context(), h.Projects, snapshot.Schedule, h.Auth.Service.Now)
		if err != nil {
			reply(w, r, 0, nil, err)
			return
		}
		receipt = &v
	}
	h.financeCommand(w, r, "project-handover:"+id.String(), "finance:approve", true, in, func(ctx context.Context, tx pgx.Tx, t tenant, target workforce.Target) (int, any, error) {
		p, e := projectLookup(ctx, tx, id, t.Organisation, true)
		if e != nil {
			return 0, nil, e
		}
		g := p.Grant
		if _, _, e = h.authorize(ctx, tx, "projects:write", "PROPERTY", g.Property, true); e != nil {
			return 0, nil, e
		}
		if e = h.checkProjectScope(ctx, tx, t, p, false); e != nil {
			return 0, nil, e
		}
		report := receipt.Handover
		now := h.Auth.Service.Now().UTC()
		if p.Receipt != nil || p.Schedule == nil || p.Schedule.Grant.Digest != g.Digest || !report.Approved(*p.Schedule, now) || in.Version != report.Version || in.Digest != report.Digest {
			return 0, nil, projectConflict()
		}
		operation := map[string]any{"project_authorization_id": id, "digest": in.Digest, "budget_id": p.Budget, "budget_line_no": p.Line, "decision": "handover"}
		if in.Development != nil {
			if e = h.bindMilestone(ctx, tx, t, g, *in.Development); e != nil {
				return 0, nil, e
			}
			operation["development_milestone"] = *in.Development
		}
		if e = h.requireCommercialApproval(ctx, tx, t, "COMMERCIAL_EXPENSE_APPROVAL", target.Scope, in.Approval, operation, "", &report.Outcome.Total, g.Currency); e != nil {
			return 0, nil, e
		}
		receipt.Acceptance, receipt.AcceptedAt = &in.Approval, &now
		stored := BusinessHandoverReceipt{ProjectReceipt: *receipt, Development: in.Development}
		tag, e := tx.Exec(ctx, `UPDATE business_project_authorizations SET handover=$2,handover_at=$3,handover_by=$4,handover_approval_id=$5
 WHERE id=$1 AND state='APPROVED' AND handover IS NULL`, id, stored, now, t.Account, in.Approval)
		if e != nil {
			return 0, nil, e
		}
		if tag.RowsAffected() != 1 {
			return 0, nil, projectConflict()
		}
		return 200, stored, h.projectEvent(ctx, tx, t, g, "SCHEDULE_APPROVED", "HANDOVER_ACCEPTED", g.Version+p.Schedule.Version+1)
	})
}
