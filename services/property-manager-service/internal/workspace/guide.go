package workspace

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/api"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/firms"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
	"net/http"
	"slices"
	"strconv"
)

// GuideProgress records educational acknowledgements only. Applications
// must recompute business completion using the relevant domain readbacks.
type GuideProgress struct {
	Version   int      `json:"version" schema:"required,min=1,max=10000"`
	Revision  int64    `json:"revision" schema:"required,min=0"`
	Position  string   `json:"position" schema:"required"`
	Status    string   `json:"status" schema:"required,enum=ACTIVE|DEFERRED|EXITED|COMPLETE"`
	Completed []string `json:"completed" schema:"maxItems=30"`
	Skipped   []string `json:"skipped" schema:"maxItems=30"`
	Modules   []string `json:"modules" schema:"maxItems=30"`
	Hints     bool     `json:"hints"`
}

var guideSteps = []string{"welcome", "registration", "verification", "profile", "firm", "kyb", "team", "services", "pricing", "publication", "appointment", "agreement", "mandate", "portfolio", "inspection", "maintenance", "report", "earnings", "payout", "handover", "work", "inbox", "dashboard"}

func validGuide(g GuideProgress) bool {
	if g.Version < 1 || g.Version > 10000 || g.Revision < 0 || !slices.Contains(guideSteps, g.Position) || !slices.Contains([]string{"ACTIVE", "DEFERRED", "EXITED", "COMPLETE"}, g.Status) {
		return false
	}
	for _, steps := range [][]string{g.Completed, g.Skipped, g.Modules} {
		if len(steps) > len(guideSteps) {
			return false
		}
		for i, s := range steps {
			if !slices.Contains(guideSteps, s) || slices.Contains(steps[:i], s) {
				return false
			}
		}
	}
	for _, s := range g.Completed {
		if slices.Contains(g.Skipped, s) {
			return false
		}
	}
	return true
}
func (m *Module) guideRoutes() []api.Route {
	return []api.Route{
		{Audience: api.Actor, Tag: tag, Method: "GET", Path: "/guide-progress", Status: 200, Handler: m.readGuide, Query: []api.Param{{Name: "firm_id"}, {Name: "version", Required: true}}, Summary: "Read current role and workspace guide progress. Revision zero means no previous checkpoint."},
		{Audience: api.Actor, Tag: tag, Method: "PUT", Path: "/guide-progress", Status: 200, Handler: m.saveGuide, Req: GuideProgress{}, Query: []api.Param{{Name: "firm_id"}}, Summary: "Save, reset or replay a guide using the last revision. Does not change verification or onboarding."},
	}
}
func (m *Module) guideScope(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, firm string) (string, string, error) {
	actor := domainkit.ActorID(ctx)
	if firm == "" {
		var role string
		err := q.QueryRow(ctx, "SELECT account_type FROM account_profiles WHERE account_id=$1", actor).Scan(&role)
		return "personal", role, err
	}
	id, err := ids.ParseV7(firm)
	if err != nil {
		return "", "", apperrors.InvalidRequest("Invalid firm.")
	}
	member, err := firms.LiveMember(ctx, q, id, actor, m.rt.Now())
	if errors.Is(err, firms.ErrNotMember) {
		return "", "", apperrors.PermissionDenied("Membership is no longer active.")
	}
	return id.String(), member.RoleKey, err
}
func (m *Module) readGuide(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	ctx := r.Context()
	version, err := strconv.Atoi(r.URL.Query().Get("version"))
	if err != nil || version < 1 || version > 10000 {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a guide version."))
		return
	}
	space, role, err := m.guideScope(ctx, m.rt.Pool, r.URL.Query().Get("firm_id"))
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var g GuideProgress
	err = m.rt.Pool.QueryRow(ctx, `SELECT progress FROM manager_guide_progress WHERE account_id=$1 AND workspace=$2 AND role_key=$3 AND tutorial_version=$4`, domainkit.ActorID(ctx), space, role, version).Scan(&g)
	if errors.Is(err, pgx.ErrNoRows) {
		g = GuideProgress{Version: version, Position: "welcome", Status: "ACTIVE", Completed: []string{}, Skipped: []string{}, Modules: []string{}, Hints: true}
	} else if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, 200, g)
}
func (m *Module) saveGuide(w http.ResponseWriter, r *http.Request) {
	var in GuideProgress
	firm := r.URL.Query().Get("firm_id")
	if firm != "" {
		if _, err := ids.ParseV7(firm); err != nil {
			domainkit.Fail(w, r, apperrors.InvalidRequest("Invalid firm."))
			return
		}
	}
	m.rt.Command(w, r, "guide.save."+firm, &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if !validGuide(in) {
			return domainkit.Change{}, apperrors.InvalidRequest("Check the guide version, position and steps.")
		}
		space, role, err := m.guideScope(ctx, tx, firm)
		if err != nil {
			return domainkit.Change{}, err
		}
		previous := in.Revision
		in.Revision++
		raw, err := json.Marshal(in)
		if err != nil {
			return domainkit.Change{}, err
		}
		args := []any{domainkit.ActorID(ctx), space, role, in.Version, raw}
		sql := `INSERT INTO manager_guide_progress(account_id,workspace,role_key,tutorial_version,progress,revision) VALUES($1,$2,$3,$4,$5,1) ON CONFLICT DO NOTHING`
		if previous != 0 {
			sql = `UPDATE manager_guide_progress SET progress=$5,revision=revision+1,updated_at=now() WHERE account_id=$1 AND workspace=$2 AND role_key=$3 AND tutorial_version=$4 AND revision=$6`
			args = append(args, previous)
		}
		result, err := tx.Exec(ctx, sql, args...)
		if err != nil {
			return domainkit.Change{}, err
		}
		if result.RowsAffected() != 1 {
			return domainkit.Change{}, apperrors.Conflict("VERSION_CONFLICT", "Guide progress changed on another device. Reload before continuing.")
		}
		return domainkit.Change{Body: in}, nil
	})
}
