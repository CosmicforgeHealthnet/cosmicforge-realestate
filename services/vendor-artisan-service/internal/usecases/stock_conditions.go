package usecases

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

func conditionConflict() error {
	return apperrors.Conflict("STOCK_CONDITION_CHANGED", "Check the lot version, warehouse assignment, available units and inspection state.")
}

func (s *svc) isolateStock(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Lot       ids.ID `json:"lot_id"`
		Version   int64  `json:"version"`
		Qty       string `json:"qty"`
		Unit      string `json:"unit"`
		Condition string `json:"condition"`
		Reason    string `json:"reason"`
	}
	s.rt.Command(w, r, "vendor.inventory.isolate", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		reason := strings.TrimSpace(in.Reason)
		if !validStockQuantity(in.Qty, in.Unit) || len(reason) < 3 || len(reason) > 500 || (in.Condition != "DAMAGED" && in.Condition != "QUARANTINE") {
			return domainkit.Change{}, apperrors.InvalidRequest("Specify a condition, a positive quantity and an inspection reason.")
		}
		actor, id := domainkit.ActorID(ctx), ids.New()
		var lot ids.ID
		err := tx.QueryRow(ctx, `SELECT l.id FROM vendor_stock_lots l JOIN vendor_warehouses w ON w.id=l.warehouse_id
 WHERE l.id=$1 AND l.version=$2 AND l.owner_ref='VENDOR' AND w.closed_at IS NULL AND l.unit=$3
 AND (EXISTS (SELECT FROM provider_workspace_memberships m WHERE m.workspace_id=l.workspace_id AND m.account_id=$4 AND m.membership='OWNER')
 OR EXISTS(SELECT FROM provider_staff g WHERE g.workspace_id=l.workspace_id AND g.warehouse_id=w.id AND g.account_id=$4
 AND g.state='ACTIVE' AND 'VENDOR_WAREHOUSE'=ANY(g.permissions) FOR SHARE OF g))
 FOR UPDATE OF l FOR SHARE OF w`, in.Lot, in.Version, in.Unit, actor).Scan(&lot)
		if errors.Is(err, pgx.ErrNoRows) {
			return domainkit.Change{}, conditionConflict()
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		// A fresh statement is needed after waiting for a competing hold to commit.
		tag, err := tx.Exec(ctx, `WITH isolated AS (
 UPDATE vendor_stock_lots l SET version=version+1 WHERE id=$1 AND on_hand >= $2::text::numeric+
 (SELECT coalesce(sum(qty),0) FROM vendor_stock_reservations WHERE lot_id=l.id AND state='HELD' AND expires_at>clock_timestamp()) RETURNING version
 ), hold AS (
 INSERT INTO vendor_stock_reservations(id,lot_id,qty,created_by,expires_at,state)
 SELECT $3,$1,$2::text::numeric,$4,'infinity','HELD' FROM isolated RETURNING *
 ), journal AS (
 INSERT INTO vendor_stock_movements(id,lot_id,reservation_id,action,qty,actor_id)
 SELECT $5,lot_id,id,'HOLD',qty,$4 FROM hold RETURNING reservation_id)
 INSERT INTO vendor_condition_holds(reservation_id,condition,reason,lot_version)
 SELECT reservation_id,$6,$7,version FROM journal CROSS JOIN isolated`, lot, in.Qty, id, actor, ids.New(), in.Condition, reason)
		if err != nil {
			return domainkit.Change{}, err
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, conditionConflict()
		}
		return domainkit.Change{Status: 201, Body: map[string]any{"id": id, "lot_id": lot, "condition": in.Condition, "version": in.Version + 1}, Audit: &audit.Event{Action: "vendor.inventory.isolated", TargetType: "stock_reservation", TargetID: id}}, nil
	})
}

