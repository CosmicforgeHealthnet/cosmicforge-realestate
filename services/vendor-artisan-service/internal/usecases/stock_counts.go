package usecases

import (
	"context"
	"errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
	"net/http"
	"strings"
)

func countChanged() error {
	return apperrors.Conflict("COUNT_CHANGED", "Check the branch, lot version, reserved quantity and count decision.")
}

const counterAccess = ` FROM vendor_stock_lots l JOIN vendor_warehouses w ON w.id=l.warehouse_id AND w.closed_at IS NULL
 JOIN provider_staff st ON st.warehouse_id=w.id AND st.account_id=$1 AND st.state='ACTIVE' AND 'VENDOR_WAREHOUSE'=ANY(st.permissions)
 JOIN provider_workspaces b ON b.id=w.workspace_id AND b.closed_at IS NULL
 JOIN domain_accounts a ON a.id=st.account_id AND a.status='ACTIVE' AND a.email_verified_at IS NOT NULL
 JOIN domain_accounts o ON o.id=b.created_by AND o.status='ACTIVE' AND o.email_verified_at IS NOT NULL
 WHERE l.owner_ref='VENDOR' AND EXISTS (SELECT FROM provider_role_grants g JOIN provider_category_grants c ON c.role_id=g.id
 JOIN provider_eligibility_reviews v ON v.category_case_id=c.category_case_id
 WHERE g.workspace_id=b.id AND g.role='VENDOR' AND g.state='ACTIVE' AND c.state='ACTIVE' AND v.state='APPROVED' AND v.expires_at>clock_timestamp())`

// Counters get their assigned batches without expected quantities, customer
// references, costs or other branches. The submitted version pins the balance.
func (s *svc) countingLots(w http.ResponseWriter, r *http.Request) {
	s.privatePage(w, r, `SELECT l.id,jsonb_build_object('lot_id',l.id,'warehouse_id',l.warehouse_id,'sku_id',l.sku_id,'batch',l.batch,
 'bin_id',l.bin_id,'unit',l.unit,'version',l.version,'serial',l.serial)`+counterAccess+` AND ($2::uuid IS NULL OR l.id<$2) ORDER BY l.id DESC LIMIT 51`)
}

func (s *svc) submitCount(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Lot     ids.ID `json:"lot_id"`
		Version int64  `json:"version"`
		Qty     string `json:"qty"`
		Unit    string `json:"unit"`
		Reason  string `json:"reason"`
	}
	s.rt.Command(w, r, "vendor.inventory.count", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		reason := strings.TrimSpace(in.Reason)
		if len(reason) < 3 || len(reason) > 500 || in.Qty != "0" && !validStockQuantity(in.Qty, in.Unit) {
			return domainkit.Change{}, apperrors.InvalidRequest("Supply the observed quantity, unit and reason.")
		}
		var workspace, member ids.ID
		e := tx.QueryRow(ctx, `SELECT l.workspace_id,st.id`+counterAccess+` AND l.id=$2 AND l.version=$3 AND l.unit=$4 AND (l.serial IS NULL OR $5='0' OR $5='1' AND l.on_hand=1)
   FOR SHARE OF st,w,b,a,o,l`, domainkit.ActorID(ctx), in.Lot, in.Version, in.Unit, in.Qty).Scan(&workspace, &member)
		if errors.Is(e, pgx.ErrNoRows) {
			return domainkit.Change{}, countChanged()
		}
		if e != nil {
			return domainkit.Change{}, e
		}
		if e = staffRole(ctx, tx, workspace, "VENDOR"); e != nil {
			return domainkit.Change{}, e
		}
		id := ids.New()
		_, e = tx.Exec(ctx, `INSERT INTO vendor_stock_counts(id,lot_id,version,expected,counted,reason,counted_by,membership_id)
 SELECT $1,id,version,on_hand,$3::text::numeric,$4,$5,$6 FROM vendor_stock_lots WHERE id=$2`, id, in.Lot, in.Qty, reason, domainkit.ActorID(ctx), member)
		return domainkit.Change{Status: 201, Body: map[string]any{"id": id, "state": "PENDING"}, Audit: &audit.Event{Action: "vendor.inventory.counted", TargetType: "stock_count", TargetID: id}}, e
	})
}

