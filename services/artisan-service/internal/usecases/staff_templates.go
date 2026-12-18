package usecases

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"unicode"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

type staffTemplate struct {
	ID          ids.ID   `json:"id"`
	Label       string   `json:"label"`
	Permissions []string `json:"permissions"`
	Warehouse   *ids.ID  `json:"warehouse_id,omitempty"`
}

func (s *svc) staffTemplates(w http.ResponseWriter, r *http.Request) {
	workspace, err := pathID(r)
	ctx := r.Context()
	if err == nil {
		err = businessOwner(ctx, s.rt.Pool, workspace, domainkit.ActorID(ctx))
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	rows, err := s.rt.Pool.Query(ctx, `SELECT id,label,permissions,warehouse_id FROM provider_staff_templates
 WHERE workspace_id=$1 AND retired_at IS NULL ORDER BY lower(label),id`, workspace)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	items, err := pgx.CollectRows(rows, pgx.RowToStructByPos[staffTemplate])
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, 200, map[string]any{"items": items})
}

func (s *svc) createStaffTemplate(w http.ResponseWriter, r *http.Request) {
	workspace, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var input struct {
		Label       string   `json:"label"`
		Permissions []string `json:"permissions"`
		Warehouse   *ids.ID  `json:"warehouse_id"`
	}
	s.rt.Command(w, r, "staff.template.create", &input, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		actor := domainkit.ActorID(ctx)
		if err := businessOwner(ctx, tx, workspace, actor); err != nil {
			return domainkit.Change{}, err
		}
		if err := requireStaffStepUp(ctx, tx); err != nil {
			return domainkit.Change{}, err
		}
		item := staffTemplate{ID: ids.New(), Label: strings.TrimSpace(input.Label), Permissions: input.Permissions, Warehouse: input.Warehouse}
		if n := len([]rune(item.Label)); n < 2 || n > 80 || strings.IndexFunc(item.Label, unicode.IsControl) >= 0 {
			return domainkit.Change{}, apperrors.InvalidRequest("Choose a staff role name between 2 and 80 characters.")
		}
		if err := checkStaffGrant(ctx, tx, &staffGrant{Workspace: workspace, Permissions: item.Permissions, Warehouse: item.Warehouse}); err != nil {
			return domainkit.Change{}, err
		}
		// Serialize the per-company limit without a workspace row lock upgrade.
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))", "staff-template:"+workspace.String()); err != nil {
			return domainkit.Change{}, err
		}
		tag, err := tx.Exec(ctx, `INSERT INTO provider_staff_templates(id,workspace_id,label,permissions,warehouse_id,created_by)
 SELECT $1,$2,$3,$4,$5,$6 WHERE (SELECT count(*) FROM provider_staff_templates WHERE workspace_id=$2 AND retired_at IS NULL)<100
 ON CONFLICT DO NOTHING`, item.ID, workspace, item.Label, item.Permissions, item.Warehouse, actor)
		if err != nil {
			return domainkit.Change{}, err
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, staffChanged()
		}
		return domainkit.Change{Body: item, Status: 201, Audit: &audit.Event{Action: "staff.template.create", TargetType: "staff_template", TargetID: item.ID}}, nil
	})
}

func (s *svc) retireStaffTemplate(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	s.rt.Command(w, r, "staff.template.retire", nil, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		var workspace ids.ID
		if err := tx.QueryRow(ctx, `SELECT workspace_id FROM provider_staff_templates WHERE id=$1 AND created_by=$2 AND retired_at IS NULL`, id, domainkit.ActorID(ctx)).Scan(&workspace); errors.Is(err, pgx.ErrNoRows) {
			return domainkit.Change{}, missingStaff()
		} else if err != nil {
			return domainkit.Change{}, err
		}
		if err := businessOwner(ctx, tx, workspace, domainkit.ActorID(ctx)); err != nil {
			return domainkit.Change{}, err
		}
		if err := requireStaffStepUp(ctx, tx); err != nil {
			return domainkit.Change{}, err
		}
		tag, err := tx.Exec(ctx, "UPDATE provider_staff_templates SET retired_at=clock_timestamp() WHERE id=$1 AND retired_at IS NULL", id)
		if err != nil {
			return domainkit.Change{}, err
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, staffChanged()
		}
		return domainkit.Change{Body: map[string]any{"id": id, "state": "RETIRED"}, Audit: &audit.Event{Action: "staff.template.retire", TargetType: "staff_template", TargetID: id}}, nil
	})
}

// Invitations copy the branch and exact permissions. No untrusted overlay
// can extend the scope, and acceptance checks the live role again.
func applyStaffTemplate(ctx context.Context, tx pgx.Tx, g *staffGrant) error {
	if g.Template == nil {
		return nil
	}
	if g.Warehouse != nil || len(g.Permissions) != 0 {
		return staffChanged()
	}
	err := tx.QueryRow(ctx, `SELECT permissions,warehouse_id FROM provider_staff_templates
 WHERE workspace_id=$1 AND id=$2 AND retired_at IS NULL FOR SHARE`, g.Workspace, g.Template).Scan(&g.Permissions, &g.Warehouse)
	if errors.Is(err, pgx.ErrNoRows) {
		return staffChanged()
	}
	return err
}
