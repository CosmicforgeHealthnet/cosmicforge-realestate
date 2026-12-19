package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

type routeStop struct {
	Workspace ids.ID
	Terms     TransportTerms
	Version   int64
}

// A route is an ordering of independent bookings. It has no authority to
// substitute a destination, change the vehicle, pool fees or accept goods.
func (s *svc) createDeliveryRoute(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Shipments []ids.ID `json:"shipment_ids"`
	}
	s.rt.Command(w, r, "delivery.route", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if e := requireStaffStepUp(ctx, tx); e != nil {
			return domainkit.Change{}, e
		}
		if len(in.Shipments) < 2 || len(in.Shipments) > 25 {
			return domainkit.Change{}, apperrors.InvalidRequest("Choose 2 to 25 independently booked shipments.")
		}
		for _, id := range in.Shipments {
			if id.ValidateV7() != nil {
				return domainkit.Change{}, shipmentConflict()
			}
		}
		actor := domainkit.ActorID(ctx)
		// Lock all jobs in stable order, independent of the requested stop order.
		rows, e := tx.Query(ctx, `SELECT o.workspace_id,j.terms,j.version
 FROM vendor_transport_jobs j JOIN vendor_shipments h ON h.id=j.shipment_id
 JOIN vendor_seller_orders o ON o.id=h.order_id
 JOIN vendor_checkout_holds c ON c.id=o.hold_id
 JOIN provider_workspaces w ON w.id=o.workspace_id
 JOIN vendor_pickup_windows p ON p.id=h.window_id
 JOIN vendor_warehouses wh ON wh.id=p.warehouse_id AND wh.workspace_id=w.id
 WHERE h.id=ANY($1::uuid[]) AND w.created_by=$2 AND w.closed_at IS NULL
 AND j.state='BOOKED' AND j.terms->>'mode'='VENDOR' AND j.terms->>'warehouse_id'=wh.id::text
 AND h.state='PACKED' AND o.state IN ('PAID','PARTIAL') AND c.state='PAID'
 AND wh.closed_at IS NULL AND p.closed_at IS NULL
 ORDER BY j.id FOR UPDATE OF j`, in.Shipments, actor)
		if e != nil {
			return domainkit.Change{}, e
		}
		stops, e := pgx.CollectRows(rows, pgx.RowToStructByPos[routeStop])
		if e != nil {
			return domainkit.Change{}, e
		}
		if len(stops) != len(in.Shipments) {
			return domainkit.Change{}, shipmentConflict()
		}
		byID := map[ids.ID]routeStop{}
		first := stops[0]
		destinations := map[ids.ID]bool{}
		for _, stop := range stops {
			t := stop.Terms
			if stop.Workspace != first.Workspace || t.Origin != first.Terms.Origin || t.Region != first.Terms.Region || t.Vehicle != first.Terms.Vehicle || destinations[t.Destination] || t.Restricted == nil || *t.Restricted {
				return domainkit.Change{}, shipmentConflict()
			}
			destinations[t.Destination] = true
			byID[t.Shipment] = stop
		}
		route := ids.New()
		_, e = tx.Exec(ctx, "INSERT INTO vendor_delivery_routes(id,workspace_id,warehouse_id,created_by) VALUES($1,$2,$3,$4)", route, first.Workspace, first.Terms.Origin, actor)
		if e != nil {
			return domainkit.Change{}, e
		}
		earliest := s.rt.Now()
		for i, shipment := range in.Shipments {
			stop := byID[shipment]
			t := stop.Terms
			if t.Start.After(earliest) {
				earliest = t.Start
			}
			if !earliest.Before(t.End) {
				return domainkit.Change{}, shipmentConflict()
			}
			tag, e := tx.Exec(ctx, `INSERT INTO vendor_delivery_stops(route_id,position,job_id,booked_version)
 VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING`, route, i+1, t.ID, stop.Version)
			if e != nil {
				return domainkit.Change{}, e
			}
			if tag.RowsAffected() != 1 {
				return domainkit.Change{}, shipmentConflict()
			}
		}
		return domainkit.Change{Status: 201, Body: map[string]any{"id": route, "shipment_ids": in.Shipments, "fee_payer": "VENDOR"}, Audit: &audit.Event{Action: "delivery.route", TargetType: "delivery_route", TargetID: route}}, nil
	})
}

func (s *svc) deliveryRoute(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	ctx := r.Context()
	id, e := pathID(r)
	if e == nil {
		e = requireStaffStepUp(ctx, s.rt.Pool)
	}
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var out json.RawMessage
	e = s.rt.Pool.QueryRow(ctx, `SELECT jsonb_build_object('id',r.id,'warehouse_id',r.warehouse_id,'fee_payer','VENDOR',
 'stops',jsonb_agg(jsonb_build_object('position',d.position,'shipment_id',j.shipment_id,'version',j.version,
 'state',j.state,'vehicle',j.terms->>'vehicle','region',j.terms->>'region','starts_at',j.terms->'start',
 'ends_at',j.terms->'end','fee_minor',j.fee_minor) ORDER BY d.position))
 FROM vendor_delivery_routes r JOIN provider_workspaces w ON w.id=r.workspace_id AND w.closed_at IS NULL
 JOIN vendor_delivery_stops d ON d.route_id=r.id JOIN vendor_transport_jobs j ON j.id=d.job_id
 WHERE r.id=$1 AND w.created_by=$2 GROUP BY r.id`, id, domainkit.ActorID(ctx)).Scan(&out)
	if errors.Is(e, pgx.ErrNoRows) {
		e = missingOrder()
	}
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	domainkit.Data(w, 200, out)
}

// Earlier stops may be on the vehicle when the next job is dispatched.
// Delivery proof must follow stop order. A cancelled or failed stop does
// not strand later jobs and never supplies proof for another buyer.
func checkStopOrder(ctx context.Context, tx pgx.Tx, id ids.ID, delivering bool) error {
	var blocked bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM vendor_delivery_stops d
 JOIN vendor_delivery_stops prior ON prior.route_id=d.route_id AND prior.position<d.position
 JOIN vendor_transport_jobs j ON j.id=prior.job_id
 WHERE d.job_id=$1 AND j.state NOT IN ('CANCELLED','FAILED','DELIVERED')
 AND ($2::boolean OR j.state<>'DISPATCHED'))`, id, delivering).Scan(&blocked)
	if err == nil && blocked {
		return shipmentConflict()
	}
	return err
}
