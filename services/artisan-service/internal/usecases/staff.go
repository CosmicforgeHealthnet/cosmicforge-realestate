package usecases

import (
	"context"
	"errors"
	"net/http"
	"net/mail"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

type staffGrant struct {
	ID            ids.ID    `json:"id"`
	Workspace     ids.ID    `json:"workspace_id"`
	Company       string    `json:"company"`
	Email         string    `json:"email"`
	Permissions   []string  `json:"permissions"`
	Warehouse     *ids.ID   `json:"warehouse_id,omitempty"`
	WarehouseName string    `json:"warehouse_name,omitempty"`
	State         string    `json:"state"`
	Version       int64     `json:"version"`
	Expires       time.Time `json:"invite_expires_at"`
	Template      *ids.ID   `json:"template_id,omitempty"`
}

const staffColumns = `g.id,g.workspace_id,coalesce(w.legal_name,''),g.invitee_email,g.permissions,g.warehouse_id,
 coalesce((SELECT name FROM vendor_warehouses WHERE workspace_id=g.workspace_id AND id=g.warehouse_id),''),
 g.state,g.version,g.expires_at,g.template_id`
const staffFrom = ` FROM provider_staff g JOIN provider_workspaces w ON w.id=g.workspace_id AND w.legal_type='BUSINESS' `

func missingStaff() error {
	return apperrors.NotFound("STAFF_NOT_FOUND", "No matching staff invitation or membership.")
}
func staffChanged() error {
	return apperrors.Conflict("STAFF_CHANGED", "Check the invitation, workspace, permissions and current role approvals.")
}
func businessOwner(ctx context.Context, q querier, workspace, actor ids.ID) error {
	var ok bool
	err := q.QueryRow(ctx, `SELECT true FROM provider_workspaces w JOIN domain_accounts a ON a.id=w.created_by WHERE w.id=$1 AND w.created_by=$2 AND w.closed_at IS NULL AND w.legal_type='BUSINESS' AND a.status='ACTIVE' AND a.email_verified_at IS NOT NULL FOR SHARE OF w,a`, workspace, actor).Scan(&ok)
	if errors.Is(err, pgx.ErrNoRows) {
		return missingStaff()
	}
	return err
}
func staffRole(ctx context.Context, q querier, workspace ids.ID, role string) error {
	var ok bool
	err := q.QueryRow(ctx, `SELECT true FROM provider_role_grants r JOIN provider_category_grants c ON c.role_id=r.id
 JOIN provider_eligibility_reviews v ON v.category_case_id=c.category_case_id
 WHERE r.workspace_id=$1 AND r.role=$2 AND r.state='ACTIVE' AND c.state='ACTIVE' AND v.state='APPROVED' AND v.expires_at>clock_timestamp() LIMIT 1 FOR SHARE OF r,c,v`, workspace, role).Scan(&ok)
	if errors.Is(err, pgx.ErrNoRows) {
		return staffChanged()
	}
	return err
}
func checkStaffGrant(ctx context.Context, tx pgx.Tx, g *staffGrant) error {
	if len(g.Permissions) == 0 || len(g.Permissions) > 7 {
		return staffChanged()
	}
	seen := map[string]bool{}
	for _, p := range g.Permissions {
		if seen[p] || !slices.Contains([]string{"VENDOR_CASHIER", "VENDOR_WAREHOUSE", "VENDOR_REPORTS", "VENDOR_PRICING", "ARTISAN_FIELD", "ARTISAN_REPORTS", "COMBINED_REPORTS"}, p) {
			return staffChanged()
		}
		seen[p] = true
	}
	if seen["COMBINED_REPORTS"] && (!seen["VENDOR_REPORTS"] || !seen["ARTISAN_REPORTS"]) {
		return staffChanged()
	}
	if (seen["VENDOR_WAREHOUSE"] || seen["VENDOR_CASHIER"]) != (g.Warehouse != nil) {
		return staffChanged()
	}
	if g.Warehouse != nil {
		e := tx.QueryRow(ctx, "SELECT name FROM vendor_warehouses WHERE workspace_id=$1 AND id=$2 AND closed_at IS NULL FOR SHARE", g.Workspace, g.Warehouse).Scan(&g.WarehouseName)
		if errors.Is(e, pgx.ErrNoRows) {
			return staffChanged()
		}
		if e != nil {
			return e
		}
	}
	if g.Warehouse != nil || seen["VENDOR_REPORTS"] || seen["VENDOR_PRICING"] {
		if e := requireIntake(ctx, tx, vendorRole, g.Workspace); e != nil {
			return e
		}
		if e := staffRole(ctx, tx, g.Workspace, "VENDOR"); e != nil {
			return e
		}
	}
	if seen["ARTISAN_REPORTS"] || seen["ARTISAN_FIELD"] {
		if e := requireIntake(ctx, tx, Role, g.Workspace); e != nil {
			return e
		}
		return staffRole(ctx, tx, g.Workspace, "ARTISAN")
	}
	return nil
}
func (s *svc) staffEvent(ctx context.Context, tx pgx.Tx, g staffGrant) error {
	return s.emit(ctx, tx, "artisan.membership.changed.v1", "staff_membership", g.ID, map[string]any{"id": g.ID, "workspace_id": g.Workspace, "state": g.State, "version": g.Version})
}
func requireStaffStepUp(ctx context.Context, tx querier) error {
	principal, _ := serviceauth.PrincipalFrom(ctx)
	if principal.Delegation.ActorSessionID.IsZero() {
		return apperrors.PermissionDenied("A verified session is required for this action.")
	}
	var verified bool
	err := tx.QueryRow(ctx, `SELECT true FROM auth_sessions
 WHERE id=$1 AND account_id=$2 AND revoked_at IS NULL AND expires_at>clock_timestamp()
 AND provider_step_up_at>clock_timestamp()-$3::interval FOR SHARE`,
		principal.Delegation.ActorSessionID, domainkit.ActorID(ctx), providerStepUpTTL).Scan(&verified)
	if errors.Is(err, pgx.ErrNoRows) {
		return apperrors.New(http.StatusForbidden, "STEP_UP_REQUIRED", "Verify your session by email before continuing.")
	}
	return err
}

// An invitation never grants ownership. Resolve the member and the selected
// business role on every read, holding the grant until the counts are read.
func (s *svc) staffOverview(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	view := r.URL.Query().Get("view")
	if view != "VENDOR" && view != "ARTISAN" && view != "ALL" {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a Vendor, Artisan or All view."))
		return
	}
	counts := map[string]int64{}
	err = database.WithTx(r.Context(), s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		actor := domainkit.ActorID(ctx)
		var workspace ids.ID
		var warehouse *ids.ID
		var permissions []string
		err := tx.QueryRow(ctx, `SELECT g.workspace_id,g.warehouse_id,g.permissions`+staffFrom+`
 JOIN domain_accounts a ON a.id=g.account_id AND a.status='ACTIVE' AND a.email_verified_at IS NOT NULL
 JOIN domain_accounts owner ON owner.id=w.created_by AND owner.status='ACTIVE' AND owner.email_verified_at IS NOT NULL
 WHERE g.id=$1 AND g.account_id=$2 AND g.state='ACTIVE' FOR SHARE OF g,a,w,owner`, id, actor).Scan(&workspace, &warehouse, &permissions)
		if errors.Is(err, pgx.ErrNoRows) {
			return missingStaff()
		}
		if err != nil {
			return err
		}
		has := func(p string) bool { return slices.Contains(permissions, p) }
		if view == "ALL" && !(has("COMBINED_REPORTS") && has("VENDOR_REPORTS") && has("ARTISAN_REPORTS")) ||
			view == "VENDOR" && !(has("VENDOR_CASHIER") || has("VENDOR_WAREHOUSE") || has("VENDOR_REPORTS") || has("VENDOR_PRICING")) ||
			view == "ARTISAN" && !(has("ARTISAN_FIELD") || has("ARTISAN_REPORTS")) {
			return apperrors.PermissionDenied("This membership does not include that view.")
		}
		count := func(key, query string, args ...any) error {
			var n int64
			if err := tx.QueryRow(ctx, query, args...).Scan(&n); err != nil {
				return err
			}
			counts[key] = n
			return nil
		}
		if view != "ARTISAN" {
			if err = staffRole(ctx, tx, workspace, "VENDOR"); err != nil {
				return err
			}
			if has("VENDOR_CASHIER") {
				if err = count("upcoming_pickup_windows", `SELECT count(*) FROM vendor_pickup_windows WHERE warehouse_id=$1 AND closed_at IS NULL AND ends_at>now()`, warehouse); err != nil {
					return err
				}
			}
			if has("VENDOR_WAREHOUSE") {
				if err = count("stock_batches", `SELECT count(*) FROM vendor_stock_lots WHERE workspace_id=$1 AND warehouse_id=$2 AND owner_ref='VENDOR' AND on_hand>0 AND (expires_at IS NULL OR expires_at>now())`, workspace, warehouse); err != nil {
					return err
				}
			}
			if has("VENDOR_REPORTS") {
				if err = count("orders_awaiting_seller", `SELECT count(*) FROM vendor_seller_orders WHERE workspace_id=$1 AND state='AWAITING_SELLER' AND expires_at>now()`, workspace); err != nil {
					return err
				}
			}
		}
		if view != "VENDOR" {
			if err = staffRole(ctx, tx, workspace, "ARTISAN"); err != nil {
				return err
			}
			if has("ARTISAN_FIELD") {
				if err = count("assigned_appointments", `SELECT count(*) FROM artisan_service_bookings b
 JOIN artisan_service_slots t ON t.id=b.slot_id JOIN artisan_services s ON s.id=t.service_id
 WHERE s.workspace_id=$1 AND (t.worker_id=$2 OR EXISTS(SELECT FROM artisan_crew_assignments ca JOIN artisan_worker_shifts sh ON sh.id=ca.shift_id
 JOIN artisan_worker_checks q ON q.id=sh.qualification_id JOIN provider_staff g ON g.id=q.membership_id
 WHERE ca.booking_id=b.id AND ca.slot_id=t.id AND ca.released_at IS NULL AND g.account_id=$2 AND g.state='ACTIVE')) AND b.state='CONFIRMED' AND t.ends_at>now() AND t.closed_at IS NULL`, workspace, actor); err != nil {
					return err
				}
			}
			if has("ARTISAN_REPORTS") {
				if err = count("open_requests", `SELECT count(*) FROM artisan_job_requests j JOIN artisan_services s ON s.id=j.service_id WHERE s.workspace_id=$1 AND j.state='OPEN' AND (j.demand->>'deadline')::timestamptz>now()`, workspace); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, http.StatusOK, map[string]any{"view": view, "counts": counts})
}

func (s *svc) inviteStaff(w http.ResponseWriter, r *http.Request) {
	workspace, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var input struct {
		Email       string   `json:"email"`
		Permissions []string `json:"permissions"`
		Warehouse   *ids.ID  `json:"warehouse_id,omitempty"`
		Template    *ids.ID  `json:"template_id,omitempty"`
	}
	s.rt.Command(w, r, "staff.invite", &input, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		actor := domainkit.ActorID(ctx)
		if err := businessOwner(ctx, tx, workspace, actor); err != nil {
			return domainkit.Change{}, err
		}
		if err := requireStaffStepUp(ctx, tx); err != nil {
			return domainkit.Change{}, err
		}
		email := strings.ToLower(strings.TrimSpace(input.Email))
		address, err := mail.ParseAddress(email)
		if err != nil || address.Address != email || len(email) > 254 {
			return domainkit.Change{}, apperrors.InvalidRequest("Enter a valid staff email address.")
		}
		g := staffGrant{ID: ids.New(), Workspace: workspace, Template: input.Template, Permissions: input.Permissions, Warehouse: input.Warehouse, Email: email, State: "INVITED", Version: 1}
		if err = applyStaffTemplate(ctx, tx, &g); err != nil {
			return domainkit.Change{}, err
		}
		if err = checkStaffGrant(ctx, tx, &g); err != nil {
			return domainkit.Change{}, err
		}
		// Freeze the routing identity across retries, even for an email that
		// has yet to sign up. Only acceptance can bind the staff account.
		err = tx.QueryRow(ctx, `INSERT INTO provider_staff(id,workspace_id,invited_by,invitee_email,permissions,warehouse_id,notification_recipient,template_id)
 SELECT $1,$2,$3,$4,$5,$6,coalesce((SELECT id FROM domain_accounts WHERE email=$4),$7),$8
 WHERE NOT EXISTS(SELECT FROM domain_accounts WHERE id=$3 AND email=$4)
 ON CONFLICT DO NOTHING RETURNING expires_at,(SELECT coalesce(legal_name,'') FROM provider_workspaces WHERE id=$2)`, g.ID, workspace, actor, email, g.Permissions, g.Warehouse, ids.New(), g.Template).Scan(&g.Expires, &g.Company)
		if errors.Is(err, pgx.ErrNoRows) {
			return domainkit.Change{}, staffChanged()
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		if err = s.staffEvent(ctx, tx, g); err != nil {
			return domainkit.Change{}, err
		}
		return domainkit.Change{Body: g, Status: 201, Audit: &audit.Event{Action: "staff.invite", TargetType: "staff_membership", TargetID: g.ID}}, nil
	})
}

func (s *svc) staffList(owner bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		actor := domainkit.ActorID(ctx)
		query := "SELECT " + staffColumns + staffFrom + `JOIN domain_accounts a ON a.id=$1 AND a.status='ACTIVE' AND a.email_verified_at IS NOT NULL
 WHERE ($2::uuid IS NULL OR g.id<$2) AND ((g.account_id=a.id AND g.state='ACTIVE')
 OR (g.invitee_email=a.email AND g.state='INVITED' AND g.expires_at>now()))`
		var before *ids.ID
		if cursor := r.URL.Query().Get("before"); cursor != "" {
			id, err := ids.ParseV7(cursor)
			if err != nil {
				domainkit.Fail(w, r, apperrors.InvalidRequest("Invalid membership cursor."))
				return
			}
			before = &id
		}
		args := []any{actor, before}
		if owner {
			workspace, e := pathID(r)
			if e != nil {
				domainkit.Fail(w, r, e)
				return
			}
			if e = businessOwner(ctx, s.rt.Pool, workspace, actor); e != nil {
				domainkit.Fail(w, r, e)
				return
			}
			query = "SELECT " + staffColumns + staffFrom + "WHERE w.created_by=$1 AND ($2::uuid IS NULL OR g.id<$2) AND w.id=$3"
			args = append(args, workspace)
		}
		const pageSize = 50
		rows, err := s.rt.Pool.Query(ctx, query+" ORDER BY g.id DESC LIMIT 51", args...)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		items, err := pgx.CollectRows(rows, pgx.RowToStructByPos[staffGrant])
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		var next *ids.ID
		if len(items) > pageSize {
			items = items[:pageSize]
			next = &items[pageSize-1].ID
		}
		domainkit.Data(w, 200, map[string]any{"items": items, "next_before": next})
	}
}
func (s *svc) staffDecision(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, e := pathID(r)
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		var input struct {
			Version int64  `json:"version"`
			Reason  string `json:"reason,omitempty"`
		}
		s.rt.Command(w, r, "staff."+action, &input, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			actor := domainkit.ActorID(ctx)
			match := "g.invitee_email=a.email AND g.invited_by<>a.id AND g.state='INVITED' AND g.expires_at>clock_timestamp()"
			if action == "revoke" {
				match = "w.created_by=a.id AND g.state IN ('ACTIVE','INVITED')"
			}
			rows, err := tx.Query(ctx, "SELECT "+staffColumns+staffFrom+"JOIN domain_accounts a ON a.id=$2 AND a.status='ACTIVE' AND a.email_verified_at IS NOT NULL WHERE g.id=$1 AND "+match+" FOR UPDATE OF g FOR SHARE OF a,w", id, actor)
			if err != nil {
				return domainkit.Change{}, err
			}
			g, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[staffGrant])
			if errors.Is(err, pgx.ErrNoRows) {
				return domainkit.Change{}, missingStaff()
			}
			if err != nil {
				return domainkit.Change{}, err
			}
			if g.Version != input.Version {
				return domainkit.Change{}, staffChanged()
			}
			if action == "revoke" {
				if err = requireStaffStepUp(ctx, tx); err != nil {
					return domainkit.Change{}, err
				}
			}
			if action == "accept" {
				if g.Template != nil {
					var current bool
					err = tx.QueryRow(ctx, `SELECT true FROM provider_staff_templates WHERE workspace_id=$1 AND id=$2 AND retired_at IS NULL
  AND warehouse_id IS NOT DISTINCT FROM $3::uuid AND permissions=$4 FOR SHARE`, g.Workspace, g.Template, g.Warehouse, g.Permissions).Scan(&current)
					if errors.Is(err, pgx.ErrNoRows) {
						return domainkit.Change{}, staffChanged()
					}
					if err != nil {
						return domainkit.Change{}, err
					}
				}
				if err = checkStaffGrant(ctx, tx, &g); err != nil {
					return domainkit.Change{}, err
				}
			}
			if action == "revoke" && !jobText(input.Reason) {
				return domainkit.Change{}, apperrors.InvalidRequest("Record the reason for revocation.")
			}
			g.State = map[string]string{"accept": "ACTIVE", "decline": "DECLINED", "revoke": "REVOKED"}[action]
			g.Version++
			tag, err := tx.Exec(ctx, `UPDATE provider_staff SET state=$2,version=version+1,reason=nullif($3,''),
 account_id=CASE WHEN $2='ACTIVE' THEN $4 ELSE account_id END,
 accepted_at=CASE WHEN $2='ACTIVE' THEN now() ELSE accepted_at END,
 ended_at=CASE WHEN $2<>'ACTIVE' THEN now() END WHERE id=$1 AND ($2<>'ACTIVE' OR expires_at>clock_timestamp())`, id, g.State, input.Reason, actor)
			if database.IsUniqueViolation(err, "provider_staff_active") {
				return domainkit.Change{}, staffChanged()
			}
			if err != nil {
				return domainkit.Change{}, err
			}
			if tag.RowsAffected() != 1 {
				return domainkit.Change{}, staffChanged()
			}
			if action == "revoke" {
				if _, err = tx.Exec(ctx, "UPDATE vendor_pos_supervisors SET enabled=false WHERE membership_id=$1 AND enabled", g.ID); err != nil {
					return domainkit.Change{}, err
				}
				if err = s.handoverWorker(ctx, tx, g.ID); err != nil {
					return domainkit.Change{}, err
				}
			}
			if err = s.staffEvent(ctx, tx, g); err != nil {
				return domainkit.Change{}, err
			}
			return domainkit.Change{Body: g, Audit: &audit.Event{Action: "staff." + action, TargetType: "staff_membership", TargetID: id}}, nil
		})
	}
}

func (s *svc) expireStaff(ctx context.Context) error {
	return database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `WITH due AS (SELECT id FROM provider_staff WHERE state='INVITED' AND expires_at<=now() LIMIT 100 FOR UPDATE SKIP LOCKED)
 UPDATE provider_staff g SET state='EXPIRED',ended_at=now(),version=version+1 FROM due WHERE g.id=due.id RETURNING g.id,g.workspace_id,g.version`)
		if err != nil {
			return err
		}
		list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (staffGrant, error) {
			g := staffGrant{State: "EXPIRED"}
			err := row.Scan(&g.ID, &g.Workspace, &g.Version)
			return g, err
		})
		if err != nil {
			return err
		}
		for _, g := range list {
			if err = s.staffEvent(ctx, tx, g); err != nil {
				return err
			}
		}
		return nil
	})
}
