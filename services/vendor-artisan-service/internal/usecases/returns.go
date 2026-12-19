package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

func returnConflict() error {
	return apperrors.Conflict("RETURN_CHANGED", "Review collected quantities, batch and return status.")
}
func missingReturn() error { return apperrors.NotFound("RETURN_NOT_FOUND", "Return not found.") }
func (s *svc) returnChange(ctx context.Context, tx pgx.Tx, id, shipment ids.ID, version int64, state string, evidence any) (domainkit.Change, error) {
	_, err := tx.Exec(ctx, `INSERT INTO vendor_return_actions(return_id,version,actor_ref,state,evidence) VALUES($1,$2,NULLIF($3::uuid,'00000000-0000-0000-0000-000000000000'::uuid),$4,$5)`, id, version, domainkit.ActorID(ctx), state, evidence)
	if err != nil {
		return domainkit.Change{}, err
	}
	_, err = tx.Exec(ctx, "DELETE FROM vendor_return_followups WHERE return_id=$1 AND version<$2 AND escalated_at IS NULL", id, version)
	if err != nil {
		return domainkit.Change{}, err
	}
	switch state {
	case "REQUESTED", "AUTHORIZED", "RECEIVED", "INSPECTED", "PENDING_PAYMENT", "FAILED":
		_, err = tx.Exec(ctx, "INSERT INTO vendor_return_followups(return_id,version,due_at) VALUES($1,$2,now()+interval '24 hours')", id, version)
		if err != nil {
			return domainkit.Change{}, err
		}
	}
	body := map[string]any{"id": id, "shipment_id": shipment, "version": version, "state": state}
	if err = s.emit(ctx, tx, "artisan.return.changed.v1", "goods_return", id, body); err != nil {
		return domainkit.Change{}, err
	}
	return domainkit.Change{Body: body, Audit: &audit.Event{Action: "goods_return." + strings.ToLower(state), TargetType: "goods_return", TargetID: id}}, nil
}

func (s *svc) requestReturn(w http.ResponseWriter, r *http.Request) {
	var in domainkit.BuyerReturn
	s.rt.Command(w, r, "goods_return.request", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if !signedBuyer(ctx, in.Buyer) {
			return domainkit.Change{}, missingReturn()
		}
		switch in.Reason {
		case "DAMAGED", "INCORRECT", "DEFECTIVE", "INCOMPLETE", "CHANGE_OF_MIND":
		default:
			return domainkit.Change{}, apperrors.InvalidRequest("Choose a return reason.")
		}
		// Serialize requests across all manifests of this line, including different batches.
		var line, reservation ids.ID
		var unit string
		err := tx.QueryRow(ctx, `SELECT ol.id,m.reservation_id,l.unit FROM vendor_shipments s
 JOIN vendor_order_lines ol ON ol.id=s.line_id JOIN vendor_seller_orders o ON o.id=ol.order_id
 JOIN vendor_checkout_holds h ON h.id=o.hold_id JOIN vendor_commerce_quotes q ON q.id=h.quote_id
 JOIN vendor_manifest_lots m ON m.shipment_id=s.id JOIN vendor_stock_reservations res ON res.id=m.reservation_id
 JOIN vendor_stock_lots l ON l.id=res.lot_id
 WHERE s.id=$1 AND s.buyer_ref=$2 AND s.state='ACCEPTED' AND q.buyer_ref=$2 AND q.checkout_ref=$3
 AND q.id=$4 AND q.digest=$5 AND l.batch=$6 AND l.serial IS NOT DISTINCT FROM nullif($7::text,'') AND h.state='PAID' FOR UPDATE OF ol`, in.Shipment, in.Buyer, in.Checkout, in.Quote, in.Digest, in.Batch, in.Serial).Scan(&line, &reservation, &unit)
		if errors.Is(err, pgx.ErrNoRows) {
			return domainkit.Change{}, missingReturn()
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		if !validStockQuantity(in.Quantity, unit) {
			return domainkit.Change{}, returnConflict()
		}
		id := ids.New()
		// Cumulative integer rounding ensures that a full set of partial returns sums
		// to the exact paid gross. This is a review ceiling, never payment authority.
		tag, err := tx.Exec(ctx, `WITH previous AS (
 SELECT coalesce(sum(qty),0) claimed,coalesce(sum(amount_minor),0) amount,
 coalesce(sum(qty) FILTER(WHERE shipment_id=$2 AND reservation_id=$3),0) batch_qty
 FROM vendor_returns WHERE line_id=$1)
 INSERT INTO vendor_returns(id,shipment_id,reservation_id,line_id,qty,reason,terms,amount_minor,state)
 SELECT $4,$2,$3,ol.id,$5::text::numeric,$6,jsonb_build_object('product_version',v.version,'category',p.category_type_id,
 'region',v.payload->>'region','return_terms',ol.snapshot->>'return_terms','collected_at',s.inspected_at,
 'serial',nullif($7::text,''),'window_days',ol.snapshot->'return_window_days',
 'window_end',s.inspected_at+(ol.snapshot->>'return_window_days')::int*interval '24 hours',
 'window_result',CASE WHEN ol.snapshot->>'return_window_days' IS NULL THEN 'UNSPECIFIED'
 WHEN now()<=s.inspected_at+(ol.snapshot->>'return_window_days')::int*interval '24 hours' THEN 'WITHIN' ELSE 'REVIEW_REQUIRED' END),
 floor(((ol.snapshot->>'subtotal_minor')::numeric+ol.tax_minor)*(prev.claimed+$5::text::numeric)/(ol.snapshot->>'quantity')::numeric)-prev.amount,'REQUESTED'
 FROM vendor_order_lines ol JOIN vendor_shipments s ON s.line_id=ol.id JOIN vendor_manifest_lots m ON m.shipment_id=s.id
 JOIN vendor_products p ON p.id=(ol.snapshot->>'product_id')::uuid JOIN vendor_product_versions v ON v.product_id=p.id AND v.version=(ol.snapshot->>'product_version')::bigint
 CROSS JOIN previous prev WHERE ol.id=$1 AND s.id=$2 AND m.reservation_id=$3 AND prev.batch_qty+$5::text::numeric<=m.qty
 AND prev.claimed+$5::text::numeric<=(ol.snapshot->>'quantity')::numeric`, line, in.Shipment, reservation, id, in.Quantity, in.Reason, in.Serial)
		if err != nil {
			return domainkit.Change{}, err
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, returnConflict()
		}
		if e := s.reserveReturnCollection(ctx, tx, id, in); e != nil {
			return domainkit.Change{}, e
		}
		// Private location and one-time code must never reach immutable history.
		selection := in.Collection
		in.Collection = nil
		change, e := s.returnChange(ctx, tx, id, in.Shipment, 1, "REQUESTED", in.ReturnRequest)
		if e == nil && selection != nil {
			change.Body = map[string]any{"id": id, "shipment_id": in.Shipment, "state": "REQUESTED", "version": 1, "collection": domainkit.CollectionStatus{Start: selection.Start, End: selection.End, State: "REQUESTED"}}
		}
		return change, e
	})
}

