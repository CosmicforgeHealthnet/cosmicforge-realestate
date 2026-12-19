package usecases

import (
	"context"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

// A warehouse assignment grants picking and packing at that location only.
// Lock the grant so revocation serializes with the handling record.
const handlingOrder = ` FROM vendor_seller_orders o
 JOIN vendor_checkout_holds h ON h.id=o.hold_id JOIN vendor_commerce_quotes q ON q.id=h.quote_id
 JOIN provider_workspaces b ON b.id=o.workspace_id AND b.closed_at IS NULL
 JOIN vendor_pickup_windows w ON w.id=$3
 JOIN vendor_warehouses d ON d.id=w.warehouse_id AND d.workspace_id=b.id AND d.closed_at IS NULL
 JOIN domain_accounts a ON a.id=$2 AND a.status='ACTIVE' AND a.email_verified_at IS NOT NULL
 JOIN domain_accounts owner ON owner.id=b.created_by AND owner.status='ACTIVE' AND owner.email_verified_at IS NOT NULL
 WHERE o.id=$1 AND (EXISTS (SELECT FROM provider_workspace_memberships m WHERE m.workspace_id=o.workspace_id
 AND m.account_id=$2 AND m.membership='OWNER') OR EXISTS (
 SELECT FROM provider_staff g WHERE g.workspace_id=b.id AND g.warehouse_id=d.id AND g.state='ACTIVE'
 AND g.account_id=$2 AND 'VENDOR_WAREHOUSE'=ANY(g.permissions) FOR SHARE OF g))`

func recordHandling(ctx context.Context, tx pgx.Tx, shipment, actor ids.ID, operation string, version int64, packages *int) error {
	tag, err := tx.Exec(ctx, `INSERT INTO vendor_shipment_handling(id,shipment_id,warehouse_id,operation,order_version,handled_by,packages,lots)
 SELECT $1,s.id,w.warehouse_id,$3,$4,$5,$6,jsonb_agg(jsonb_build_object(
 'lot_id',l.id,'batch',l.batch,'serial',l.serial,'sku_id',l.sku_id,'quantity',p.qty::text,
 'expires_at',l.expires_at) ORDER BY l.expires_at NULLS LAST,l.id,r.id)
 FROM vendor_shipments s JOIN vendor_pickup_windows w ON w.id=s.window_id
 JOIN vendor_order_lines ol ON ol.id=s.line_id AND ol.order_id=s.order_id
 JOIN vendor_seller_orders o ON o.id=ol.order_id
 JOIN vendor_manifest_lots p ON p.shipment_id=s.id
 JOIN vendor_stock_reservations r ON r.id=p.reservation_id AND r.commerce_hold=o.hold_id
 JOIN vendor_stock_lots l ON l.id=r.lot_id AND l.sku_id=ol.sku_id AND l.warehouse_id=w.warehouse_id AND l.workspace_id=o.workspace_id
 WHERE s.id=$2 AND s.state=$3 AND r.state='HELD' AND r.qty>=p.qty AND (l.expires_at IS NULL OR l.expires_at>clock_timestamp())
 GROUP BY s.id,w.warehouse_id HAVING sum(p.qty)=s.qty`, ids.New(), shipment, operation, version, actor, packages)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return shipmentConflict()
	}
	return nil
}
