package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

// A transport request is an alternative to collection at the selected
// warehouse. The buyer supplies an opaque destination, never a fee or ETA.
func (s *svc) requestDelivery(w http.ResponseWriter, r *http.Request) {
	var in domainkit.BuyerDelivery
	s.rt.Command(w, r, "shipment.delivery", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if !signedBuyer(ctx, in.Buyer) {
			return domainkit.Change{}, missingOrder()
		}
		if in.Destination.ValidateV7() != nil || !regionRE.MatchString(in.Region) || !slices.Contains([]string{"VENDOR", "KARRYAM"}, in.Mode) {
			return domainkit.Change{}, apperrors.InvalidRequest("Specify a destination, region and delivery method.")
		}
		var start, end time.Time
		e := tx.QueryRow(ctx, `SELECT w.starts_at,w.ends_at FROM vendor_shipments h JOIN vendor_seller_orders o ON o.id=h.order_id
 JOIN vendor_checkout_holds c ON c.id=o.hold_id JOIN vendor_commerce_quotes q ON q.id=c.quote_id
 JOIN vendor_pickup_windows w ON w.id=h.window_id
 WHERE h.id=$1 AND h.state IN ('PICKED','PACKED') AND c.state='PAID' AND q.buyer_ref=$2 AND q.checkout_ref=$3 AND q.digest=$4 AND q.id=$5
 AND o.state IN ('PAID','PARTIAL') AND w.ends_at>now()
 AND NOT EXISTS(SELECT FROM vendor_checkout_addresses a WHERE a.hold_id=c.id AND (a.region<>$6 OR a.recipient_ref<>$7))
 AND NOT EXISTS(SELECT FROM vendor_pickup_delegations d WHERE d.shipment_id=h.id AND d.revoked_at IS NULL AND d.used_at IS NULL)
 FOR UPDATE OF o,h FOR SHARE OF w`, in.Shipment, in.Buyer, in.Checkout, in.Digest, in.Quote, in.Region, in.Destination).Scan(&start, &end)
		if errors.Is(e, pgx.ErrNoRows) {
			return domainkit.Change{}, missingOrder()
		}
		if e != nil {
			return domainkit.Change{}, e
		}
		// Do not consume the shipment's exclusive delivery choice when no
		// adapter can serve it. Pickup or vendor delivery remains possible.
		if in.Mode == "KARRYAM" && !s.carrierAvailable() {
			return domainkit.Change{}, apperrors.Unavailable("Carrier unavailable. Choose pickup or vendor delivery.")
		}
		var appointment *domainkit.DeliveryAppointment
		if in.Site != nil {
			if !validSiteAppointment(in.Site, in.Mode, start, end, s.rt.Now()) {
				return domainkit.Change{}, apperrors.InvalidRequest("Choose a site appointment within the reserved window, valid handling responsibilities and explicit access consent.")
			}
			appointment = &in.Site.DeliveryAppointment
		}
		tag, e := tx.Exec(ctx, "INSERT INTO vendor_delivery_requests(shipment_id,destination_ref,region,mode,appointment) SELECT $1,$2,$3,$4,$5 WHERE NOT EXISTS(SELECT FROM vendor_pickup_delegations WHERE shipment_id=$1 AND revoked_at IS NULL AND used_at IS NULL) ON CONFLICT DO NOTHING", in.Shipment, in.Destination, in.Region, in.Mode, appointment)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, shipmentConflict()
		}
		receipt := map[string]any{"shipment_id": in.Shipment, "mode": in.Mode}
		if appointment != nil {
			tag, e = tx.Exec(ctx, `INSERT INTO vendor_delivery_instructions(shipment_id,instructions,expires_at)
 SELECT $1,$2,$3 WHERE $3::timestamptz>clock_timestamp()`, in.Shipment, in.Site.Instructions, appointment.End)
			if e != nil {
				return domainkit.Change{}, e
			}
			if tag.RowsAffected() != 1 {
				return domainkit.Change{}, shipmentConflict()
			}
			receipt["appointment"] = appointment
		}
		return domainkit.Change{Status: 201, Body: receipt, Audit: &audit.Event{Action: "delivery.request", TargetType: "shipment", TargetID: in.Shipment}}, nil
	})
}

type freight struct {
	Weight     int64  `json:"weight_grams"`
	Length     int64  `json:"length_mm"`
	Width      int64  `json:"width_mm"`
	Height     int64  `json:"height_mm"`
	Vehicle    string `json:"vehicle"`
	Handling   string `json:"handling"`
	Restricted *bool  `json:"restricted"`
}

