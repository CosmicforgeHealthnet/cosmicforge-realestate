package customer

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events/jetstream"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

type sourceChange struct {
	durable, aggregate, family string
}

// Separate single-subject durables let the broker enforce each exact filter.
var sourceChanges = map[string]sourceChange{
	"artisan.product.changed.v1":          {"marketplace-refresh-product-changed", "product", "products"},
	"artisan.inventory.changed.v1":        {"marketplace-refresh-inventory-changed", "stock_alert", "stock"},
	"artisan.reservation.expired.v1":      {"marketplace-refresh-reservation-expired", "stock_reservation", "stock"},
	"artisan.service.published.v1":        {"marketplace-refresh-service-published", "service_offering", "services"},
	"artisan.service.withdrawn.v1":        {"marketplace-refresh-service-withdrawn", "service_offering", "services"},
	"artisan.slot.changed.v1":             {"marketplace-refresh-slot-changed", "service_slot", "slots"},
	"artisan.package.published.v1":        {"marketplace-refresh-package-published", "mixed_package", "packages"},
	"artisan.invitation.changed.v1":       {"marketplace-refresh-invitation-changed", "job_request", "jobs"},
	"artisan.service_quote.locked.v1":     {"marketplace-refresh-service-quote-locked", "service_booking", "bookings"},
	"artisan.variation.changed.v1":        {"marketplace-refresh-variation-changed", "service_visit", "bookings"},
	"artisan.job_request.changed.v1":      {"marketplace-refresh-job-request-changed", "job_request", "jobs"},
	"artisan.booking.changed.v1":          {"marketplace-refresh-booking-changed", "service_booking", "bookings"},
	"artisan.rental.state_changed.v1":     {"marketplace-refresh-rental-state-changed", "rental", "rentals"},
	"artisan.seller_order.updated.v1":     {"marketplace-refresh-seller-order-updated", "seller_order", "orders"},
	"artisan.product_warranty.changed.v1": {"marketplace-refresh-product-warranty-changed", "product_warranty", "product_warranties"},
	"artisan.product_claim.changed.v1":    {"marketplace-refresh-product-claim-changed", "product_claim", "product_warranties"},
	"artisan.service_warranty.changed.v1": {"marketplace-refresh-service-warranty-changed", "service_warranty", "service_warranties"},
	"artisan.return.changed.v1":           {"marketplace-refresh-return-changed", "goods_return", "returns"},
}

func subscribeSourceChanges(ctx context.Context, rt *domainkit.Runtime, conn *jetstream.Conn) {
	for topic, source := range sourceChanges {
		rt.ConsumeFrom(ctx, conn, "artisan", platform.ArtisanService, source.durable, []string{topic}, SourceRefreshHandler())
	}
}

// SourceRefreshHandler invalidates reads only. A hint can neither identify a
// customer nor create an entitlement. The inbox and counter commit together.
func SourceRefreshHandler() domainkit.Handler {
	topics := make([]string, 0, len(sourceChanges))
	for topic := range sourceChanges {
		topics = append(topics, topic)
	}
	return domainkit.UpstreamHandler(platform.ArtisanService, topics, func(ctx context.Context, tx pgx.Tx, e events.Envelope) error {
		source := sourceChanges[e.EventType]
		var p struct {
			ID       ids.ID `json:"id"`
			Booking  ids.ID `json:"booking_id"`
			Action   string `json:"action"`
			Version  int64  `json:"version"`
			Checkout ids.ID `json:"checkout_ref"`
			Shipment ids.ID `json:"shipment_id"`
			Warranty ids.ID `json:"warranty_id"`
			Kind     string `json:"kind"`
			State    string `json:"state"`
		}
		invalid := events.Permanent(errors.New("invalid Provider change"))
		if e.EventID.ValidateV7() != nil || e.AggregateType != source.aggregate || e.AggregateID.ValidateV7() != nil || e.OccurredAt.IsZero() || e.OccurredAt.After(time.Now().Add(time.Minute)) || e.DecodePayload(&p) != nil || (source.family != "stock" && p.Version < 1) {
			return invalid
		}
		switch e.AggregateType {
		case "service_visit":
			if p.Booking != e.AggregateID || !slices.Contains([]string{"propose-change", "decline-change", "withdraw-change", "approve-change"}, p.Action) {
				return invalid
			}
		case "job_request", "service_booking":
			if p.ID != e.AggregateID || e.EventType == "artisan.invitation.changed.v1" && !slices.Contains([]string{"OPEN", "INTEREST", "INVITATION_ACCEPTED", "CANCELLED", "DECLINED", "WITHDRAWN", "EXPIRED"}, p.State) || e.EventType == "artisan.service_quote.locked.v1" && p.State != "LOCKED" {
				return invalid
			}
		case "seller_order":
			if p.Checkout.ValidateV7() != nil || p.State == "" {
				return invalid
			}
			// Only advance the due time. Signed readback determines whether a
			// pending operation completed, even after a delayed or duplicate hint.
			if _, err := tx.Exec(ctx, `UPDATE commerce_checkouts SET reconcile_at=least(reconcile_at,now()+interval '5 seconds')
 WHERE id=$1 AND (pending_action IS NOT NULL OR state='PAYMENT_PENDING' OR (state='HELD' AND $2::text IN ('CANCELLED','EXPIRED')))`, p.Checkout, p.State); err != nil {
				return err
			}
		case "service_warranty":
			if p.Warranty != e.AggregateID {
				return invalid
			}
		case "product_warranty":
			if p.Shipment.ValidateV7() != nil {
				return invalid
			}
		default:
			if p.ID != e.AggregateID || source.aggregate == "stock_alert" && p.Kind != "EXPIRED" && p.Kind != "REORDER" {
				return invalid
			}
		}
		_, err := tx.Exec(ctx, `INSERT INTO customer_source_watermarks(family,generation,source_time) VALUES($1,1,$2)
 ON CONFLICT(family) DO UPDATE SET generation=customer_source_watermarks.generation+1,source_time=greatest(customer_source_watermarks.source_time,excluded.source_time)`, source.family, e.OccurredAt)
		return err
	})
}

// Read through the signed source even with no events or a disconnected
// broker. A change during the read discards that reply and fetches once more
// under the same actor. Decode only the selected response, so a field removed
// on the retry cannot survive from a superseded grant. Never retry a write.
func (s *svc) sourceRead(ctx context.Context, req httpx.Request, out any, families ...string) error {
	if req.Method != http.MethodGet {
		return errors.New("source read requires GET")
	}
	if len(families) == 0 {
		return s.deps.Artisans.Do(ctx, req, out)
	}
	generation := func() (int64, error) {
		var n int64
		err := s.rt.Pool.QueryRow(ctx, `SELECT coalesce(sum(generation),0)::bigint FROM customer_source_watermarks WHERE family=ANY($1::text[])`, families).Scan(&n)
		return n, err
	}
	before, err := generation()
	if err != nil {
		return err
	}
	var raw json.RawMessage
	if err = s.deps.Artisans.Do(ctx, req, &raw); err != nil {
		return err
	}
	after, err := generation()
	if err != nil {
		return err
	}
	if before != after {
		return s.deps.Artisans.Do(ctx, req, out)
	}
	return json.Unmarshal(raw, out)
}
