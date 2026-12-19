package integration

import (
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/marketplace-service/internal/customer"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/marketplace-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events/jetstream"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

func TestMarketplaceProviderRefreshBroker(t *testing.T) {
	ctx := t.Context()
	k := domaintest.New(t, platform.MarketplaceService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App { return customer.NewWith(rt, customer.Deps{}) })
	broker := k.Broker()
	prefix := k.RT.Cfg.SubjectPrefix
	if err := broker.Conn.EnsureStream(ctx, jetstream.StreamConfig{Name: jetstream.StreamName(prefix, "artisan"), Subjects: []string{prefix + ".artisan.>"}}); err != nil {
		t.Fatal(err)
	}
	// Each event is queued before startup. The projection retains only
	// twelve family counters after all eighteen durables have caught up.
	send := func(topic, kind string, p map[string]any) {
		id := ids.New()
		switch kind {
		case "service_visit":
			p["booking_id"] = id
		case "service_warranty":
			p["warranty_id"] = id
		case "product_warranty", "seller_order":
		default:
			p["id"] = id
		}
		if kind != "stock_reservation" && kind != "stock_alert" {
			p["version"] = 2
		}
		e := domaintest.Envelope(t, platform.ArtisanService, "artisan."+topic+".v1", kind, id, p)
		broker.Publish(t, prefix, e)
		broker.Publish(t, prefix, e)
	}
	send("product.changed", "product", map[string]any{"variant_ids": []ids.ID{ids.New()}, "state": "PUBLISHED"})
	send("inventory.changed", "stock_alert", map[string]any{"kind": "REORDER"})
	send("reservation.expired", "stock_reservation", map[string]any{})
	send("service.published", "service_offering", map[string]any{"service_type_id": ids.New()})
	send("service.withdrawn", "service_offering", map[string]any{"service_type_id": ids.New()})
	send("slot.changed", "service_slot", map[string]any{"service_id": ids.New(), "state": "LISTED"})
	send("package.published", "mixed_package", map[string]any{})
	send("invitation.changed", "job_request", map[string]any{"state": "INVITATION_ACCEPTED"})
	send("service_quote.locked", "service_booking", map[string]any{"state": "LOCKED"})
	send("variation.changed", "service_visit", map[string]any{"action": "approve-change"})
	send("job_request.changed", "job_request", map[string]any{"state": "QUOTED"})
	send("booking.changed", "service_booking", map[string]any{"service_id": ids.New(), "state": "CONFIRMED"})
	send("rental.state_changed", "rental", map[string]any{"state": "CLOSED"})
	send("seller_order.updated", "seller_order", map[string]any{"checkout_ref": ids.New(), "state": "CANCELLED"})
	send("product_warranty.changed", "product_warranty", map[string]any{"shipment_id": ids.New(), "state": "EXPIRED"})
	send("product_claim.changed", "product_claim", map[string]any{"warranty_id": ids.New(), "state": "ACCEPTED", "response_overdue": false})
	send("service_warranty.changed", "service_warranty", map[string]any{"action": "extend"})
	send("return.changed", "goods_return", map[string]any{"shipment_id": ids.New(), "state": "REFUNDED"})
	if err := k.App.Consumers(ctx, broker.Conn); err != nil {
		t.Fatal(err)
	}
	testkit.Eventually(t, 15*time.Second, func() bool {
		var ok bool
		return k.RT.Pool.QueryRow(ctx, `SELECT count(*)=12 AND sum(generation)=18
 AND bool_and(generation=CASE WHEN family='bookings' THEN 3 WHEN family IN ('stock','services','product_warranties','jobs') THEN 2 ELSE 1 END)
 AND (SELECT count(*) FROM processed_events WHERE consumer LIKE 'marketplace-refresh-%')=18
 FROM customer_source_watermarks`).Scan(&ok) == nil && ok
	}, "Provider refresh filters")
}
