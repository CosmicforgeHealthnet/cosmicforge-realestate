package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

// Only the seller needs batch references and warehouse details to pick goods.
func (s *svc) packingSlip(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var out json.RawMessage
	err = s.rt.Pool.QueryRow(r.Context(), `SELECT jsonb_build_object('id',s.id,'order_id',o.id,'line_id',ol.id,
 'title',ol.snapshot->>'title','variant',ol.snapshot->>'variant_label','unit',ol.snapshot->>'unit',
 'delivery',(SELECT jsonb_build_object('method',d.mode,'region',d.region,'appointment',d.appointment,'destination_ref',d.destination_ref,'version',j.version,'state',coalesce(j.state,'REQUESTED'),'fee_minor',j.fee_minor,'fee_payer','VENDOR','expires_at',j.quote_expiry,'proof_ref',j.proof_ref) FROM vendor_delivery_requests d LEFT JOIN vendor_transport_jobs j ON j.shipment_id=d.shipment_id WHERE d.shipment_id=s.id),
 'handling',coalesce((SELECT jsonb_agg(jsonb_build_object('id',h.id,'operation',h.operation,
 'version',h.order_version,'handled_by',h.handled_by,'recorded_at',h.recorded_at,'packages',h.packages,
 'warehouse_id',h.warehouse_id,'lots',h.lots) ORDER BY h.order_version)
 FROM vendor_shipment_handling h WHERE h.shipment_id=s.id),'[]'::jsonb),
 'quantity',s.qty::text,'warehouse',d.name,'point',w.public_point,'state',s.state,'starts_at',w.starts_at,
 'ends_at',w.ends_at,'lots',(SELECT jsonb_agg(jsonb_build_object('batch',l.batch,'serial',l.serial,'quantity',p.qty::text,
 'expires_at',l.expires_at) ORDER BY l.expires_at NULLS LAST,l.id) FROM vendor_manifest_lots p
 JOIN vendor_stock_reservations res ON res.id=p.reservation_id JOIN vendor_stock_lots l ON l.id=res.lot_id
 WHERE p.shipment_id=s.id AND l.workspace_id=o.workspace_id))
 FROM vendor_shipments s JOIN vendor_seller_orders o ON o.id=s.order_id JOIN vendor_order_lines ol ON ol.id=s.line_id AND ol.order_id=o.id
 JOIN vendor_pickup_windows w ON w.id=s.window_id JOIN vendor_warehouses d ON d.id=w.warehouse_id AND d.workspace_id=o.workspace_id
 JOIN provider_workspace_memberships m ON m.workspace_id=o.workspace_id WHERE s.id=$1 AND m.account_id=$2 AND m.membership='OWNER'`, id, domainkit.ActorID(r.Context())).Scan(&out)
	if errors.Is(err, pgx.ErrNoRows) {
		err = missingOrder()
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	domainkit.Data(w, http.StatusOK, out)
}

func (s *svc) expirePickupProofs(ctx context.Context) error {
	return database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT o.id,q.checkout_ref,s.id FROM vendor_shipments s JOIN vendor_seller_orders o ON o.id=s.order_id
 JOIN vendor_checkout_holds h ON h.id=o.hold_id JOIN vendor_commerce_quotes q ON q.id=h.quote_id
 WHERE s.state='READY' AND s.proof_until<=now() ORDER BY s.proof_until LIMIT 50 FOR UPDATE OF o SKIP LOCKED`)
		if err != nil {
			return err
		}
		type expired struct{ Order, Checkout, Shipment ids.ID }
		items, err := pgx.CollectRows(rows, pgx.RowToStructByPos[expired])
		if err != nil {
			return err
		}
		for _, item := range items {
			tag, e := tx.Exec(ctx, `UPDATE vendor_shipments SET state='PACKED',proof_until=NULL,proof_hash=NULL
 WHERE id=$1 AND state='READY' AND proof_until<=now()`, item.Shipment)
			if e != nil {
				return e
			}
			if tag.RowsAffected() == 0 {
				continue
			}
			change, e := s.shipmentChange(ctx, tx, item.Order, item.Checkout, item.Shipment, "PACKED")
			if e != nil {
				return e
			}
			change.Audit.Action = "shipment.proof_expired"
			if e = s.rt.Commit(ctx, tx, change); e != nil {
				return e
			}
		}
		return nil
	})
}
