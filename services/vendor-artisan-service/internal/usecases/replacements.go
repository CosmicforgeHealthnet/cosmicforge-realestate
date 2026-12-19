package usecases

import (
	"context"
	"errors"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

const noReplacement = ` NOT EXISTS(SELECT FROM vendor_replacements x JOIN vendor_stock_reservations h ON h.id=x.reservation_id
 WHERE x.return_id=r.id AND (x.collected_at IS NOT NULL OR (h.state='HELD' AND h.expires_at>clock_timestamp())))`

func (s *svc) offerReplacement(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var input struct {
		Warranty *ids.ID `json:"warranty_id,omitempty"`
		Version  int64   `json:"version"`
		Batch    string  `json:"batch"`
		Serial   string  `json:"serial,omitempty"`
		Code     string  `json:"code"`
	}
	s.rt.Command(w, r, "goods_return.replace", &input, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		actor := domainkit.ActorID(ctx)
		var order, line, shipment ids.ID
		var version int64
		err := tx.QueryRow(ctx, `SELECT o.id,ol.id,r.shipment_id,r.version`+ownedReturn+" AND r.state='INSPECTED' FOR UPDATE OF r", id, actor).Scan(&order, &line, &shipment, &version)
		if errors.Is(err, pgx.ErrNoRows) {
			return domainkit.Change{}, missingReturn()
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		if version != input.Version || !pickupCode.MatchString(input.Code) {
			return domainkit.Change{}, returnConflict()
		}
		if err = checkShipmentSafety(ctx, tx, order, line, ids.ID{}); err != nil {
			return domainkit.Change{}, err
		}
		var lot ids.ID
		err = tx.QueryRow(ctx, `SELECT b.id FROM vendor_returns r JOIN vendor_stock_reservations orig ON orig.id=r.reservation_id
 JOIN vendor_stock_lots a ON a.id=orig.lot_id JOIN vendor_stock_lots b ON b.warehouse_id=a.warehouse_id AND b.sku_id=a.sku_id AND b.unit=a.unit
 WHERE r.id=$1 AND b.batch=$2 AND b.batch<>a.batch AND b.owner_ref='VENDOR'
 AND b.serial IS NOT DISTINCT FROM nullif($3::text,'')
 AND (a.serial IS NULL OR (b.serial IS NOT NULL AND upper(b.serial)<>upper(a.serial)))
 AND EXISTS(SELECT FROM vendor_warehouses w WHERE w.id=b.warehouse_id AND w.closed_at IS NULL FOR SHARE) AND (b.expires_at IS NULL OR b.expires_at>clock_timestamp()+interval '10 minutes')
 AND `+noReplacement+" FOR UPDATE OF b", id, input.Batch, input.Serial).Scan(&lot)
		if errors.Is(err, pgx.ErrNoRows) {
			return domainkit.Change{}, returnConflict()
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		hold := ids.New()
		tag, err := tx.Exec(ctx, `INSERT INTO vendor_stock_reservations(id,lot_id,qty,expires_at,state,created_by)
 SELECT $1,b.id,r.qty,clock_timestamp()+interval '10 minutes','HELD',$4 FROM vendor_stock_lots b,vendor_returns r
 WHERE b.id=$2 AND r.id=$3 AND b.on_hand>=r.qty+(SELECT coalesce(sum(qty),0) FROM vendor_stock_reservations WHERE lot_id=b.id AND state='HELD' AND expires_at>clock_timestamp())`, hold, lot, id, actor)
		if err != nil {
			return domainkit.Change{}, err
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, returnConflict()
		}
		tag, err = tx.Exec(ctx, `INSERT INTO vendor_replacements(reservation_id,return_id,proof_hash,warranty_id)
 SELECT $1,$2,$3,$4 WHERE $4::uuid IS NULL OR EXISTS(
 SELECT FROM vendor_product_warranties w WHERE w.id=$4 AND w.shipment_id=$5 AND w.state='ACTIVE' AND w.ends_at>clock_timestamp() FOR SHARE)
 ON CONFLICT DO NOTHING`, hold, id, hashCode("replacement:"+input.Code), input.Warranty, shipment)
		if err != nil {
			return domainkit.Change{}, err
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, returnConflict()
		}
		_, err = tx.Exec(ctx, `INSERT INTO vendor_stock_movements(id,lot_id,reservation_id,action,qty,actor_id)
 SELECT $1,lot_id,id,'HOLD',qty,created_by FROM vendor_stock_reservations WHERE id=$2`, ids.New(), hold)
		if err != nil {
			return domainkit.Change{}, err
		}
		_, err = tx.Exec(ctx, "UPDATE vendor_returns SET version=version+1 WHERE id=$1", id)
		if err != nil {
			return domainkit.Change{}, err
		}
		return s.returnChange(ctx, tx, id, shipment, version+1, "INSPECTED", map[string]any{"replacement_batch": input.Batch, "replacement_serial": input.Serial, "warranty_id": input.Warranty})
	})
}

func (s *svc) collectReplacement(w http.ResponseWriter, r *http.Request) {
	var in domainkit.BuyerReplacement
	s.rt.Command(w, r, "goods_return.collect", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if !signedBuyer(ctx, in.Buyer) {
			return domainkit.Change{}, missingReturn()
		}
		var shipment, order, line ids.ID
		var version int64
		err := tx.QueryRow(ctx, `SELECT r.shipment_id,o.id,r.line_id,r.version FROM vendor_returns r JOIN vendor_shipments s ON s.id=r.shipment_id
 JOIN vendor_seller_orders o ON o.id=s.order_id JOIN vendor_checkout_holds h ON h.id=o.hold_id JOIN vendor_commerce_quotes q ON q.id=h.quote_id
 WHERE r.id=$1 AND s.buyer_ref=$2 AND q.buyer_ref=$2 AND q.id=$3 AND q.checkout_ref=$4 AND q.digest=$5 FOR UPDATE OF r`, in.Return, in.Buyer, in.Quote, in.Checkout, in.Digest).Scan(&shipment, &order, &line, &version)
		if errors.Is(err, pgx.ErrNoRows) {
			return domainkit.Change{}, missingReturn()
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		if version != in.Version || !pickupCode.MatchString(in.Code) {
			return domainkit.Change{}, returnConflict()
		}
		if err = checkShipmentSafety(ctx, tx, order, line, ids.ID{}); err != nil {
			return domainkit.Change{}, err
		}
		var hold ids.ID
		err = tx.QueryRow(ctx, `SELECT h.id FROM vendor_replacements x JOIN vendor_stock_reservations h ON h.id=x.reservation_id
 JOIN vendor_stock_lots l ON l.id=h.lot_id JOIN vendor_returns r ON r.id=x.return_id
 WHERE r.id=$1 AND x.proof_hash=$2 AND x.collected_at IS NULL AND r.state='INSPECTED' AND h.state='HELD'
 AND (x.warranty_id IS NULL OR EXISTS(SELECT FROM vendor_product_warranties w WHERE w.id=x.warranty_id AND w.shipment_id=r.shipment_id
 AND w.state='ACTIVE' AND w.ends_at>clock_timestamp() FOR SHARE))
 AND l.batch=$3 AND l.serial IS NOT DISTINCT FROM nullif($4::text,'') AND l.on_hand>=h.qty
 AND (l.expires_at IS NULL OR l.expires_at>clock_timestamp())
 AND EXISTS(SELECT FROM vendor_warehouses w WHERE w.id=l.warehouse_id AND w.closed_at IS NULL FOR SHARE)
 FOR UPDATE OF l,h`, in.Return, hashCode("replacement:"+in.Code), in.Batch, in.Serial).Scan(&hold)
		if errors.Is(err, pgx.ErrNoRows) {
			return domainkit.Change{}, returnConflict()
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		tag, err := tx.Exec(ctx, `WITH collected AS (UPDATE vendor_stock_reservations SET state='COLLECTED' WHERE id=$1 AND expires_at>clock_timestamp() RETURNING *),
 moved AS (UPDATE vendor_stock_lots b SET on_hand=b.on_hand-h.qty,version=b.version+1 FROM collected h WHERE b.id=h.lot_id RETURNING h.*)
 INSERT INTO vendor_stock_movements(id,lot_id,reservation_id,replacement_id,action,qty,actor_id)
 SELECT $2,lot_id,id,id,'REPLACE',qty,created_by FROM moved`, hold, ids.New())
		if err != nil {
			return domainkit.Change{}, err
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, returnConflict()
		}
		_, err = tx.Exec(ctx, `UPDATE vendor_replacements SET collected_at=clock_timestamp(),buyer_ref=$2 WHERE reservation_id=$1`, hold, in.Buyer)
		if err != nil {
			return domainkit.Change{}, err
		}
		_, err = tx.Exec(ctx, `UPDATE vendor_returns SET version=version+1,state='REPLACED' WHERE id=$1`, in.Return)
		if err != nil {
			return domainkit.Change{}, err
		}
		return s.returnChange(ctx, tx, in.Return, shipment, version+1, "REPLACED", map[string]any{"replacement_batch": in.Batch, "replacement_serial": in.Serial})
	})
}
