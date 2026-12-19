package usecases

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/jackc/pgx/v5"
)

// A receipt identifies one immutable inbound movement. Never infer the
// quantity received from the changing on-hand balance.
const receiptDetail = `SELECT jsonb_build_object('movement_id',r.id,'warehouse_id',l.warehouse_id,
 'sku_id',l.sku_id,'lot_id',l.id,'batch',l.batch,'serial',l.serial,'owner_ref',l.owner_ref,
 'unit',l.unit,'qty',r.qty::text,'received_at',r.created_at,'received_by',r.actor_id,'return_id',r.return_id)
 FROM vendor_stock_movements r JOIN vendor_stock_lots l ON l.id=r.lot_id
 JOIN provider_workspace_memberships m ON m.workspace_id=l.workspace_id
 WHERE r.id=$1 AND r.action='RECEIVE' AND m.membership='OWNER' AND m.account_id=$2`

// Never aggregate unlike units or externally owned goods into vendor stock.
// Service times are measured only for observed transitions.
const warehouseOperations = `WITH site AS (
 SELECT w.* FROM vendor_warehouses w JOIN provider_workspace_memberships m ON m.workspace_id=w.workspace_id
 WHERE w.id=$1 AND m.account_id=$2 AND m.membership='OWNER'
), stock AS (
 SELECT l.unit,l.owner_ref,count(*) lots,sum(l.on_hand)::text on_hand,sum(holds.qty)::text reserved,
 sum(l.on_hand-holds.qty)::text unreserved,count(*) FILTER(WHERE l.expires_at<=now() AND l.on_hand>0) expired_lots
 FROM vendor_stock_lots l JOIN site w ON w.id=l.warehouse_id
 CROSS JOIN LATERAL (SELECT coalesce(sum(qty),0) qty FROM vendor_stock_reservations
 WHERE lot_id=l.id AND state='HELD' AND expires_at>now()) holds
 GROUP BY l.unit,l.owner_ref
), workflow AS (
 SELECT count(*) FILTER(WHERE h.operation='PICKED') picked,count(*) FILTER(WHERE h.operation='PACKED') packed,
 sum(h.packages) packages,count(*) FILTER(WHERE h.operation='PACKED' AND h.packages IS NULL) missing_counts,
 round(avg(extract(epoch FROM h.recorded_at-pick.recorded_at)) FILTER(WHERE h.operation='PACKED' AND h.recorded_at>=pick.recorded_at),2) mean_pack_seconds
 FROM vendor_shipment_handling h JOIN site w ON w.id=h.warehouse_id
 LEFT JOIN vendor_shipment_handling pick ON pick.shipment_id=h.shipment_id AND pick.operation='PICKED'
 WHERE h.recorded_at>=now()-interval '720 hours'
)
SELECT jsonb_build_object('warehouse_id',w.id,'version',w.version,'as_of',now(),'closed_at',w.closed_at,
 'closure_blocked',(` + locationBusy + `),'bin_capacity',w.bin_capacity,
 'active_bins',(SELECT count(*) FROM vendor_bins b WHERE b.warehouse_id=w.id AND b.retired_at IS NULL),
 'occupied_bins',(SELECT count(DISTINCT bin_id) FROM vendor_stock_lots l WHERE l.warehouse_id=w.id AND l.on_hand>0),
 'open_transfers',(SELECT count(*) FROM vendor_transfers t JOIN vendor_stock_lots l ON l.id=t.source_lot
 WHERE (l.warehouse_id=w.id OR t.destination_id=w.id) AND (t.state IN ('REQUESTED','IN_TRANSIT') OR t.state='DISCREPANCY' AND t.reviewed_at IS NULL)),
 'awaiting_collection',(SELECT count(*) FROM vendor_shipments s JOIN vendor_pickup_windows p ON p.id=s.window_id
 WHERE p.warehouse_id=w.id AND s.state='READY' AND s.proof_until>now()),
 'handling_last_720_hours',to_jsonb(workflow),
 'stock',coalesce((SELECT jsonb_agg(to_jsonb(stock) ORDER BY unit,owner_ref) FROM stock),'[]'::jsonb)) FROM site w CROSS JOIN workflow`

func (s *svc) warehouseRecord(query string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := pathID(r)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		var out json.RawMessage
		err = s.rt.Pool.QueryRow(r.Context(), query, id, domainkit.ActorID(r.Context())).Scan(&out)
		if errors.Is(err, pgx.ErrNoRows) {
			err = apperrors.NotFound("WAREHOUSE_RECORD_NOT_FOUND", "Warehouse record not found.")
		}
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		domainkit.Data(w, http.StatusOK, out)
	}
}
