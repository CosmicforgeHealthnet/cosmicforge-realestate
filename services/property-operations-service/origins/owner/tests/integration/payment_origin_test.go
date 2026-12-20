package integration

import (
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/integrations/payment"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// A co-hosted origin cannot consume the event ID of a historical Payment
// callback. The legitimate retry must still confirm the booking exactly once.
func TestRetainedOwnerPaymentEventAuthority(t *testing.T) {
	h := newHarness(t, withPayment)
	o, listing := h.shortletListing("30 Event Street")
	settings := shortletSettings("PLATFORM", true, false)
	settings["cancellation_policy"] = "FLEXIBLE"
	h.expect(h.write(o, "PUT", "/listings/"+listing.ID.String()+"/shortlet/settings", 0, settings), 200, "")
	b := h.requestBooking(customer(), bookingBody(listing, dayN(h.clock.now(), 5), dayN(h.clock.now(), 6), "Ife"))
	h.runJobs("shortlet-bookings-calendar-and-claims")
	payload := raw(map[string]any{"intent_ref": h.pay.refOf(b.ID), "status": payment.IntentHeld,
		"amount_minor": b.TotalMinor, "paid_minor": b.TotalMinor, "updated_at": time.Now()})
	e := envelope(t, platform.PaymentService, "payment.intent.updated.v1", payload)
	receipts := func() int {
		return h.count("SELECT count(*) FROM processed_events WHERE consumer = $1", usecases.ConsumerPayment)
	}
	for _, origin := range []platform.Service{platform.BusinessOperationsService, platform.PropertyOperationsService} {
		other := e
		other.Producer = string(origin)
		if err := h.app.Service.ApplyPaymentEvent(t.Context(), other); !events.IsPermanent(err) || receipts() != 0 {
			t.Fatalf("unexpected authority for %s: %v", origin, err)
		}
	}
	for range 2 {
		if err := h.app.Service.ApplyPaymentEvent(t.Context(), e); err != nil {
			t.Fatal(err)
		}
	}
	if got := h.booking(o, b.ID); got.Status != "CONFIRMED" || got.PaidMinor != b.TotalMinor || receipts() != 1 {
		t.Fatal("expected one confirmation and one Payment receipt")
	}
}
