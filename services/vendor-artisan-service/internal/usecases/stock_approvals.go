package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

func stockRuleChanged() error {
	return apperrors.Conflict("STOCK_APPROVAL_CHANGED", "Refresh the warehouse rule and obtain a current independent stock check.")
}

const currentStockReviewer = ` JOIN provider_staff st ON st.id=r.membership_id AND st.version=r.membership_version
 AND st.workspace_id=r.workspace_id AND st.warehouse_id=r.warehouse_id AND st.state='ACTIVE'
 AND st.permissions @> ARRAY['VENDOR_WAREHOUSE','VENDOR_REPORTS']::text[]
 JOIN domain_accounts a ON a.id=st.account_id AND a.status='ACTIVE' AND a.email_verified_at IS NOT NULL `

func (s *svc) stockRules(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	workspace, err := pathID(r)
	if err == nil {
		err = businessOwner(ctx, s.rt.Pool, workspace, domainkit.ActorID(ctx))
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	rows, err := s.rt.Pool.Query(ctx, `SELECT DISTINCT ON (q.warehouse_id) to_jsonb(q)||jsonb_build_object('state',
 CASE WHEN q.membership_id IS NULL THEN 'RETIRED' WHEN EXISTS(SELECT FROM provider_stock_approval_rules r `+
		currentStockReviewer+` WHERE r.id=q.id) THEN 'ACTIVE' ELSE 'REASSIGN' END)
 FROM provider_stock_approval_rules q WHERE q.workspace_id=$1 ORDER BY q.warehouse_id,q.version DESC`, workspace)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	items, err := pgx.CollectRows(rows, pgx.RowTo[json.RawMessage])
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, 200, map[string]any{"items": items})
}