type TransportTerms struct {
	Appointment *domainkit.DeliveryAppointment `json:"appointment,omitempty"`
	freight
	ID          ids.ID    `json:"id"`
	Shipment    ids.ID    `json:"shipment_id"`
	Order       ids.ID    `json:"order_id"`
	Origin      ids.ID    `json:"warehouse_id"`
	Destination ids.ID    `json:"destination_ref"`
	Region      string    `json:"region"`
	Mode        string    `json:"mode"`
	Unit        string    `json:"unit"`
	Qty         string    `json:"quantity"`
	Start       time.Time `json:"start"`
	End         time.Time `json:"end"`
}
type transportJob struct {
	Contract          *CarrierContract `json:"-"`
	Terms             TransportTerms
	Version, Remote   int64
	Digest, State     string
	Quote, Ref, Proof *ids.ID
	Expires           *time.Time
	Fee               *int64
	Reason            string
}

const transportColumns = `terms,version,remote_version,digest,state,quote_ref,job_ref,proof_ref,quote_expiry,fee_minor,coalesce(explanation,''),carrier_contract`

func loadTransport(row pgx.Row) (transportJob, error) {
	var j transportJob
	e := row.Scan(&j.Terms, &j.Version, &j.Remote, &j.Digest, &j.State, &j.Quote, &j.Ref, &j.Proof, &j.Expires, &j.Fee, &j.Reason, &j.Contract)
	if errors.Is(e, pgx.ErrNoRows) {
		e = shipmentConflict()
	}
	return j, e
}

func (s *svc) transportRecord(ctx context.Context, tx pgx.Tx, j transportJob) error {
	_, e := tx.Exec(ctx, "INSERT INTO vendor_transport_history(job_id,version,state) VALUES($1,$2,$3)", j.Terms.ID, j.Version, j.State)
	if e != nil {
		return e
	}
	if j.State == "DELIVERED" || j.State == "FAILED" || j.State == "CANCELLED" {
		if _, e = tx.Exec(ctx, "DELETE FROM vendor_delivery_instructions WHERE shipment_id=$1", j.Terms.Shipment); e != nil {
			return e
		}
	}
	return s.emit(ctx, tx, "artisan.transport.changed.v1", "transport_job", j.Terms.ID, map[string]any{"id": j.Terms.ID, "shipment_id": j.Terms.Shipment, "state": j.State, "version": j.Version})
}
func (s *svc) advanceTransport(ctx context.Context, tx pgx.Tx, j *transportJob) error {
	tag, e := tx.Exec(ctx, `UPDATE vendor_transport_jobs SET version=version+1,remote_version=$3,state=$4,quote_ref=$5,job_ref=$6,proof_ref=$7,quote_expiry=$8,
 fee_minor=$9,carrier_contract=$11,explanation=nullif($10,''),next_attempt=now(),updated_at=clock_timestamp() WHERE id=$1 AND version=$2`, j.Terms.ID, j.Version, j.Remote, j.State, j.Quote, j.Ref, j.Proof, j.Expires, j.Fee, j.Reason, j.Contract)
	if e != nil {
		return e
	}
	if tag.RowsAffected() != 1 {
		return shipmentConflict()
	}
	j.Version++
	return s.transportRecord(ctx, tx, *j)
}

