package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

type reportFilters struct {
	Workspace ids.ID    `json:"workspace_id"`
	View      string    `json:"view"`
	Warehouse *ids.ID   `json:"warehouse_id,omitempty"`
	Category  string    `json:"category_key,omitempty"`
	Currency  string    `json:"currency"`
	From      time.Time `json:"from"`
	Until     time.Time `json:"until"`
}
type reportAccess struct {
	Allowed     []string `json:"allowed_views"`
	Permissions []string `json:"permissions"`
	Owner       bool     `json:"owner"`
	Menu        []string `json:"menu"`
}

func reportForbidden() error {
	return apperrors.PermissionDenied("This workspace, reporting view or branch is unavailable for this account.")
}

func (f *reportFilters) normalize(now time.Time) error {
	if f.Until.IsZero() {
		f.Until = now
	}
	if f.From.IsZero() {
		f.From = f.Until.AddDate(0, 0, -30)
	}
	f.Until, f.From = f.Until.UTC(), f.From.UTC()
	if f.Currency == "" {
		f.Currency = "NGN"
	}
	if f.Workspace.ValidateV7() != nil || f.Warehouse != nil && f.Warehouse.ValidateV7() != nil || f.Currency != "NGN" || len(f.Category) > 200 || !f.Until.After(f.From) || f.Until.Sub(f.From) > 366*24*time.Hour || f.Until.After(now.AddDate(1, 0, 0)) {
		return apperrors.InvalidRequest("Choose a workspace, an NGN reporting interval of up to 366 days and optional category or warehouse.")
	}
	return nil
}
func parseReport(r *http.Request, force string, now time.Time) (reportFilters, error) {
	q := r.URL.Query()
	f := reportFilters{View: q.Get("view"), Category: q.Get("category_key"), Currency: q.Get("currency")}
	if force != "" {
		if f.View != "" && f.View != force {
			return f, reportForbidden()
		}
		f.View = force
	}
	id, e := ids.ParseV7(q.Get("workspace_id"))
	if e != nil {
		return f, apperrors.InvalidRequest("Choose a workspace.")
	}
	f.Workspace = id
	if v := q.Get("warehouse_id"); v != "" {
		branch, e := ids.ParseV7(v)
		if e != nil {
			return f, apperrors.InvalidRequest("Choose a warehouse.")
		}
		f.Warehouse = &branch
	}
	for name, value := range map[string]*time.Time{"from": &f.From, "until": &f.Until} {
		if raw := q.Get(name); raw != "" {
			when, e := time.Parse(time.RFC3339, raw)
			if e != nil {
				return f, apperrors.InvalidRequest("Use RFC3339 timestamps for the reporting interval.")
			}
			*value = when
		}
	}
	return f, f.normalize(now)
}

