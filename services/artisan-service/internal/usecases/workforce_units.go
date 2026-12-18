package usecases

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"unicode"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

var branchRegion = regexp.MustCompile("^[A-Z]{2}-[A-Z0-9]{1,3}$")

func validUnitLabel(s string) bool {
	n := len([]rune(s))
	return n >= 2 && n <= 100 && strings.IndexFunc(s, unicode.IsControl) < 0
}

func (s *svc) workforceChange(ctx context.Context, tx pgx.Tx, id, workspace ids.ID, version int64, state string, status int) (domainkit.Change, error) {
	payload := map[string]any{"id": id, "workspace_id": workspace, "version": version, "state": state}
	if err := s.emit(ctx, tx, "artisan.workforce.changed.v1", "staff_unit", id, payload); err != nil {
		return domainkit.Change{}, err
	}
	return domainkit.Change{Status: status, Body: payload, Audit: &audit.Event{Action: "staff.unit." + strings.ToLower(state), TargetType: "staff_unit", TargetID: id}}, nil
}

func (s *svc) workforceUnits(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		workspace, err := pathID(r)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		if r.Method == http.MethodGet {
			if err = businessOwner(r.Context(), s.rt.Pool, workspace, domainkit.ActorID(r.Context())); err != nil {
				domainkit.Fail(w, r, err)
				return
			}
			s.privatePage(w, r, `SELECT u.id,jsonb_build_object('id',u.id,'label',u.label,'kind',u.kind,'parent_id',u.parent_id,'region',u.region,'version',u.version,
 'members',(SELECT count(*) FROM provider_staff_placements p WHERE p.team_id=u.id AND p.ended_at IS NULL))
 FROM provider_staff_units u JOIN provider_workspaces w ON w.id=u.workspace_id
 WHERE w.created_by=$1 AND w.closed_at IS NULL AND u.workspace_id=$3 AND u.kind=$4 AND u.retired_at IS NULL
 AND ($2::uuid IS NULL OR u.id<$2) ORDER BY u.id DESC LIMIT 51`, workspace, kind)
			return
		}
		var in struct {
			Label  string  `json:"label"`
			Region *string `json:"region"`
			Parent *ids.ID `json:"parent_id"`
		}
		s.rt.Command(w, r, "staff.create_"+strings.ToLower(kind), &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			if e := businessOwner(ctx, tx, workspace, domainkit.ActorID(ctx)); e != nil {
				return domainkit.Change{}, e
			}
			if e := requireStaffStepUp(ctx, tx); e != nil {
				return domainkit.Change{}, e
			}
			label := strings.TrimSpace(in.Label)
			if !validUnitLabel(label) || (kind == "BRANCH") != (in.Region != nil) || (kind == "BRANCH") != (in.Parent == nil) || in.Region != nil && !branchRegion.MatchString(*in.Region) {
				return domainkit.Change{}, apperrors.InvalidRequest("Choose a label and either a branch region or the required parent unit.")
			}
			if in.Parent != nil {
				var actual string
				e := tx.QueryRow(ctx, `SELECT kind FROM provider_staff_units WHERE workspace_id=$1 AND id=$2 AND retired_at IS NULL FOR SHARE`, workspace, in.Parent).Scan(&actual)
				if errors.Is(e, pgx.ErrNoRows) {
					return domainkit.Change{}, missingStaff()
				}
				if e != nil {
					return domainkit.Change{}, e
				}
				if actual != map[string]string{"DEPARTMENT": "BRANCH", "TEAM": "DEPARTMENT"}[kind] {
					return domainkit.Change{}, staffChanged()
				}
			}
			id := ids.New()
			_, e := tx.Exec(ctx, `INSERT INTO provider_staff_units(id,workspace_id,kind,parent_id,label,region) VALUES($1,$2,$3,$4,$5,$6)`, id, workspace, kind, in.Parent, label, in.Region)
			if database.IsUniqueViolation(e, "provider_unit_names") {
				return domainkit.Change{}, staffChanged()
			}
			if e != nil {
				return domainkit.Change{}, e
			}
			return s.workforceChange(ctx, tx, id, workspace, 1, "CREATED", 201)
		})
	}
}

func (s *svc) changeStaffUnit(retire bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := pathID(r)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		var in struct {
			Version int64  `json:"version"`
			Label   string `json:"label"`
		}
		state := "RENAMED"
		if retire {
			state = "RETIRED"
		}
		s.rt.Command(w, r, "staff.unit."+strings.ToLower(state), &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			var workspace ids.ID
			var version int64
			e := tx.QueryRow(ctx, `SELECT u.workspace_id,u.version FROM provider_staff_units u JOIN provider_workspaces w ON w.id=u.workspace_id
 WHERE u.id=$1 AND w.created_by=$2 AND u.retired_at IS NULL FOR UPDATE OF u`, id, domainkit.ActorID(ctx)).Scan(&workspace, &version)
			if errors.Is(e, pgx.ErrNoRows) {
				return domainkit.Change{}, missingStaff()
			}
			if e != nil {
				return domainkit.Change{}, e
			}
			if e = businessOwner(ctx, tx, workspace, domainkit.ActorID(ctx)); e != nil {
				return domainkit.Change{}, e
			}
			if e = requireStaffStepUp(ctx, tx); e != nil {
				return domainkit.Change{}, e
			}
			label := strings.TrimSpace(in.Label)
			if version != in.Version || (retire && label != "") || (!retire && !validUnitLabel(label)) {
				return domainkit.Change{}, staffChanged()
			}
			// After acquiring the parent lock, use a fresh statement snapshot to
			// include children and placements committed by any earlier lock holder.
			tag, e := tx.Exec(ctx, `UPDATE provider_staff_units SET version=version+1,
 label=CASE WHEN $2 THEN label ELSE $3 END,retired_at=CASE WHEN $2 THEN clock_timestamp() END
 WHERE id=$1 AND (NOT $2 OR (NOT EXISTS(SELECT FROM provider_staff_units WHERE parent_id=$1 AND retired_at IS NULL)
 AND NOT EXISTS(SELECT FROM provider_staff_placements WHERE team_id=$1 AND ended_at IS NULL)))`, id, retire, label)
			if database.IsUniqueViolation(e, "provider_unit_names") {
				return domainkit.Change{}, staffChanged()
			}
			if e != nil {
				return domainkit.Change{}, e
			}
			if tag.RowsAffected() != 1 {
				return domainkit.Change{}, staffChanged()
			}
			return s.workforceChange(ctx, tx, id, workspace, version+1, state, 200)
		})
	}
}
