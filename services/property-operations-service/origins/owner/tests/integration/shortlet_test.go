package integration

import (
	"context"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/integrations/calendarsync"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	"sync"
	"time"
)

type fakeCalendar struct {
	mu    sync.Mutex
	busy  []calendarsync.BusyRange
	calls int
}

func (f *fakeCalendar) Fetch(context.Context, string) ([]calendarsync.BusyRange, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	return append([]calendarsync.BusyRange(nil), f.busy...), nil
}

var shortletPricing = map[string]any{"currency": "NGN", "base_amount_minor": 5000000, "base_period": "NIGHT", "payment_cycle": "PER_STAY"}

func (h *harness) relogin(o *owner) {
	h.t.Helper()
	_, ar := h.login(o, o.device)
	o.apply(ar)
}

func shortletSettings(collection string, instant, verify bool) map[string]any {
	return map[string]any{"max_guests": 4, "min_nights": 1, "max_nights": 30, "check_in_time": "14:00", "check_out_time": "11:00",
		"instant_book": instant, "guest_verification_required": verify, "payment_collection": collection, "cancellation_policy": "MODERATE",
		"turnover_buffer_days": 1, "add_ons": []map[string]any{{"code": "airport_pickup", "label": "Airport pickup", "amount_minor": 1500000, "per": "STAY"}}}
}

func dayN(t time.Time, n int) string {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, n).Format(time.DateOnly)
}

func bookingBody(l usecases.ListingView, in, out string, guest string) map[string]any {
	return map[string]any{"listing_id": l.ID, "check_in": in, "check_out": out, "guests": 2,
		"guest_list": []map[string]any{{"display_name": guest, "primary": true}, {"display_name": "Companion"}}}
}

func (h *harness) booking(o *owner, id ids.ID) usecases.BookingView {
	h.t.Helper()
	r := h.get(o, "/shortlet/bookings/"+id.String())
	h.expect(r, 200, "")
	var b usecases.BookingView
	r.data(h.t, &b)
	return b
}

func (h *harness) requestBooking(c *serviceauth.Delegation, body map[string]any) usecases.BookingView {
	h.t.Helper()
	r := h.asCustomer(c, "POST", "/customer-shortlet-bookings", body)
	h.expect(r, 201, "")
	var b usecases.BookingView
	r.data(h.t, &b)
	return b
}