func (s *svc) stockCounts(w http.ResponseWriter, r *http.Request) {
	s.privatePage(w, r, `SELECT c.id,jsonb_build_object('id',c.id,'lot_id',l.id,'warehouse_id',l.warehouse_id,'unit',l.unit,'version',c.version,
 'expected',c.expected::text,'counted',c.counted::text,'reason',c.reason,'created_at',c.created_at,'counted_by',c.counted_by,
 'state',coalesce(a.decision,CASE WHEN l.version<>c.version THEN 'STALE' ELSE 'PENDING' END),'reviewed_at',a.reviewed_at,
 'reviewer',a.reviewer,'review_reason',a.reason,'adjustment',a.delta::text)
 FROM vendor_stock_counts c JOIN vendor_stock_lots l ON l.id=c.lot_id
 JOIN provider_workspace_memberships m ON m.workspace_id=l.workspace_id AND m.account_id=$1 AND m.membership='OWNER'
 LEFT JOIN vendor_stock_adjustments a ON a.count_id=c.id WHERE ($2::uuid IS NULL OR c.id<$2) ORDER BY c.id DESC LIMIT 51`)
}

func (s *svc) decideCount(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Count    ids.ID `json:"count_id"`
		Decision string `json:"decision"`
		Reason   string `json:"reason"`
	}
	s.rt.Command(w, r, "vendor.inventory.adjust", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if e := requireStaffStepUp(ctx, tx); e != nil {
			return domainkit.Change{}, e
		}
		reason := strings.TrimSpace(in.Reason)
		if len(reason) < 3 || len(reason) > 500 || in.Decision != "APPROVE" && in.Decision != "DECLINE" {
			return domainkit.Change{}, apperrors.InvalidRequest("Approve or decline with a reason.")
		}
		actor := domainkit.ActorID(ctx)
		var lot, workspace ids.ID
		e := tx.QueryRow(ctx, `SELECT l.id,l.workspace_id FROM vendor_stock_counts c JOIN vendor_stock_lots l ON l.id=c.lot_id
 JOIN provider_workspace_memberships m ON m.workspace_id=l.workspace_id AND m.account_id=$2 AND m.membership='OWNER'
 JOIN vendor_warehouses w ON w.id=l.warehouse_id JOIN provider_staff st ON st.id=c.membership_id
 WHERE c.id=$1 AND c.counted_by<>$2 AND ($3='DECLINE' OR (w.closed_at IS NULL AND st.state='ACTIVE' AND st.warehouse_id=w.id
 AND st.account_id=c.counted_by AND 'VENDOR_WAREHOUSE'=ANY(st.permissions) AND l.version=c.version AND l.on_hand=c.expected))
 FOR UPDATE OF l FOR SHARE OF st,w`, in.Count, actor, in.Decision).Scan(&lot, &workspace)
		if errors.Is(e, pgx.ErrNoRows) {
			return domainkit.Change{}, countChanged()
		}
		if e != nil {
			return domainkit.Change{}, e
		}
		if in.Decision == "APPROVE" {
			if e = requireStockCheck(ctx, tx, lot, in.Count, actor); e != nil {
				return domainkit.Change{}, e
			}
			if e = staffRole(ctx, tx, workspace, "VENDOR"); e != nil {
				return domainkit.Change{}, e
			}
		}
		tag, e := tx.Exec(ctx, `INSERT INTO vendor_stock_adjustments(count_id,reviewer,decision,reason,delta)
 SELECT id,$2,$3,$4,CASE WHEN $3='APPROVE' THEN counted-expected ELSE 0 END FROM vendor_stock_counts WHERE id=$1
 ON CONFLICT DO NOTHING`, in.Count, actor, in.Decision, reason)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, countChanged()
		}
		if in.Decision == "APPROVE" {
			tag, e = tx.Exec(ctx, `UPDATE vendor_stock_lots l SET on_hand=c.counted,version=l.version+1 FROM vendor_stock_counts c
 WHERE l.id=$1 AND c.id=$2 AND c.counted>=(SELECT coalesce(sum(qty),0) FROM vendor_stock_reservations
 WHERE lot_id=l.id AND state='HELD' AND expires_at>clock_timestamp())`, lot, in.Count)
			if e != nil {
				return domainkit.Change{}, e
			}
			if tag.RowsAffected() != 1 {
				return domainkit.Change{}, countChanged()
			}
		}
		return domainkit.Change{Status: 200, Body: map[string]any{"id": in.Count, "state": in.Decision}, Audit: &audit.Event{Action: "vendor.inventory.reviewed", TargetType: "stock_count", TargetID: in.Count}}, nil
	})
}
