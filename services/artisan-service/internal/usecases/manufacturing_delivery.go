package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/jackc/pgx/v5"
)

type factoryDispatch struct {
	Version  int64     `json:"version"`
	Tracking string    `json:"tracking_reference"`
	Code     string    `json:"code"`
	Until    time.Time `json:"valid_until"`
}

func dispatchFactory(ctx context.Context, tx pgx.Tx, o factoryOrder, in *factoryDispatch) (string, error) {
	if !o.Custom || o.State != "FINISHED" && o.State != "PAID" && o.State != "DISPATCHED" {
		return "", factoryConflict()
	}
	if !jobText(in.Tracking) || !pickupCode.MatchString(in.Code) {
		return "", apperrors.InvalidRequest("Include a tracking reference and a fresh 16-character hexadecimal code.")
	}
	tag, e := tx.Exec(ctx, `INSERT INTO vendor_factory_dispatches(order_id,tracking_reference,proof_hash,proof_until)
 SELECT o.id,$2,$3,$4 FROM vendor_custom_orders o JOIN vendor_manufacturing_history h ON h.order_id=o.id AND h.version=o.quote_version
 WHERE o.id=$1 AND $4::timestamptz>clock_timestamp() AND $4<=clock_timestamp()+interval '24 hours'
 AND (h.snapshot->>'total_minor')::bigint=(SELECT sum(deposit_minor) FROM vendor_factory_advances a WHERE a.order_id=o.id AND allocation_ref IS NOT NULL)
 ON CONFLICT(order_id) DO UPDATE SET proof_hash=excluded.proof_hash,proof_until=excluded.proof_until
 WHERE vendor_factory_dispatches.tracking_reference=excluded.tracking_reference AND vendor_factory_dispatches.proof_hash<>excluded.proof_hash`, o.ID, in.Tracking, hashCode(in.Code), in.Until)
	if e == nil && tag.RowsAffected() != 1 {
		return "", factoryConflict()
	}
	return "DISPATCHED", e
}

func deliverFactory(ctx context.Context, tx pgx.Tx, o factoryOrder, in *domainkit.ManufacturingHandover) (string, error) {
	if o.State != "DISPATCHED" || !pickupCode.MatchString(in.Code) {
		return "", factoryConflict()
	}
	tag, e := tx.Exec(ctx, `WITH delivered AS (
 UPDATE vendor_stock_lots l SET on_hand=l.on_hand-o.qty,version=l.version+1
 FROM vendor_custom_orders o JOIN vendor_production_receipts r ON r.order_id=o.id
 JOIN vendor_factory_dispatches d ON d.order_id=o.id JOIN vendor_product_versions v ON v.product_id=o.product_id AND v.version=o.product_version
 WHERE o.id=$1 AND o.buyer_ref=$2 AND l.id=r.lot_id AND l.owner_ref='CUSTOMER' AND l.on_hand>=o.qty AND d.proof_hash=$3 AND d.proof_until>clock_timestamp()
 RETURNING o.id,l.id lot,o.qty,(v.payload->>'warranty_days')::integer warranty_days,(v.payload->>'return_window_days')::integer return_days
 ) INSERT INTO vendor_factory_deliveries(order_id,lot_id,qty,warranty_until,return_until)
 SELECT id,lot,qty,CASE WHEN warranty_days>0 THEN now()+warranty_days*interval '1 day' END,
 CASE WHEN return_days>0 THEN now()+return_days*interval '1 day' END FROM delivered`, o.ID, domainkit.ActorID(ctx), hashCode(in.Code))
	if e == nil && tag.RowsAffected() != 1 {
		return "", factoryConflict()
	}
	return "DELIVERED", e
}