func (s *svc) changeStockRule(w http.ResponseWriter, r *http.Request) {
	workspace, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in struct {
		Warehouse ids.ID  `json:"warehouse_id"`
		Member    *ids.ID `json:"membership_id"`
		Version   int64   `json:"expected_version"`
		Action    string  `json:"action"`
		Reason    string  `json:"reason"`
	}
	s.rt.Command(w, r, "stock.approval_rule.change", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		actor := domainkit.ActorID(ctx)
		reason := strings.TrimSpace(in.Reason)
		if len(reason) < 3 || len(reason) > 500 || in.Version < 0 || (in.Action != "REQUIRE" && in.Action != "RETIRE") || (in.Action == "REQUIRE") != (in.Member != nil) {
			return domainkit.Change{}, apperrors.InvalidRequest("Choose REQUIRE with a reviewer or RETIRE without one, and explain the change.")
		}
		if err := businessOwner(ctx, tx, workspace, actor); err != nil {
			return domainkit.Change{}, err
		}
		if err := requireStaffStepUp(ctx, tx); err != nil {
			return domainkit.Change{}, err
		}
		if err := staffRole(ctx, tx, workspace, "VENDOR"); err != nil {
			return domainkit.Change{}, err
		}
		var open bool
		err := tx.QueryRow(ctx, `SELECT closed_at IS NULL FROM vendor_warehouses WHERE workspace_id=$1 AND id=$2 FOR UPDATE`, workspace, in.Warehouse).Scan(&open)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && !open && in.Member != nil {
			return domainkit.Change{}, stockRuleChanged()
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		var version int64
		var active bool
		err = tx.QueryRow(ctx, `SELECT version,membership_id IS NOT NULL FROM provider_stock_approval_rules
 WHERE warehouse_id=$1 ORDER BY version DESC LIMIT 1`, in.Warehouse).Scan(&version, &active)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return domainkit.Change{}, err
		}
		if version != in.Version || !active && in.Member == nil {
			return domainkit.Change{}, stockRuleChanged()
		}
		var memberVersion *int64
		if in.Member != nil {
			err = tx.QueryRow(ctx, `SELECT st.version FROM provider_staff st JOIN domain_accounts a ON a.id=st.account_id
 WHERE st.id=$1 AND st.workspace_id=$2 AND st.warehouse_id=$3 AND st.state='ACTIVE'
 AND a.id<>$4 AND a.status='ACTIVE' AND a.email_verified_at IS NOT NULL
 AND st.permissions @> ARRAY['VENDOR_WAREHOUSE','VENDOR_REPORTS']::text[] FOR SHARE OF st,a`, in.Member, workspace, in.Warehouse, actor).Scan(&memberVersion)
			if errors.Is(err, pgx.ErrNoRows) {
				return domainkit.Change{}, stockRuleChanged()
			}
			if err != nil {
				return domainkit.Change{}, err
			}
		}
		id := ids.New()
		_, err = tx.Exec(ctx, `INSERT INTO provider_stock_approval_rules(id,workspace_id,warehouse_id,version,membership_id,membership_version,owner_id,reason)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, id, workspace, in.Warehouse, version+1, in.Member, memberVersion, actor, reason)
		return domainkit.Change{Status: 201, Body: map[string]any{"id": id, "version": version + 1, "action": in.Action}, Audit: &audit.Event{Action: "stock.approval_rule.changed", TargetType: "stock_approval_rule", TargetID: id}}, err
	})
}

// The named reviewer sees only open counts in their own warehouse. They
// cannot validate their own observation, change balances or approve funds.
const assignedStockChecks = ` FROM provider_stock_approval_rules r ` + currentStockReviewer + `
 JOIN vendor_warehouses w ON w.id=r.warehouse_id AND w.closed_at IS NULL
 JOIN provider_workspaces b ON b.id=r.workspace_id AND b.closed_at IS NULL AND b.created_by=r.owner_id
 JOIN domain_accounts o ON o.id=b.created_by AND o.status='ACTIVE' AND o.email_verified_at IS NOT NULL
 JOIN vendor_stock_lots l ON l.warehouse_id=w.id AND l.owner_ref='VENDOR'
 JOIN vendor_stock_counts c ON c.lot_id=l.id AND c.version=l.version AND c.expected=l.on_hand
 JOIN provider_staff maker ON maker.id=c.membership_id AND maker.state='ACTIVE' AND maker.account_id=c.counted_by
 AND maker.warehouse_id=w.id AND 'VENDOR_WAREHOUSE'=ANY(maker.permissions)
 WHERE st.account_id=$1 AND c.counted_by<>$1 AND b.created_by<>$1
 AND NOT EXISTS(SELECT FROM provider_stock_approval_rules n WHERE n.warehouse_id=w.id AND n.version>r.version)
 AND NOT EXISTS(SELECT FROM vendor_stock_adjustments d WHERE d.count_id=c.id)
 AND NOT EXISTS(SELECT FROM provider_stock_counterchecks h WHERE h.count_id=c.id AND h.rule_id=r.id) `

func (s *svc) assignedCounts(w http.ResponseWriter, r *http.Request) {
	s.privatePage(w, r, `SELECT c.id,jsonb_build_object('count_id',c.id,'rule_id',r.id,'warehouse_id',w.id,'lot_id',l.id,
 'batch',l.batch,'unit',l.unit,'counted',c.counted::text,'expected',c.expected::text,'version',c.version)`+assignedStockChecks+
		` AND EXISTS (SELECT FROM provider_role_grants g JOIN provider_category_grants cg ON cg.role_id=g.id
 JOIN provider_eligibility_reviews v ON v.category_case_id=cg.category_case_id WHERE g.workspace_id=b.id AND g.role='VENDOR'
 AND g.state='ACTIVE' AND cg.state='ACTIVE' AND v.state='APPROVED' AND v.expires_at>clock_timestamp())
 AND ($2::uuid IS NULL OR c.id<$2) ORDER BY c.id DESC LIMIT 51`)
}

func (s *svc) verifyStockCount(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Count  ids.ID `json:"count_id"`
		Rule   ids.ID `json:"rule_id"`
		Reason string `json:"reason"`
	}
	s.rt.Command(w, r, "stock.count.verify", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		actor := domainkit.ActorID(ctx)
		reason := strings.TrimSpace(in.Reason)
		if len(reason) < 3 || len(reason) > 500 {
			return domainkit.Change{}, apperrors.InvalidRequest("Explain the independent check.")
		}
		if err := requireStaffStepUp(ctx, tx); err != nil {
			return domainkit.Change{}, err
		}
		var workspace ids.ID
		err := tx.QueryRow(ctx, `SELECT r.workspace_id`+assignedStockChecks+` AND c.id=$2 AND r.id=$3 FOR SHARE OF w,st,a,b,o,maker FOR UPDATE OF l`, actor, in.Count, in.Rule).Scan(&workspace)
		if errors.Is(err, pgx.ErrNoRows) {
			return domainkit.Change{}, stockRuleChanged()
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		if err = staffRole(ctx, tx, workspace, "VENDOR"); err != nil {
			return domainkit.Change{}, err
		}
		// Re-read after acquiring both warehouse and lot locks to exclude a
		// concurrent change of reviewer, retirement or final owner decision.
		result, err := tx.Exec(ctx, `INSERT INTO provider_stock_counterchecks(count_id,rule_id,checked_by,reason)
 SELECT c.id,r.id,$1,$4`+assignedStockChecks+` AND c.id=$2 AND r.id=$3 ON CONFLICT DO NOTHING`, actor, in.Count, in.Rule, reason)
		if err != nil {
			return domainkit.Change{}, err
		}
		if result.RowsAffected() != 1 {
			return domainkit.Change{}, stockRuleChanged()
		}
		return domainkit.Change{Status: 201, Body: map[string]any{"count_id": in.Count, "rule_id": in.Rule, "state": "CHECKED"}, Audit: &audit.Event{Action: "stock.count.checked", TargetType: "stock_count", TargetID: in.Count}}, nil
	})
}

// Called only after locking the warehouse and lot. A departed reviewer
// invalidates their check and leaves the rule in force until replaced.
func requireStockCheck(ctx context.Context, tx pgx.Tx, lot, count, owner ids.ID) error {
	var rule ids.ID
	var required bool
	err := tx.QueryRow(ctx, `SELECT r.id,r.membership_id IS NOT NULL FROM provider_stock_approval_rules r
 JOIN vendor_stock_lots l ON l.warehouse_id=r.warehouse_id WHERE l.id=$1 ORDER BY r.version DESC LIMIT 1`, lot).Scan(&rule, &required)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !required {
		return nil
	}
	if err != nil {
		return err
	}
	var ok bool
	err = tx.QueryRow(ctx, `SELECT true FROM provider_stock_approval_rules r `+currentStockReviewer+`
 JOIN provider_stock_counterchecks h ON h.rule_id=r.id AND h.checked_by=st.account_id
 JOIN vendor_stock_counts c ON c.id=h.count_id AND c.counted_by<>h.checked_by
 WHERE r.id=$1 AND h.count_id=$2 AND r.owner_id=$3 AND h.checked_by<>$3 FOR SHARE OF st,a`, rule, count, owner).Scan(&ok)
	if errors.Is(err, pgx.ErrNoRows) {
		return stockRuleChanged()
	}
	return err
}
