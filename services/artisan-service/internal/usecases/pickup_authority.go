package usecases

import (
	"context"
	"errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
	"net/http"
)

func (s *svc) authorizePickup(w http.ResponseWriter, r *http.Request) {
	var in domainkit.PickupAuthorization
	s.rt.Command(w, r, "shipment.delegate", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if !signedBuyer(ctx, in.Buyer) || in.Shipment.ValidateV7() != nil {
			return domainkit.Change{}, missingOrder()
		}
		var out domainkit.PickupPermit
		out.Shipment = in.Shipment
		if in.Revoke != nil {
			out.ID = *in.Revoke
			out.State = "REVOKED"
			err := tx.QueryRow(ctx, `UPDATE vendor_pickup_delegations d SET revoked_at=clock_timestamp()
 FROM vendor_shipments s JOIN vendor_seller_orders o ON o.id=s.order_id JOIN vendor_checkout_holds h ON h.id=o.hold_id JOIN vendor_commerce_quotes q ON q.id=h.quote_id
 WHERE d.shipment_id=s.id AND s.id=$1 AND d.id=$2 AND d.buyer_ref=$3 AND q.buyer_ref=$3 AND q.checkout_ref=$4 AND q.id=$5 AND q.digest=$6
 AND d.revoked_at IS NULL AND d.used_at IS NULL RETURNING d.expires_at`, in.Shipment, out.ID, in.Buyer, in.Checkout, in.Quote, in.Digest).Scan(&out.Expires)
			if errors.Is(err, pgx.ErrNoRows) {
				return domainkit.Change{}, missingOrder()
			}
			if err != nil {
				return domainkit.Change{}, err
			}
		} else {
			if in.Delegate.ValidateV7() != nil || in.Buyer == in.Delegate {
				return domainkit.Change{}, shipmentConflict()
			}
			out.ID = ids.New()
			out.State = "ACTIVE"
			err := tx.QueryRow(ctx, `SELECT w.ends_at FROM vendor_shipments s JOIN vendor_seller_orders o ON o.id=s.order_id
 JOIN vendor_checkout_holds h ON h.id=o.hold_id JOIN vendor_commerce_quotes q ON q.id=h.quote_id
 JOIN vendor_pickup_windows w ON w.id=s.window_id
 WHERE s.id=$1 AND q.buyer_ref=$2 AND q.checkout_ref=$3 AND q.id=$4 AND q.digest=$5
 AND h.state='PAID' AND o.state IN ('PAID','PARTIAL') AND s.state IN ('PACKED','READY')
 AND NOT EXISTS(SELECT FROM vendor_checkout_addresses WHERE hold_id=h.id)
 AND w.ends_at>clock_timestamp() AND w.closed_at IS NULL AND NOT EXISTS(SELECT FROM vendor_delivery_requests WHERE shipment_id=s.id)
 FOR UPDATE OF o,s`, in.Shipment, in.Buyer, in.Checkout, in.Quote, in.Digest).Scan(&out.Expires)
			if errors.Is(err, pgx.ErrNoRows) {
				return domainkit.Change{}, missingOrder()
			}
			if err != nil {
				return domainkit.Change{}, err
			}
			tag, err := tx.Exec(ctx, `INSERT INTO vendor_pickup_delegations(id,shipment_id,buyer_ref,delegate_ref,expires_at)
 SELECT $1,$2,$3,$4,$5 WHERE $5::timestamptz>clock_timestamp() AND NOT EXISTS(SELECT FROM vendor_delivery_requests WHERE shipment_id=$2) ON CONFLICT DO NOTHING`, out.ID, in.Shipment, in.Buyer, in.Delegate, out.Expires)
			if err != nil {
				return domainkit.Change{}, err
			}
			if tag.RowsAffected() != 1 {
				return domainkit.Change{}, shipmentConflict()
			}
		}
		return domainkit.Change{Body: out, Audit: &audit.Event{Action: "shipment.delegate", TargetType: "pickup_permit", TargetID: out.ID, Changes: map[string]any{"state": out.State, "shipment_id": in.Shipment}}}, nil
	})
}

func (s *svc) inspectAsDelegate(w http.ResponseWriter, r *http.Request) {
	var d domainkit.DelegatedInspection
	s.rt.Command(w, r, "shipment.delegate_inspection", &d, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if !signedBuyer(ctx, d.Delegate) {
			return domainkit.Change{}, missingOrder()
		}
		in := domainkit.BuyerInspection{PickupInspection: d.PickupInspection}
		e := tx.QueryRow(ctx, `SELECT q.buyer_ref,q.checkout_ref,q.id,q.digest FROM vendor_pickup_delegations d JOIN vendor_shipments s ON s.id=d.shipment_id
 JOIN vendor_seller_orders o ON o.id=s.order_id JOIN vendor_checkout_holds h ON h.id=o.hold_id JOIN vendor_commerce_quotes q ON q.id=h.quote_id
 JOIN vendor_pickup_windows w ON w.id=s.window_id
 WHERE d.id=$1 AND d.shipment_id=$2 AND d.delegate_ref=$3 AND q.buyer_ref=d.buyer_ref AND d.revoked_at IS NULL AND d.used_at IS NULL
 AND d.expires_at>clock_timestamp() AND w.closed_at IS NULL AND w.ends_at>clock_timestamp()
 AND NOT EXISTS(SELECT FROM vendor_delivery_requests WHERE shipment_id=s.id) FOR UPDATE OF o,s,d`, d.Permit, d.Shipment, d.Delegate).Scan(&in.Buyer, &in.Checkout, &in.Quote, &in.Digest)
		if errors.Is(e, pgx.ErrNoRows) {
			return domainkit.Change{}, missingOrder()
		}
		if e != nil {
			return domainkit.Change{}, e
		}
		tag, e := tx.Exec(ctx, "UPDATE vendor_pickup_delegations SET used_at=clock_timestamp() WHERE id=$1 AND used_at IS NULL AND revoked_at IS NULL AND expires_at>clock_timestamp()", d.Permit)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, missingOrder()
		}
		result, e := s.finishInspection(ctx, tx, in, &d.Permit)
		if e != nil {
			return domainkit.Change{}, e
		}
		receipt := map[string]any{"shipment_id": d.Shipment, "state": d.Outcome}
		if evidence, ok := result.Body.(map[string]any)["evidence_digest"]; ok {
			receipt["evidence_digest"] = evidence
		}
		result.Body = receipt
		return result, nil
	})
}
