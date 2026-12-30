package workspace

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/jackc/pgx/v5"
)

// DashboardPreferences has no effect on security, notifications or data scope.
// Clients render only authorised sections. Alerts are never optional.
type DashboardPreferences struct {
	Revision int64    `json:"revision" schema:"required,min=0"`
	Sections []string `json:"sections" schema:"required,minItems=1,maxItems=6"`
	Density  string   `json:"density" schema:"required,enum=COMFORTABLE|COMPACT"`
	Days     int      `json:"days" schema:"required,min=7,max=365"`
	Compare  bool     `json:"compare"`
}

var dashboardSections = []string{"SCHEDULE", "MANDATES", "TASKS", "WORKLOAD", "PERFORMANCE", "EARNINGS"}

func (d DashboardPreferences) valid() bool {
	if d.Revision < 0 || !slices.Contains([]int{7, 30, 90, 365}, d.Days) || (d.Density != "COMFORTABLE" && d.Density != "COMPACT") || len(d.Sections) < 1 || len(d.Sections) > len(dashboardSections) {
		return false
	}
	for i, s := range d.Sections {
		if !slices.Contains(dashboardSections, s) || slices.Contains(d.Sections[:i], s) {
			return false
		}
	}
	return true
}

func (m *Module) readDashboardPreferences(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	ctx := r.Context()
	space, role, err := m.guideScope(ctx, m.rt.Pool, r.URL.Query().Get("firm_id"))
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var out DashboardPreferences
	err = m.rt.Pool.QueryRow(ctx, `SELECT preferences FROM manager_dashboard_preferences WHERE account_id=$1 AND workspace=$2 AND role_key=$3`, domainkit.ActorID(ctx), space, role).Scan(&out)
	if errors.Is(err, pgx.ErrNoRows) {
		out = DashboardPreferences{Sections: dashboardSections, Density: "COMFORTABLE", Days: 30}
	} else if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, out)
}
func (m *Module) saveDashboardPreferences(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	var in DashboardPreferences
	firm := r.URL.Query().Get("firm_id")
	m.rt.Command(w, r, "dashboard.preferences."+firm, &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if !in.valid() {
			return domainkit.Change{}, apperrors.InvalidRequest("Choose distinct dashboard sections, a supported density and a 7, 30, 90 or 365 day window.")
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
		args := []any{domainkit.ActorID(ctx), space, role, raw}
		stmt := `INSERT INTO manager_dashboard_preferences(account_id,workspace,role_key,preferences,revision) VALUES($1,$2,$3,$4,1) ON CONFLICT DO NOTHING`
		if previous > 0 {
			stmt = `UPDATE manager_dashboard_preferences SET preferences=$4,revision=revision+1,updated_at=now() WHERE account_id=$1 AND workspace=$2 AND role_key=$3 AND revision=$5`
			args = append(args, previous)
		}
		tag, err := tx.Exec(ctx, stmt, args...)
		if err != nil {
			return domainkit.Change{}, err
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, apperrors.Conflict("VERSION_CONFLICT", "The dashboard changed on another device. Reload before saving.")
		}
		return domainkit.Change{Body: in}, nil
	})
}
