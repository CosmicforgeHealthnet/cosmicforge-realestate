package usecases

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"regexp"
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

var pickupCode = regexp.MustCompile("^[0-9a-f]{16}$")

func hashCode(code string) string {
	h := sha256.Sum256([]byte(code))
	return hex.EncodeToString(h[:])
}
func shipmentConflict() error {
	return apperrors.Conflict("SHIPMENT_CHANGED", "Check the manifest, available quantity and pickup window, then refresh the order.")
}
func (s *svc) shipmentChange(ctx context.Context, tx pgx.Tx, order, checkout, shipment ids.ID, state string) (domainkit.Change, error) {
	var version int64
	var orderState string
	err := tx.QueryRow(ctx, `UPDATE vendor_seller_orders o SET version=version+1,state=CASE
 WHEN $2 IN ('SHORTAGE','DAMAGED') THEN 'EXCEPTION'
 WHEN $2<>'ACCEPTED' THEN state
 WHEN EXISTS(SELECT FROM vendor_stock_reservations r JOIN vendor_stock_lots l ON l.id=r.lot_id WHERE r.commerce_hold=o.hold_id AND l.workspace_id=o.workspace_id AND r.state='HELD') THEN 'PARTIAL'
 ELSE 'COLLECTED' END WHERE id=$1 RETURNING version,state`, order, state).Scan(&version, &orderState)
	if err != nil {
		return domainkit.Change{}, err
	}
	if err = s.orderEvent(ctx, tx, order, checkout, orderState, version); err != nil {
		return domainkit.Change{}, err
	}
	body := map[string]any{"order_id": order, "state": state, "shipment_id": shipment, "version": version}
	if err = s.emit(ctx, tx, "artisan.shipment.changed.v1", "shipment", shipment, body); err != nil {
		return domainkit.Change{}, err
	}
	return domainkit.Change{Body: body, Audit: &audit.Event{Action: "shipment." + strings.ToLower(state), TargetType: "shipment", TargetID: shipment}}, nil
}

func (s *svc) manageShipment(action string) http.HandlerFunc {
	return s.shipmentCommand(action, false)
}