func (s *svc) clearCondition(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in struct {
		Version  int64  `json:"version"`
		Findings string `json:"findings"`
	}
	s.rt.Command(w, r, "vendor.inventory.inspect", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		findings := strings.TrimSpace(in.Findings)
		if len(findings) < 3 || len(findings) > 500 {
			return domainkit.Change{}, apperrors.InvalidRequest("Record the inspection findings before releasing goods.")
		}
		if err := requireStaffStepUp(ctx, tx); err != nil {
			return domainkit.Change{}, err
		}
		actor, inspection := domainkit.ActorID(ctx), ids.New()
		var lot, workspace ids.ID
		err := tx.QueryRow(ctx, `SELECT l.id,l.workspace_id FROM vendor_condition_holds c JOIN vendor_stock_reservations h ON h.id=c.reservation_id
 JOIN vendor_stock_lots l ON l.id=h.lot_id JOIN provider_workspace_memberships m ON m.workspace_id=l.workspace_id
 JOIN vendor_product_skus sk ON sk.variant_id=l.sku_id AND sk.workspace_id=l.workspace_id JOIN vendor_products p ON p.id=sk.product_id
 JOIN vendor_warehouses w ON w.id=l.warehouse_id
 WHERE c.reservation_id=$1 AND h.state='HELD' AND h.expires_at='infinity' AND m.account_id=$2 AND m.membership='OWNER'
 AND l.version=$3 AND w.closed_at IS NULL AND l.owner_ref='VENDOR' AND p.recall_state='' AND p.state<>'ARCHIVED'
 AND (l.expires_at IS NULL OR l.expires_at>clock_timestamp())
 FOR UPDATE OF l,h FOR SHARE OF w,p`, id, actor, in.Version).Scan(&lot, &workspace)
		if errors.Is(err, pgx.ErrNoRows) {
			return domainkit.Change{}, conditionConflict()
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		if err = staffRole(ctx, tx, workspace, "VENDOR"); err != nil {
			return domainkit.Change{}, err
		}
		_, err = tx.Exec(ctx, `WITH released AS (
 UPDATE vendor_stock_reservations SET state='RELEASED' WHERE id=$1 RETURNING *
 ), journal AS (
 INSERT INTO vendor_stock_movements(id,lot_id,reservation_id,action,qty,actor_id)
 SELECT $2,lot_id,id,'RELEASE',qty,$3 FROM released RETURNING lot_id,reservation_id
 ), inspected AS (
 UPDATE vendor_stock_lots l SET version=version+1 FROM journal j WHERE l.id=j.lot_id RETURNING l.version,j.reservation_id)
 INSERT INTO vendor_condition_clearances(reservation_id,approved_by,inspection_ref,findings,lot_version)
 SELECT reservation_id,$3,$4,$5,version FROM inspected`, id, ids.New(), actor, inspection, findings)
		if err != nil {
			return domainkit.Change{}, err
		}
		return domainkit.Change{Body: map[string]any{"id": id, "lot_id": lot, "state": "RELEASED", "version": in.Version + 1, "inspection_id": inspection}, Audit: &audit.Event{Action: "vendor.inventory.inspected", TargetType: "stock_reservation", TargetID: id}}, nil
	})
}

func (s *svc) conditionHistory(w http.ResponseWriter, r *http.Request) {
	s.privatePage(w, r, `SELECT c.reservation_id,jsonb_build_object('id',c.reservation_id,'lot_id',l.id,'warehouse_id',l.warehouse_id,
 'condition',c.condition,'reason',c.reason,'recorded_at',c.recorded_at,'reported_by',h.created_by,'state',h.state,
 'qty',h.qty::text,'unit',l.unit,'version',l.version,'recorded_version',c.lot_version,'inspection_id',i.inspection_ref,
 'approved_by',i.approved_by,'approved_at',i.approved_at,'findings',i.findings,'inspection_version',i.lot_version)
 FROM vendor_condition_holds c JOIN vendor_stock_reservations h ON h.id=c.reservation_id
 JOIN vendor_stock_lots l ON l.id=h.lot_id JOIN provider_workspace_memberships m ON m.workspace_id=l.workspace_id
 LEFT JOIN vendor_condition_clearances i ON i.reservation_id=h.id
 WHERE m.account_id=$1 AND m.membership='OWNER' AND ($2::uuid IS NULL OR c.reservation_id<$2) ORDER BY c.reservation_id DESC LIMIT 51`)
}
