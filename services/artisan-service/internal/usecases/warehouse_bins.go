package usecases

import (
	"context"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
	"net/http"
	"strings"
)

func (s *svc) listBins(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	s.privatePage(w, r, `SELECT b.id,jsonb_build_object('id',b.id,'label',b.label,'retired_at',b.retired_at,
 'lots',(SELECT count(*) FROM vendor_stock_lots l WHERE l.bin_id=b.id AND l.on_hand>0))
 FROM vendor_bins b JOIN vendor_warehouses w ON w.id=b.warehouse_id
 JOIN provider_workspace_memberships m ON m.workspace_id=w.workspace_id AND m.membership='OWNER'
 WHERE m.account_id=$1 AND w.id=$3 AND ($2::uuid IS NULL OR b.id<$2) ORDER BY b.id DESC LIMIT 51`, id)
}

func (s *svc) binCommand(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		warehouse, err := pathID(r)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		var in struct {
			Label   string `json:"label"`
			Bin     ids.ID `json:"bin_id"`
			Lot     ids.ID `json:"lot_id"`
			Version int64  `json:"version"`
		}
		s.rt.Command(w, r, "vendor.bin."+action, &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			if _, err := lockWarehouse(ctx, tx, warehouse); err != nil {
				return domainkit.Change{}, err
			}
			id, status := in.Bin, 200
			body := map[string]any{"warehouse_id": warehouse}
			switch action {
			case "create":
				label := strings.TrimSpace(in.Label)
				if label == "" || len(label) > 60 {
					return domainkit.Change{}, apperrors.InvalidRequest("Choose a bin label of 1 to 60 bytes.")
				}
				id, status = ids.New(), 201
				tag, e := tx.Exec(ctx, `INSERT INTO vendor_bins(id,warehouse_id,label)
 SELECT $1,id,$3 FROM vendor_warehouses WHERE id=$2 AND bin_capacity>
 (SELECT count(*) FROM vendor_bins WHERE warehouse_id=$2 AND retired_at IS NULL)
 ON CONFLICT DO NOTHING`, id, warehouse, label)
				if e != nil {
					return domainkit.Change{}, e
				}
				if tag.RowsAffected() != 1 {
					return domainkit.Change{}, warehouseChanged()
				}
				body["label"] = label
			case "retire":
				tag, e := tx.Exec(ctx, `UPDATE vendor_bins b SET retired_at=clock_timestamp()
 WHERE id=$1 AND warehouse_id=$2 AND retired_at IS NULL AND NOT EXISTS(SELECT FROM vendor_stock_lots WHERE bin_id=b.id AND on_hand>0)`, id, warehouse)
				if e != nil {
					return domainkit.Change{}, e
				}
				if tag.RowsAffected() != 1 {
					return domainkit.Change{}, warehouseChanged()
				}
				// Empty batches may be replenished later. Preserve their historical movements.
				if _, e = tx.Exec(ctx, `UPDATE vendor_stock_lots SET bin_id=NULL,version=version+1 WHERE bin_id=$1`, id); e != nil {
					return domainkit.Change{}, e
				}
			case "putaway":
				movement := ids.New()
				tag, e := tx.Exec(ctx, `WITH current_lot AS MATERIALIZED(
 SELECT l.id,l.bin_id FROM vendor_stock_lots l JOIN vendor_bins b ON b.warehouse_id=l.warehouse_id
 WHERE l.warehouse_id=$1 AND b.id=$2 AND b.retired_at IS NULL AND l.id=$3 AND l.version=$4 AND l.on_hand>0 AND l.bin_id IS DISTINCT FROM b.id FOR UPDATE OF l),
 placed AS (UPDATE vendor_stock_lots l SET bin_id=$2,version=version+1 FROM current_lot c WHERE c.id=l.id RETURNING l.id,l.version,c.bin_id)
 INSERT INTO vendor_putaways(id,lot_id,version,source_bin,destination_bin,actor_id)
 SELECT $5,id,version,bin_id,$2,$6 FROM placed`, warehouse, id, in.Lot, in.Version, movement, domainkit.ActorID(ctx))
				if e != nil {
					return domainkit.Change{}, e
				}
				if tag.RowsAffected() != 1 {
					return domainkit.Change{}, warehouseChanged()
				}
				body["lot_id"], body["version"], body["movement_id"] = in.Lot, in.Version+1, movement
			}
			body["id"] = id
			return domainkit.Change{Status: status, Body: body, Audit: &audit.Event{Action: "vendor.bin." + action, TargetType: "warehouse_bin", TargetID: id}}, nil
		})
	}
}