func (s *svc) shipmentCommand(action string, collection bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var id ids.ID
		if !collection {
			var err error
			id, err = pathID(r)
			if err != nil {
				domainkit.Fail(w, r, err)
				return
			}
		}
		var in struct {
			Order    ids.ID `json:"order_id"`
			Shipment ids.ID `json:"shipment_id"`
			Packages *int   `json:"packages"`
			Version  int64  `json:"version"`
			Line     ids.ID `json:"line_id"`
			Window   ids.ID `json:"window_id"`
			Quantity string `json:"quantity"`
			Code     string `json:"code"`
		}
		s.rt.Command(w, r, "shipment."+action, &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			actor := domainkit.ActorID(ctx)
			if collection {
				if action == "pick" {
					id = in.Order
				} else {
					id = in.Shipment
				}
				if id.IsZero() || action == "pack" && (!in.Order.IsZero() || in.Packages == nil) || action == "pick" && !in.Shipment.IsZero() {
					return domainkit.Change{}, shipmentConflict()
				}
			} else if !in.Order.IsZero() || !in.Shipment.IsZero() {
				return domainkit.Change{}, shipmentConflict()
			}
			if in.Packages != nil && (action != "pack" || *in.Packages < 1 || *in.Packages > 10000) {
				return domainkit.Change{}, shipmentConflict()
			}
			order := id
			window := in.Window
			if action != "pick" {
				err := tx.QueryRow(ctx, "SELECT order_id,window_id FROM vendor_shipments WHERE id=$1", id).Scan(&order, &window)
				if errors.Is(err, pgx.ErrNoRows) {
					return domainkit.Change{}, missingOrder()
				}
				if err != nil {
					return domainkit.Change{}, err
				}
			}
			var checkout, hold ids.ID
			var version int64
			var state string
			scope, args := ownedOrder, []any{order, actor}
			if collection {
				scope = handlingOrder
				args = append(args, window)
			}
			err := tx.QueryRow(ctx, "SELECT q.checkout_ref,h.id,o.version,o.state"+scope+" AND h.state='PAID' FOR UPDATE OF o", args...).Scan(&checkout, &hold, &version, &state)
			if errors.Is(err, pgx.ErrNoRows) {
				return domainkit.Change{}, missingOrder()
			}
			if err != nil {
				return domainkit.Change{}, err
			}
			if version != in.Version || (state != "PAID" && state != "PARTIAL") {
				return domainkit.Change{}, shipmentConflict()
			}
			if action != "cancel" {
				var line, ship ids.ID
				if action == "pick" {
					line = in.Line
				} else {
					ship = id
				}
				if e := checkShipmentSafety(ctx, tx, order, line, ship); e != nil {
					return domainkit.Change{}, e
				}
			}
			switch action {
			case "pick":
				id = ids.New()
				var unit string
				err = tx.QueryRow(ctx, `SELECT snapshot->>'unit' FROM vendor_order_lines WHERE id=$1 AND order_id=$2 AND NOT EXISTS
 (SELECT FROM vendor_shipments WHERE order_id=$2 AND state IN ('PICKED','PACKED','READY'))
 AND NOT EXISTS(SELECT FROM vendor_line_cancellations WHERE line_id=$1 AND state<>'DECLINED')`, in.Line, order).Scan(&unit)
				if errors.Is(err, pgx.ErrNoRows) || err == nil && !validStockQuantity(in.Quantity, unit) {
					return domainkit.Change{}, shipmentConflict()
				}
				if err != nil {
					return domainkit.Change{}, err
				}
				tag, e := tx.Exec(ctx, `INSERT INTO vendor_shipments(id,order_id,line_id,window_id,qty,state,created_by)
 SELECT $1,$2,$3,w.id,$5::text::numeric,'PICKED',$6 FROM vendor_pickup_windows w JOIN vendor_pickup_reservations p ON p.window_id=w.id
 WHERE w.id=$4 AND p.hold_id=$7 AND w.ends_at>clock_timestamp() AND w.closed_at IS NULL`, id, order, in.Line, in.Window, in.Quantity, actor, hold)
				if e != nil {
					return domainkit.Change{}, e
				}
				if tag.RowsAffected() != 1 {
					return domainkit.Change{}, shipmentConflict()
				}
				// The order lock excludes another active pick. Allocate by earliest expiry.
				var complete bool
				err = tx.QueryRow(ctx, `WITH available AS (
 SELECT r.id,r.qty,sum(r.qty) OVER(ORDER BY l.expires_at NULLS LAST,l.id)-r.qty prior_qty
 FROM vendor_stock_reservations r JOIN vendor_stock_lots l ON l.id=r.lot_id
 JOIN vendor_order_lines ol ON ol.sku_id=l.sku_id JOIN vendor_pickup_windows w ON w.warehouse_id=l.warehouse_id
 WHERE ol.id=$1 AND r.commerce_hold=$2 AND r.state='HELD' AND w.id=$3 AND (l.expires_at IS NULL OR l.expires_at>=w.ends_at)
 ), picked AS (INSERT INTO vendor_manifest_lots(shipment_id,reservation_id,qty)
 SELECT $4,id,least(qty,$5::text::numeric-prior_qty) FROM available WHERE prior_qty<$5::text::numeric RETURNING qty)
 SELECT coalesce(sum(qty),0)=$5::text::numeric FROM picked`, in.Line, hold, in.Window, id, in.Quantity).Scan(&complete)
				if err != nil {
					return domainkit.Change{}, err
				}
				if !complete {
					return domainkit.Change{}, shipmentConflict()
				}
				state = "PICKED"
			case "pack", "cancel", "record-proof":
				if action != "pack" {
					var blocked bool
					err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM vendor_delivery_requests d LEFT JOIN vendor_transport_jobs j ON j.shipment_id=d.shipment_id WHERE d.shipment_id=$1 AND
 (CASE WHEN $2='cancel' THEN j.state NOT IN ('CANCELLED','FAILED') ELSE coalesce(j.state,'') NOT IN ('DELIVERED','CANCELLED','FAILED') END))`, id, action).Scan(&blocked)
					if err != nil {
						return domainkit.Change{}, err
					}
					if blocked {
						return domainkit.Change{}, shipmentConflict()
					}
				}
				state = map[string]string{"pack": "PACKED", "cancel": "CANCELLED", "record-proof": "READY"}[action]
				if action == "record-proof" {
					var deliveryRequired bool
					if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM vendor_checkout_addresses WHERE hold_id=$1)
 AND NOT EXISTS(SELECT FROM vendor_transport_jobs WHERE shipment_id=$2 AND state='DELIVERED')`, hold, id).Scan(&deliveryRequired); err != nil {
						return domainkit.Change{}, err
					}
					if deliveryRequired {
						return domainkit.Change{}, shipmentConflict()
					}
				}
				if action == "record-proof" && !pickupCode.MatchString(in.Code) {
					return domainkit.Change{}, shipmentConflict()
				}
				if action == "record-proof" {
					tag, e := tx.Exec(ctx, "INSERT INTO vendor_pickup_codes(digest,shipment_id,presented_by) VALUES($1,$2,$3) ON CONFLICT DO NOTHING", hashCode(in.Code), id, actor)
					if e != nil {
						return domainkit.Change{}, e
					}
					if tag.RowsAffected() != 1 {
						return domainkit.Change{}, shipmentConflict()
					}
				}
				tag, e := tx.Exec(ctx, `UPDATE vendor_shipments s SET state=$2,
 proof_hash=CASE WHEN $2='READY' THEN $3 ELSE proof_hash END,
 proof_until=CASE WHEN $2='READY' THEN least(w.ends_at,clock_timestamp()+interval '10 minutes') END
 FROM vendor_pickup_windows w WHERE s.id=$1 AND s.window_id=w.id AND (
 ($2='PACKED' AND s.state='PICKED') OR ($2='CANCELLED' AND s.state IN ('PICKED','PACKED','READY')) OR
 ($2='READY' AND s.state IN ('PACKED','READY') AND w.starts_at<=clock_timestamp() AND w.ends_at>clock_timestamp()))`, id, state, hashCode(in.Code))
				if e != nil {
					return domainkit.Change{}, e
				}
				if tag.RowsAffected() != 1 {
					return domainkit.Change{}, shipmentConflict()
				}
			default:
				return domainkit.Change{}, shipmentConflict()
			}
			if action == "pick" || action == "pack" {
				if err := recordHandling(ctx, tx, id, actor, state, version+1, in.Packages); err != nil {
					return domainkit.Change{}, err
				}
			}
			return s.shipmentChange(ctx, tx, order, checkout, id, state)
		})
	}
}