const ownedReturn = ` FROM vendor_returns r JOIN vendor_order_lines ol ON ol.id=r.line_id
 JOIN vendor_seller_orders o ON o.id=ol.order_id JOIN provider_workspace_memberships m ON m.workspace_id=o.workspace_id
 JOIN vendor_stock_reservations res ON res.id=r.reservation_id JOIN vendor_stock_lots l ON l.id=res.lot_id
 WHERE r.id=$1 AND m.account_id=$2 AND m.membership='OWNER'`

func (s *svc) readReturn(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var out json.RawMessage
	err = s.rt.Pool.QueryRow(r.Context(), `SELECT jsonb_build_object('id',r.id,'order_id',o.id,'shipment_id',r.shipment_id,
 'reason',r.reason,'state',r.state,'version',r.version,'quantity',r.qty::text,'unit',l.unit,'batch',l.batch,
 'collection',(SELECT jsonb_build_object('starts_at',c.starts_at,'ends_at',c.ends_at,'state',CASE WHEN c.state IN ('REQUESTED','BOOKED') AND c.ends_at<=clock_timestamp() THEN 'EXPIRED' ELSE c.state END) FROM vendor_return_collections c WHERE c.return_id=r.id),
 'supplier_claim',(SELECT jsonb_build_object('id',c.id,'order_id',g.order_id,'state',coalesce(a.outcome,'OPEN')) FROM vendor_return_supplier_claims c JOIN vendor_return_sources s ON s.lot_id=c.lot_id JOIN vendor_goods_receipts g ON g.id=s.receipt_id LEFT JOIN vendor_return_supplier_responses a ON a.claim_id=c.id WHERE c.return_id=r.id),
 'serial',l.serial,'unit_cost_minor',l.unit_cost_minor,'cost_currency',l.cost_currency,
 'replacement',(SELECT jsonb_build_object('warranty_id',x.warranty_id,'batch',b.batch,'serial',b.serial,'unit_cost_minor',b.unit_cost_minor,'cost_currency',b.cost_currency,
 'expires_at',h.expires_at,'collected_at',x.collected_at)
 FROM vendor_replacements x JOIN vendor_stock_reservations h ON h.id=x.reservation_id JOIN vendor_stock_lots b ON b.id=h.lot_id
 WHERE x.return_id=r.id AND (x.collected_at IS NOT NULL OR (h.state='HELD' AND h.expires_at>clock_timestamp()))),
 'followup_due_at',(SELECT due_at FROM vendor_return_followups WHERE return_id=r.id AND version=r.version),
 'escalated_at',(SELECT escalated_at FROM vendor_return_followups WHERE return_id=r.id AND version=r.version),
 'terms',r.terms,'amount_minor',r.amount_minor,'disposition',r.disposition,'history',
 (SELECT jsonb_agg(jsonb_build_object('state',a.state,'at',a.created_at,'evidence',a.evidence,'escalated_at',(SELECT escalated_at FROM vendor_return_followups f WHERE f.return_id=a.return_id AND f.version=a.version)) ORDER BY a.version)
 FROM vendor_return_actions a WHERE a.return_id=r.id))`+ownedReturn, id, domainkit.ActorID(r.Context())).Scan(&out)
	if errors.Is(err, pgx.ErrNoRows) {
		err = missingReturn()
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	domainkit.Data(w, http.StatusOK, out)
}

func (s *svc) handleReturn(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := pathID(r)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		var input struct {
			collectionDecision
			Version     int64  `json:"version"`
			Batch       string `json:"batch,omitempty"`
			Serial      string `json:"serial,omitempty"`
			Quantity    string `json:"quantity,omitempty"`
			Disposition string `json:"disposition,omitempty"`
			Findings    string `json:"findings,omitempty"`
		}
		s.rt.Command(w, r, "goods_return."+action, &input, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			actor := domainkit.ActorID(ctx)
			var state, batch, unit, serial string
			var shipment, lot ids.ID
			var version int64
			err := tx.QueryRow(ctx, `SELECT r.state,r.version,r.shipment_id,l.id,l.batch,l.unit,coalesce(l.serial,'')`+ownedReturn+" FOR UPDATE OF r,l", id, actor).Scan(&state, &version, &shipment, &lot, &batch, &unit, &serial)
			if errors.Is(err, pgx.ErrNoRows) {
				return domainkit.Change{}, missingReturn()
			}
			if err != nil {
				return domainkit.Change{}, err
			}
			if version != input.Version {
				return domainkit.Change{}, returnConflict()
			}
			if action == "inspect" {
				if input.Action != "" || input.Code != "" || input.Proof != nil {
					return domainkit.Change{}, returnConflict()
				}
			} else if e := collectionTransition(ctx, tx, id, action, &input.collectionDecision); e != nil {
				return domainkit.Change{}, e
			}
			switch {
			case state == "REQUESTED" && action == "authorize":
				state = "AUTHORIZED"
				input.Batch, input.Quantity, input.Findings, input.Disposition, input.Serial = "", "", "", "", ""
			case state == "AUTHORIZED" && action == "receive":
				if batch != input.Batch || serial != input.Serial || !validStockQuantity(input.Quantity, unit) {
					return domainkit.Change{}, returnConflict()
				}
				var exact bool
				err = tx.QueryRow(ctx, "SELECT qty=$2::text::numeric FROM vendor_returns WHERE id=$1", id, input.Quantity).Scan(&exact)
				if err != nil {
					return domainkit.Change{}, err
				}
				if !exact {
					return domainkit.Change{}, returnConflict()
				}
				state = "RECEIVED"
				input.Disposition, input.Findings = "", ""
			case state == "RECEIVED" && action == "inspect":
				input.Batch, input.Quantity, input.Serial = "", "", ""
				input.Findings = strings.TrimSpace(input.Findings)
				if len(input.Findings) < 3 || len(input.Findings) > 500 {
					return domainkit.Change{}, apperrors.InvalidRequest("Record inspection findings in 3 to 500 bytes.")
				}
				switch input.Disposition {
				case "RESTOCK":
					tag, e := tx.Exec(ctx, `WITH restored AS (
 UPDATE vendor_stock_lots l SET on_hand=on_hand+r.qty,version=l.version+1 FROM vendor_returns r
 WHERE l.id=$1 AND r.id=$2 AND (l.serial IS NULL OR l.on_hand=0) AND EXISTS(SELECT FROM vendor_warehouses w WHERE w.id=l.warehouse_id AND w.closed_at IS NULL FOR SHARE) AND l.owner_ref='VENDOR' AND (l.expires_at IS NULL OR l.expires_at>clock_timestamp()) RETURNING l.id,r.qty)
 INSERT INTO vendor_stock_movements(id,lot_id,action,qty,actor_id,return_id) SELECT $3,id,'RECEIVE',qty,$4,$2 FROM restored`, lot, id, ids.New(), actor)
					if database.IsUniqueViolation(e, "vendor_serial_present") {
						return domainkit.Change{}, returnConflict()
					}
					if e != nil {
						return domainkit.Change{}, e
					}
					if tag.RowsAffected() != 1 {
						return domainkit.Change{}, returnConflict()
					}
				case "QUARANTINE", "DISPOSE":
				default:
					return domainkit.Change{}, returnConflict()
				}
				state = "INSPECTED"
			default:
				return domainkit.Change{}, returnConflict()
			}
			_, err = tx.Exec(ctx, "UPDATE vendor_returns SET version=version+1,state=$2,disposition=nullif($3,'') WHERE id=$1", id, state, input.Disposition)
			if err != nil {
				return domainkit.Change{}, err
			}
			return s.returnChange(ctx, tx, id, shipment, version+1, state, input)
		})
	}
}