// Re-resolve the actual member and approved grants for every read, export
// request, export generation and download. ALL only selects two real roles.
func authorizeReport(ctx context.Context, tx pgx.Tx, actor ids.ID, f *reportFilters) (reportAccess, error) {
	var access reportAccess
	var branch *ids.ID
	var owner ids.ID
	e := tx.QueryRow(ctx, `SELECT w.created_by FROM provider_workspaces w JOIN domain_accounts a ON a.id=w.created_by AND a.status='ACTIVE' AND a.email_verified_at IS NOT NULL
 WHERE w.id=$1 AND EXISTS(SELECT FROM provider_workspace_memberships m WHERE m.workspace_id=w.id AND m.account_id=w.created_by AND m.membership='OWNER') FOR SHARE OF w,a`, f.Workspace).Scan(&owner)
	if errors.Is(e, pgx.ErrNoRows) {
		return access, reportForbidden()
	}
	if e != nil {
		return access, e
	}
	access.Owner = owner == actor
	if !access.Owner {
		e = tx.QueryRow(ctx, "SELECT g.permissions,g.warehouse_id"+staffFrom+` JOIN domain_accounts a ON a.id=g.account_id AND a.status='ACTIVE' AND a.email_verified_at IS NOT NULL
 WHERE g.workspace_id=$1 AND g.account_id=$2 AND g.state='ACTIVE' FOR SHARE OF g,a`, f.Workspace, actor).Scan(&access.Permissions, &branch)
		if errors.Is(e, pgx.ErrNoRows) {
			return access, reportForbidden()
		}
		if e != nil {
			return access, e
		}
	}
	rows, e := tx.Query(ctx, `SELECT r.role,c.category_key FROM provider_role_grants r JOIN provider_category_grants c ON c.role_id=r.id
 JOIN provider_eligibility_reviews v ON v.category_case_id=c.category_case_id WHERE r.workspace_id=$1 AND r.state='ACTIVE'
 AND c.state='ACTIVE' AND v.state='APPROVED' AND v.expires_at>clock_timestamp() ORDER BY r.role,c.category_key FOR SHARE OF r,c,v`, f.Workspace)
	if e != nil {
		return access, e
	}
	type grant struct{ Role, Key string }
	grants, e := pgx.CollectRows(rows, pgx.RowToStructByPos[grant])
	if e != nil {
		return access, e
	}
	for _, role := range []string{"VENDOR", "ARTISAN"} {
		if !access.Owner && !slices.Contains(access.Permissions, role+"_REPORTS") {
			continue
		}
		if slices.ContainsFunc(grants, func(g grant) bool { return g.Role == role }) {
			access.Allowed = append(access.Allowed, role)
			if access.Owner {
				access.Permissions = append(access.Permissions, role+"_REPORTS")
			}
		}
	}
	if len(access.Allowed) == 2 && (access.Owner || slices.Contains(access.Permissions, "COMBINED_REPORTS")) {
		access.Allowed = append(access.Allowed, "ALL")
		if access.Owner {
			access.Permissions = append(access.Permissions, "COMBINED_REPORTS")
		}
	}
	if len(access.Allowed) == 0 {
		return access, reportForbidden()
	}
	if f.View == "" {
		var saved string
		e = tx.QueryRow(ctx, `SELECT coalesce((SELECT selected FROM provider_dashboard_preferences WHERE workspace_id=$1 AND actor_id=$2),'')`, f.Workspace, actor).Scan(&saved)
		if e != nil {
			return access, e
		}
		f.View = access.Allowed[0]
		if slices.Contains(access.Allowed, saved) {
			f.View = saved
		}
	}
	if !slices.Contains(access.Allowed, f.View) {
		return access, reportForbidden()
	}
	if f.Category != "" && !slices.ContainsFunc(grants, func(g grant) bool { return g.Key == f.Category && (g.Role == f.View || f.View == "ALL") }) {
		return access, reportForbidden()
	}
	if branch != nil && f.View != "ARTISAN" {
		if f.Warehouse != nil && *f.Warehouse != *branch {
			return access, reportForbidden()
		}
		f.Warehouse = branch
	}
	if f.Warehouse != nil {
		if f.View == "ARTISAN" {
			return access, reportForbidden()
		}
		var exists bool
		if e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM vendor_warehouses WHERE workspace_id=$1 AND id=$2)`, f.Workspace, f.Warehouse).Scan(&exists); e != nil {
			return access, e
		}
		if !exists {
			return access, reportForbidden()
		}
	}
	switch f.View {
	case "VENDOR":
		access.Menu = []string{"vendor/analytics", "reports/exports"}
		if access.Owner {
			access.Menu = append(access.Menu, "vendor/products", "vendor/orders", "vendor/shipments", "vendor/returns", "vendor/inventory", "vendor/warehouses", "vendor/price-books", "vendor/custom-orders", "vendor/procurement/rfqs", "vendor/procurement/supply-agreements", "vendor/procurement/purchase-orders", "vendor/equipment", "vendor/rentals", "vendor/pos/registers", "vendor/warranties", "vendor/customers", "finance/statements")
		}
	case "ARTISAN":
		access.Menu = []string{"artisan/analytics", "reports/exports"}
		if access.Owner {
			access.Menu = append(access.Menu, "artisan/services", "artisan/job-requests", "artisan/bookings", "artisan/slots", "memberships", "artisan/timesheets", "artisan/contracts", "artisan/warranties", "artisan/service-warranties", "complaints", "artisan/customers", "finance/earnings")
		}
	case "ALL":
		access.Menu = []string{"combined/analytics", "combined/alerts", "reports/exports"}
		if access.Owner {
			access.Menu = append(access.Menu, "combined/packages", "finance/statements")
		}
	}
	return access, nil
}

func (s *svc) dashboardPreference(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Workspace ids.ID `json:"workspace_id"`
		View      string `json:"view"`
	}
	s.rt.Command(w, r, "dashboard.preference", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if in.View == "" {
			return domainkit.Change{}, reportForbidden()
		}
		f := reportFilters{Workspace: in.Workspace, View: in.View}
		actor := domainkit.ActorID(ctx)
		if _, e := authorizeReport(ctx, tx, actor, &f); e != nil {
			return domainkit.Change{}, e
		}
		_, e := tx.Exec(ctx, `INSERT INTO provider_dashboard_preferences(workspace_id,actor_id,selected) VALUES($1,$2,$3)
 ON CONFLICT(workspace_id,actor_id) DO UPDATE SET selected=excluded.selected,updated_at=now()`, in.Workspace, actor, in.View)
		return domainkit.Change{Body: in, Audit: &audit.Event{Action: "dashboard.preference", TargetType: "workspace", TargetID: in.Workspace}}, e
	})
}

func (s *svc) dashboard(force string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		f, e := parseReport(r, force, s.rt.Now().UTC())
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		var out map[string]any
		e = database.WithTx(r.Context(), s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
			actor := domainkit.ActorID(ctx)
			access, e := authorizeReport(ctx, tx, actor, &f)
			if e != nil {
				return e
			}
			metrics, e := queryReport(ctx, tx, f)
			if e != nil {
				return e
			}
			var rebuilt *time.Time
			e = tx.QueryRow(ctx, `INSERT INTO provider_metric_projections(workspace_id) VALUES($1) ON CONFLICT(workspace_id)
 DO UPDATE SET requested_at=now() RETURNING as_of`, f.Workspace).Scan(&rebuilt)
			if e != nil {
				return e
			}
			out = map[string]any{"workspace_id": f.Workspace, "view": f.View, "allowed_views": access.Allowed, "permissions": access.Permissions, "menu": access.Menu, "filters": f,
				"time_zone": "UTC", "metrics": metrics, "last_rebuild": rebuilt, "source": "LIVE", "queue_refs": reportQueues(access, f)}
			return nil
		})
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		domainkit.Data(w, 200, out)
	}
}
func reportQueues(access reportAccess, f reportFilters) []string {
	q := []string{}
	if !access.Owner {
		return q
	}
	if f.View != "ARTISAN" && !strings.HasPrefix(f.Category, "artisan/") {
		q = append(q, "vendor/orders", "vendor/inventory/replenishment", "vendor/shipments", "vendor/returns")
	}
	if f.View != "VENDOR" && f.Warehouse == nil && !strings.HasPrefix(f.Category, "vendor/") {
		q = append(q, "artisan/job-requests", "artisan/bookings")
	}
	return append(q, "finance/reconciliation")
}

func queryReport(ctx context.Context, tx pgx.Tx, f reportFilters) (json.RawMessage, error) {
	var data json.RawMessage
	e := tx.QueryRow(ctx, reportQuery, f.Workspace, f.View, f.Warehouse, f.Category, f.From, f.Until).Scan(&data)
	return data, e
}
