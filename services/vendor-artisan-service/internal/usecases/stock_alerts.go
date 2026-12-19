package usecases

import (
	"context"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

const matchingStockAlert = ` s.workspace_id=a.workspace_id AND s.version=a.source_version AND
 ((s.kind='EXPIRED' AND s.source_id=a.lot_id) OR (s.kind='REORDER' AND s.source_id=a.rule_id)) `

func (s *svc) stockAlerts(w http.ResponseWriter, r *http.Request) {
	s.privatePage(w, r, `SELECT a.id,jsonb_build_object('id',a.id,'workspace_id',s.workspace_id,'warehouse_id',s.warehouse_id,
 'sku_id',s.sku_id,'kind',s.kind,'version',s.version,'lot_id',a.lot_id,'replenishment_id',a.rule_id,
 'quantity',trim_scale(s.quantity)::text,'unit',s.unit,'expires_at',s.expires_at,'opened_at',a.opened_at)
 FROM vendor_stock_alerts a JOIN vendor_stock_alert_sources s ON `+matchingStockAlert+`
 JOIN provider_workspace_memberships m ON m.workspace_id=s.workspace_id
 WHERE a.cleared_at IS NULL AND m.account_id=$1 AND m.membership='OWNER'
 AND ($2::uuid IS NULL OR a.id<$2) ORDER BY a.id DESC LIMIT 51`)
}

func (s *svc) syncStockAlerts(ctx context.Context) error {
	return database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `WITH due AS (SELECT a.id FROM vendor_stock_alerts a
 WHERE a.cleared_at IS NULL AND NOT EXISTS(SELECT FROM vendor_stock_alert_sources s WHERE `+matchingStockAlert+`)
 ORDER BY a.id LIMIT 100 FOR UPDATE SKIP LOCKED)
 UPDATE vendor_stock_alerts a SET cleared_at=clock_timestamp() FROM due WHERE a.id=due.id`)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT s.workspace_id,s.kind,s.source_id,s.version FROM vendor_stock_alert_sources s
 WHERE NOT EXISTS(SELECT FROM vendor_stock_alerts a WHERE a.cleared_at IS NULL AND `+matchingStockAlert+`)
 ORDER BY s.source_id,s.kind LIMIT 100`)
		if err != nil {
			return err
		}
		type source struct {
			Workspace ids.ID
			Kind      string
			ID        ids.ID
			Version   int64
		}
		list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[source])
		if err != nil {
			return err
		}
		for _, item := range list {
			id := ids.New()
			tag, e := tx.Exec(ctx, `INSERT INTO vendor_stock_alerts(id,workspace_id,rule_id,lot_id,source_version)
 VALUES($1,$2,CASE WHEN $3='REORDER' THEN $4::uuid END,CASE WHEN $3='EXPIRED' THEN $4::uuid END,$5)
 ON CONFLICT DO NOTHING`, id, item.Workspace, item.Kind, item.ID, item.Version)
			if e != nil {
				return e
			}
			if tag.RowsAffected() == 1 {
				if e = s.emit(ctx, tx, "artisan.inventory.changed.v1", "stock_alert", id, map[string]any{"id": id, "kind": item.Kind}); e != nil {
					return e
				}
			}
		}
		return nil
	})
}