func (s *svc) linkInstallation(ctx context.Context, tx pgx.Tx, o factoryOrder, in *domainkit.ManufacturingInstallation, proof saleChecks) error {
	if o.State != "DELIVERED" || len(proof.scopes) != 1 || !s.rt.Now().Before(proof.validUntil) {
		return factoryConflict()
	}
	v, e := visitProof(ctx, tx, in.Booking, true)
	if e != nil {
		return e
	}
	if v != proof.scopes[0] {
		return workerChanged()
	}
	tag, e := tx.Exec(ctx, `INSERT INTO vendor_factory_installations(order_id,booking_id)
 SELECT $1,id FROM artisan_service_bookings WHERE id=$2 AND buyer_ref=$3 AND state='CONFIRMED' FOR SHARE ON CONFLICT DO NOTHING`, o.ID, in.Booking, domainkit.ActorID(ctx))
	if e == nil && tag.RowsAffected() != 1 {
		return factoryConflict()
	}
	return e
}

func (s *svc) installationProof(ctx context.Context, in *domainkit.ManufacturingInstallation) (saleChecks, error) {
	var ok bool
	e := s.rt.Pool.QueryRow(ctx, "SELECT true FROM artisan_service_bookings WHERE id=$1 AND buyer_ref=$2 AND state='CONFIRMED'", in.Booking, domainkit.ActorID(ctx)).Scan(&ok)
	if errors.Is(e, pgx.ErrNoRows) {
		return saleChecks{}, missingBooking()
	}
	if e != nil {
		return saleChecks{}, e
	}
	v, e := visitProof(ctx, s.rt.Pool, in.Booking, false)
	if e != nil {
		return saleChecks{}, e
	}
	return s.verifyScopes(ctx, saleChecks{[]saleScope{v}, s.rt.Now().Add(time.Hour)}, Role)
}

// Record exactly what the original purchase promised, even if the advertised
// window elapsed or no standard return period was offered. Filing for review
// grants neither an extension of warranty nor authority to move stock or funds.
func (s *svc) factoryReturn(ctx context.Context, tx pgx.Tx, o factoryOrder, in *domainkit.ManufacturingDecision) (domainkit.Change, error) {
	if !o.Custom || o.State != "DELIVERED" {
		return domainkit.Change{}, factoryConflict()
	}
	var review json.RawMessage
	err := tx.QueryRow(ctx, `SELECT jsonb_build_object('version',$2::bigint,'reason',$3::text,'product_version',o.product_version,
 'received_at',d.received_at,'batch',l.batch,'serial',l.serial,'return_terms',v.payload->>'return_terms','return_until',d.return_until,
 'window',CASE WHEN d.return_until IS NULL THEN 'NO_WINDOW_REVIEW' WHEN d.return_until<=$4::timestamptz THEN 'ELAPSED_REVIEW' ELSE 'IN_WINDOW' END)
 FROM vendor_custom_orders o JOIN vendor_product_versions v ON v.product_id=o.product_id AND v.version=o.product_version
 JOIN vendor_factory_deliveries d ON d.order_id=o.id JOIN vendor_stock_lots l ON l.id=d.lot_id
 WHERE o.id=$1 AND o.buyer_ref=$5`, o.ID, in.Version, in.Reason, s.rt.Now(), domainkit.ActorID(ctx)).Scan(&review)
	if errors.Is(err, pgx.ErrNoRows) {
		return domainkit.Change{}, factoryConflict()
	}
	if err != nil {
		return domainkit.Change{}, err
	}
	return s.commitFactory(ctx, tx, o, "WARRANTY_CLAIM", "return", review, false)
}

func factoryClaim(ctx context.Context, tx pgx.Tx, o factoryOrder, action string) (string, error) {
	switch {
	case action == "claim" && o.State == "DELIVERED":
		var valid bool
		e := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM vendor_factory_deliveries WHERE order_id=$1
 AND warranty_until>clock_timestamp())`, o.ID).Scan(&valid)
		if e != nil {
			return "", e
		}
		if valid {
			return "WARRANTY_CLAIM", nil
		}
	case action == "remedy" && (o.State == "WARRANTY_CLAIM" || o.State == "REMEDY_DISPUTED"):
		return "REMEDY_PROPOSED", nil
	case action == "dispute" && o.State == "REMEDY_PROPOSED":
		return "REMEDY_DISPUTED", nil
	case action == "resolve" && o.State == "REMEDY_PROPOSED":
		return "DELIVERED", nil
	}
	return "", factoryConflict()
}