func (s *svc) inspectPickup(w http.ResponseWriter, r *http.Request) {
	var in domainkit.BuyerInspection
	s.rt.Command(w, r, "shipment.inspect", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if !signedBuyer(ctx, in.Buyer) {
			return domainkit.Change{}, missingOrder()
		}
		return s.finishInspection(ctx, tx, in, nil)
	})
}

func (s *svc) finishInspection(ctx context.Context, tx pgx.Tx, in domainkit.BuyerInspection, permit *ids.ID) (domainkit.Change, error) {
	scope := in.Checkout
	if permit != nil {
		scope = *permit
	}
	actor := domainkit.ActorID(ctx)
	evidence, valid := in.EvidenceDigest(actor, scope)
	if !valid {
		return domainkit.Change{}, shipmentConflict()
	}
	if !pickupCode.MatchString(in.Code) || (in.Outcome != "ACCEPTED" && in.Outcome != "DAMAGED" && in.Outcome != "SHORTAGE") {
		return domainkit.Change{}, shipmentConflict()
	}
	var order, hold ids.ID
	err := tx.QueryRow(ctx, `SELECT o.id,h.id FROM vendor_shipments s JOIN vendor_seller_orders o ON o.id=s.order_id
 JOIN vendor_checkout_holds h ON h.id=o.hold_id JOIN vendor_commerce_quotes q ON q.id=h.quote_id
 WHERE s.id=$1 AND q.id=$2 AND q.buyer_ref=$3 AND q.checkout_ref=$4 AND q.digest=$5 AND h.state='PAID'
 AND o.state IN ('PAID','PARTIAL') FOR UPDATE OF o`, in.Shipment, in.Quote, in.Buyer, in.Checkout, in.Digest).Scan(&order, &hold)
	if errors.Is(err, pgx.ErrNoRows) {
		return domainkit.Change{}, missingOrder()
	}
	if err != nil {
		return domainkit.Change{}, err
	}
	if in.Outcome == "ACCEPTED" {
		if e := checkShipmentSafety(ctx, tx, order, ids.ID{}, in.Shipment); e != nil {
			return domainkit.Change{}, e
		}
	}
	tag, err := tx.Exec(ctx, `UPDATE vendor_shipments SET buyer_ref=$2,inspected_at=clock_timestamp(),state=$3
 WHERE id=$1 AND state='READY' AND proof_until>clock_timestamp() AND proof_hash=$4`, in.Shipment, in.Buyer, in.Outcome, hashCode(in.Code))
	if err != nil {
		return domainkit.Change{}, err
	}
	if tag.RowsAffected() != 1 {
		return domainkit.Change{}, shipmentConflict()
	}
	if evidence != "" {
		tag, err = tx.Exec(ctx, `INSERT INTO vendor_inspection_media(shipment_id,kind,media_ref,recipient_ref,permit_id,outcome,digest)
 VALUES($1,'PHOTO',$2,$4,$5,$6,$7),($1,'SIGNATURE',$3,$4,$5,$6,$7) ON CONFLICT DO NOTHING`, in.Shipment, *in.Photo, *in.Signature, actor, permit, in.Outcome, evidence)
		if err != nil {
			return domainkit.Change{}, err
		}
		if tag.RowsAffected() != 2 {
			return domainkit.Change{}, shipmentConflict()
		}
	}
	// Exceptions retain the goods at the collection point pending inspection.
	if in.Outcome == "ACCEPTED" {
		rows, e := tx.Query(ctx, `SELECT l.id,r.id FROM vendor_manifest_lots m JOIN vendor_stock_reservations r ON r.id=m.reservation_id
 JOIN vendor_stock_lots l ON l.id=r.lot_id WHERE m.shipment_id=$1 ORDER BY l.id FOR UPDATE OF l,r`, in.Shipment)
		if e != nil {
			return domainkit.Change{}, e
		}
		type issue struct{ Lot, Reservation ids.ID }
		issues, e := pgx.CollectRows(rows, pgx.RowToStructByPos[issue])
		if e != nil {
			return domainkit.Change{}, e
		}
		if len(issues) == 0 {
			return domainkit.Change{}, shipmentConflict()
		}
		for _, x := range issues {
			// Keep original quantity on a closed reservation, remaining quantity on an open one.
			tag, e = tx.Exec(ctx, `WITH issued AS (
 UPDATE vendor_stock_reservations r SET state=CASE WHEN r.qty=m.qty THEN 'COLLECTED' ELSE 'HELD' END,
 qty=CASE WHEN r.qty=m.qty THEN (SELECT qty FROM vendor_stock_movements WHERE reservation_id=r.id AND action='HOLD') ELSE r.qty-m.qty END
 FROM vendor_manifest_lots m WHERE m.shipment_id=$1 AND m.reservation_id=$2 AND r.id=m.reservation_id AND r.commerce_hold=$3 AND r.state='HELD' AND r.qty>=m.qty
 RETURNING r.lot_id,m.qty), stock AS (
 UPDATE vendor_stock_lots l SET on_hand=on_hand-i.qty,version=version+1 FROM issued i WHERE l.id=i.lot_id AND l.on_hand>=i.qty
 AND (l.expires_at IS NULL OR l.expires_at>clock_timestamp()) RETURNING l.id,i.qty)
 INSERT INTO vendor_stock_movements(id,lot_id,reservation_id,action,qty,commerce_hold,shipment_id)
 SELECT $4,id,$2,'HANDOVER',qty,$3,$1 FROM stock`, in.Shipment, x.Reservation, hold, ids.New())
			if e != nil {
				return domainkit.Change{}, e
			}
			if tag.RowsAffected() != 1 {
				return domainkit.Change{}, shipmentConflict()
			}
		}
		if err = s.issueProductWarranty(ctx, tx, in.Shipment); err != nil {
			return domainkit.Change{}, err
		}
	}
	change, err := s.shipmentChange(ctx, tx, order, in.Checkout, in.Shipment, in.Outcome)
	if err == nil && evidence != "" {
		change.Body.(map[string]any)["evidence_digest"] = evidence
	}
	return change, err
}
