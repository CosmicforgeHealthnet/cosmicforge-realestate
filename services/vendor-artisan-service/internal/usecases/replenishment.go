package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

// Rules are advisory. A zero target with a zero threshold disables the rule
// while retaining its version so stale edits still fail.
func (s *svc) setReplenishment(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Warehouse ids.ID `json:"warehouse_id"`
		SKU       ids.ID `json:"sku_id"`
		Unit      string `json:"unit"`
		Threshold string `json:"threshold"`
		Target    string `json:"target"`
		Version   int64  `json:"expected_version"`
	}
	s.rt.Command(w, r, "vendor.inventory.replenishment", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if in.Warehouse.ValidateV7() != nil || in.SKU.ValidateV7() != nil || in.Version < 0 ||
			in.Threshold != "0" && !validStockQuantity(in.Threshold, in.Unit) || in.Target != "0" && !validStockQuantity(in.Target, in.Unit) {
			return domainkit.Change{}, apperrors.InvalidRequest("Choose a warehouse, SKU and valid stock quantities.")
		}
		low, _ := new(big.Rat).SetString(in.Threshold)
		target, _ := new(big.Rat).SetString(in.Target)
		if target.Cmp(low) <= 0 && (target.Sign() != 0 || low.Sign() != 0) {
			return domainkit.Change{}, apperrors.InvalidRequest("The target must exceed the threshold. Set both to zero to disable.")
		}
		actor := domainkit.ActorID(ctx)
		var workspace ids.ID
		err := tx.QueryRow(ctx, `SELECT w.workspace_id FROM vendor_warehouses w
 JOIN provider_workspace_memberships m ON m.workspace_id=w.workspace_id AND m.account_id=$3 AND m.membership='OWNER'
 JOIN vendor_product_skus k ON k.workspace_id=w.workspace_id AND k.variant_id=$2
 JOIN vendor_products p ON p.id=k.product_id AND p.state<>'ARCHIVED' AND p.recall_state=''
 JOIN vendor_product_versions v ON v.product_id=p.id AND v.version=p.version
 WHERE w.id=$1 AND w.closed_at IS NULL AND v.payload->'attributes'->>'unit_of_sale'=$4
 AND v.payload->'variants' @> jsonb_build_array(jsonb_build_object('id',k.variant_id))
 FOR SHARE OF w,m,p`, in.Warehouse, in.SKU, actor, in.Unit).Scan(&workspace)
		if errors.Is(err, pgx.ErrNoRows) {
			return domainkit.Change{}, apperrors.NotFound("SKU_NOT_FOUND", "Check the warehouse, SKU and unit.")
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		var id ids.ID
		if in.Version == 0 {
			err = tx.QueryRow(ctx, `INSERT INTO vendor_replenishment_rules(id,workspace_id,warehouse_id,sku_id,unit,threshold,target,version,changed_by)
 VALUES($1,$2,$3,$4,$5,$6::text::numeric,$7::text::numeric,1,$8)
 ON CONFLICT(warehouse_id,sku_id,unit) DO NOTHING RETURNING id`, ids.New(), workspace, in.Warehouse, in.SKU, in.Unit, in.Threshold, in.Target, actor).Scan(&id)
		} else {
			err = tx.QueryRow(ctx, `UPDATE vendor_replenishment_rules SET threshold=$5::text::numeric,target=$6::text::numeric,
 version=version+1,changed_by=$7,updated_at=now() WHERE warehouse_id=$1 AND sku_id=$2 AND unit=$3 AND version=$4 RETURNING id`,
				in.Warehouse, in.SKU, in.Unit, in.Version, in.Threshold, in.Target, actor).Scan(&id)
		}
		if errors.Is(err, pgx.ErrNoRows) {
			return domainkit.Change{}, apperrors.Conflict("RULE_CHANGED", "Refresh the warehouse stock rule before saving.")
		}
		return domainkit.Change{Body: map[string]any{"id": id, "version": in.Version + 1}, Audit: &audit.Event{Action: "vendor.inventory.replenishment", TargetType: "replenishment_rule", TargetID: id}}, err
	})
}

func (s *svc) replenishment(w http.ResponseWriter, r *http.Request) {
	workspace, err := ids.ParseV7(r.URL.Query().Get("workspace_id"))
	if err != nil {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a workspace."))
		return
	}
	rows, err := s.rt.Pool.Query(r.Context(), `SELECT jsonb_build_object('id',rule.id,'warehouse_id',rule.warehouse_id,
 'sku_id',rule.sku_id,'unit',rule.unit,'version',rule.version,'threshold',trim_scale(rule.threshold)::text,
 'target',trim_scale(rule.target)::text,'available',trim_scale(stock.available)::text,
 'suggested',CASE WHEN rule.target>0 AND stock.available<=rule.threshold THEN trim_scale(rule.target-stock.available)::text ELSE '0' END)
 FROM vendor_replenishment_rules rule
 JOIN provider_workspace_memberships m ON m.workspace_id=rule.workspace_id AND m.account_id=$2 AND m.membership='OWNER'
 JOIN vendor_product_skus k ON k.workspace_id=rule.workspace_id AND k.variant_id=rule.sku_id
 JOIN vendor_products p ON p.id=k.product_id AND p.state<>'ARCHIVED'
 JOIN vendor_product_versions v ON v.product_id=p.id AND v.version=p.version
 CROSS JOIN LATERAL (SELECT coalesce(sum(l.on_hand-h.held),0) available FROM vendor_stock_lots l
 CROSS JOIN LATERAL (SELECT coalesce(sum(qty),0) held FROM vendor_stock_reservations
 WHERE lot_id=l.id AND state='HELD' AND expires_at>now()) h
 WHERE l.warehouse_id=rule.warehouse_id AND l.sku_id=rule.sku_id AND l.unit=rule.unit AND l.owner_ref='VENDOR'
 AND (l.expires_at IS NULL OR l.expires_at>now())) stock
 WHERE rule.workspace_id=$1 AND v.payload->'attributes'->>'unit_of_sale'=rule.unit
 AND v.payload->'variants' @> jsonb_build_array(jsonb_build_object('id',k.variant_id))
 ORDER BY (rule.target>0 AND stock.available<=rule.threshold) DESC,rule.id LIMIT 500`, workspace, domainkit.ActorID(r.Context()))
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, pgx.RowTo[json.RawMessage])
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": list})
}
