package usecases

import (
	"context"
	"errors"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

// A team assignment never confers a role or increases functional access.
// The old row is retained even after reassignment or membership revocation.
func (s *svc) placeEmployee(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var input struct {
		Team       ids.ID `json:"team_id"`
		Version    *int64 `json:"placement_version"`
		Membership int64  `json:"membership_version"`
	}
	s.rt.Command(w, r, "staff.place", &input, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		actor := domainkit.ActorID(ctx)
		var g staffGrant
		e := tx.QueryRow(ctx, `SELECT g.workspace_id,g.permissions,g.warehouse_id,g.version FROM provider_staff g
 JOIN provider_workspaces w ON w.id=g.workspace_id WHERE g.id=$1 AND w.created_by=$2 AND g.state='ACTIVE' FOR UPDATE OF g`, id, actor).Scan(&g.Workspace, &g.Permissions, &g.Warehouse, &g.Version)
		if errors.Is(e, pgx.ErrNoRows) {
			return domainkit.Change{}, missingStaff()
		}
		if e != nil {
			return domainkit.Change{}, e
		}
		if e = businessOwner(ctx, tx, g.Workspace, actor); e != nil {
			return domainkit.Change{}, e
		}
		if e = requireStaffStepUp(ctx, tx); e != nil {
			return domainkit.Change{}, e
		}
		if input.Version == nil || *input.Version < 0 || g.Version != input.Membership {
			return domainkit.Change{}, staffChanged()
		}
		if e = checkStaffGrant(ctx, tx, &g); e != nil {
			return domainkit.Change{}, e
		}
		var ok bool
		e = tx.QueryRow(ctx, `SELECT true FROM provider_staff_units t JOIN provider_staff_units d ON d.id=t.parent_id
 JOIN provider_staff_units b ON b.id=d.parent_id
 WHERE t.id=$1 AND t.workspace_id=$2 AND t.kind='TEAM' AND t.retired_at IS NULL AND d.retired_at IS NULL AND b.retired_at IS NULL
 AND ($3::uuid IS NULL OR EXISTS(SELECT FROM vendor_warehouses wh WHERE wh.id=$3 AND wh.workspace_id=$2 AND wh.region=b.region AND wh.closed_at IS NULL))
 FOR SHARE OF t,d,b`, input.Team, g.Workspace, g.Warehouse).Scan(&ok)
		if errors.Is(e, pgx.ErrNoRows) {
			return domainkit.Change{}, staffChanged()
		}
		if e != nil {
			return domainkit.Change{}, e
		}
		tag, e := tx.Exec(ctx, `UPDATE provider_staff_placements SET ended_at=clock_timestamp()
 WHERE membership_id=$1 AND version=$2 AND team_id<>$3 AND ended_at IS NULL`, id, *input.Version, input.Team)
		if e != nil {
			return domainkit.Change{}, e
		}
		if *input.Version > 0 && tag.RowsAffected() != 1 {
			return domainkit.Change{}, staffChanged()
		}
		// Serialize via the locked membership. No concurrent first placement
		// or departure can commit between retiring the current row and insertion.
		ref := ids.New()
		tag, e = tx.Exec(ctx, `INSERT INTO provider_staff_placements(id,workspace_id,membership_id,team_id,version)
 VALUES($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING`, ref, g.Workspace, id, input.Team, *input.Version+1)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, staffChanged()
		}
		payload := map[string]any{"id": ref, "workspace_id": g.Workspace, "version": *input.Version + 1, "state": "ASSIGNED"}
		if e = s.emit(ctx, tx, "artisan.placement.changed.v1", "staff_placement", ref, payload); e != nil {
			return domainkit.Change{}, e
		}
		return domainkit.Change{Body: payload, Audit: &audit.Event{Action: "staff.placement", TargetType: "staff_placement", TargetID: ref, Changes: map[string]any{"team_id": input.Team, "membership_id": id}}}, nil
	})
}

func (s *svc) employees(w http.ResponseWriter, r *http.Request) {
	workspace, err := pathID(r)
	if err == nil {
		err = businessOwner(r.Context(), s.rt.Pool, workspace, domainkit.ActorID(r.Context()))
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	s.privatePage(w, r, `SELECT g.id,jsonb_build_object('membership_id',g.id,'membership_version',g.version,'email',g.invitee_email,
 'permissions',g.permissions,'warehouse_id',g.warehouse_id,'placement_version',coalesce(p.version,0),'team_id',t.id,
 'department_id',d.id,'branch_id',b.id,'region',b.region)
 FROM provider_staff g JOIN provider_workspaces w ON w.id=g.workspace_id
 LEFT JOIN provider_staff_placements p ON p.membership_id=g.id AND p.ended_at IS NULL
 LEFT JOIN provider_staff_units t ON t.id=p.team_id LEFT JOIN provider_staff_units d ON d.id=t.parent_id
 LEFT JOIN provider_staff_units b ON b.id=d.parent_id
 WHERE g.workspace_id=$3 AND w.created_by=$1 AND w.closed_at IS NULL AND g.state='ACTIVE' AND ($2::uuid IS NULL OR g.id<$2)
 ORDER BY g.id DESC LIMIT 51`, workspace)
}