func (s *svc) transportAction(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, e := pathID(r)
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		var input struct {
			freight
			Version int64   `json:"version"`
			Fee     *int64  `json:"fee_minor"`
			Reason  string  `json:"reason"`
			Proof   *ids.ID `json:"proof_ref"`
		}
		s.rt.Command(w, r, "transport."+action, &input, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			actor := domainkit.ActorID(ctx)
			t := TransportTerms{ID: ids.New(), Shipment: id, freight: input.freight}
			e := tx.QueryRow(ctx, `SELECT o.id,d.mode,d.destination_ref,d.region,w.warehouse_id,w.starts_at,w.ends_at,h.qty::text,l.snapshot->>'unit',d.appointment
 FROM vendor_shipments h JOIN vendor_delivery_requests d ON d.shipment_id=h.id JOIN vendor_seller_orders o ON o.id=h.order_id
 JOIN vendor_order_lines l ON l.id=h.line_id JOIN vendor_pickup_windows w ON w.id=h.window_id JOIN provider_workspaces a ON a.id=o.workspace_id
 JOIN vendor_checkout_holds c ON c.id=o.hold_id
 WHERE h.id=$1 AND a.created_by=$2 AND c.state='PAID' AND h.state='PACKED' AND o.state IN ('PAID','PARTIAL') FOR UPDATE OF o,h`, id, actor).Scan(&t.Order, &t.Mode, &t.Destination, &t.Region, &t.Origin, &t.Start, &t.End, &t.Qty, &t.Unit, &t.Appointment)
			if errors.Is(e, pgx.ErrNoRows) {
				return domainkit.Change{}, missingOrder()
			}
			if e != nil {
				return domainkit.Change{}, e
			}
			if t.Appointment != nil {
				t.Start, t.End = t.Appointment.Start, t.Appointment.End
				if action == "delivered" && s.rt.Now().Before(t.Start) {
					return domainkit.Change{}, shipmentConflict()
				}
			}
			if action != "cancel_transport" && action != "fail" {
				if !s.rt.Now().Before(t.End) {
					return domainkit.Change{}, shipmentConflict()
				}
				if e = checkShipmentSafety(ctx, tx, t.Order, ids.Nil, id); e != nil {
					return domainkit.Change{}, e
				}
			}
			vendor := t.Mode == "VENDOR"
			var j transportJob
			if action == "quote" {
				if !vendor && !s.carrierAvailable() {
					return domainkit.Change{}, apperrors.Unavailable("Carrier quoting is unavailable.")
				}
				if t.Weight < 1 || t.Weight > 1000000000 || t.Length < 1 || t.Width < 1 || t.Height < 1 || max(t.Length, t.Width, t.Height) > 100000 ||
					!slices.Contains([]string{"BIKE", "VAN", "TRUCK", "FLATBED"}, t.Vehicle) || !jobText(t.Handling) || len(t.Handling) > 250 || t.Restricted == nil || *t.Restricted ||
					vendor && (input.Fee == nil || *input.Fee < 0 || *input.Fee > 9000000000000000) || !vendor && input.Fee != nil {
					return domainkit.Change{}, shipmentConflict()
				}
				raw, _ := json.Marshal(t)
				j = transportJob{Terms: t, Version: 1, State: "QUOTING", Digest: security.SHA256Hex(raw)}
				if vendor {
					j.State = "QUOTED"
					j.Expires = &t.End
					j.Fee = input.Fee
				}
				tag, e := tx.Exec(ctx, `INSERT INTO vendor_transport_jobs(id,shipment_id,terms,digest,state,fee_minor,quote_expiry)
 VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT DO NOTHING`, t.ID, id, t, j.Digest, j.State, j.Fee, j.Expires)
				if e != nil {
					return domainkit.Change{}, e
				}
				if tag.RowsAffected() != 1 {
					return domainkit.Change{}, shipmentConflict()
				}
				if e = s.transportRecord(ctx, tx, j); e != nil {
					return domainkit.Change{}, e
				}
			} else {
				j, e = loadTransport(tx.QueryRow(ctx, "SELECT "+transportColumns+" FROM vendor_transport_jobs WHERE shipment_id=$1 FOR UPDATE", id))
				if e != nil {
					return domainkit.Change{}, e
				}
				if vendor && (action == "dispatch" || action == "delivered") {
					if e = checkStopOrder(ctx, tx, j.Terms.ID, action == "delivered"); e != nil {
						return domainkit.Change{}, e
					}
				}
				if input.Version != j.Version {
					return domainkit.Change{}, shipmentConflict()
				}
				switch {
				case action == "book" && j.State == "QUOTED" && j.Expires != nil && j.Expires.After(s.rt.Now()) && j.Fee != nil && input.Fee != nil && *input.Fee == *j.Fee:
					j.State = "BOOKING"
					if vendor {
						j.State = "BOOKED"
					}
				case action == "dispatch" && j.State == "BOOKED" && vendor:
					j.State = "DISPATCHED"
				case action == "delivered" && j.State == "DISPATCHED" && vendor && input.Proof != nil && input.Proof.ValidateV7() == nil:
					j.State = "DELIVERED"
					j.Proof = input.Proof
				case action == "fail" && j.State == "DISPATCHED" && vendor && jobText(input.Reason):
					j.State = "FAILED"
					j.Reason = input.Reason
				case action == "cancel_transport" && slices.Contains([]string{"QUOTING", "QUOTED", "BOOKED"}, j.State) && jobText(input.Reason):
					if j.State == "BOOKED" && !vendor {
						j.State = "CANCELLING"
					} else {
						j.State = "CANCELLED"
					}
					j.Reason = input.Reason
				default:
					return domainkit.Change{}, shipmentConflict()
				}
				if e = s.advanceTransport(ctx, tx, &j); e != nil {
					return domainkit.Change{}, e
				}
			}
			return domainkit.Change{Body: map[string]any{"id": j.Terms.ID, "version": j.Version, "state": j.State, "fee_minor": j.Fee, "fee_payer": "VENDOR"}, Audit: &audit.Event{Action: "transport." + action, TargetType: "transport_job", TargetID: j.Terms.ID}}, nil
		})
	}
}
