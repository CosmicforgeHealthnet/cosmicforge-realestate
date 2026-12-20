package integration

import (
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

func TestShortletExpectedPriceBeforeReservation(t *testing.T) {
	h := newHarness(t)
	o, l := h.shortletListing("42 Expected Price Road")
	path := "/listings/" + l.ID.String() + "/shortlet"
	h.expect(h.write(o, "PUT", path+"/settings", 0, shortletSettings("OFF_PLATFORM", false, false)), 200, "")
	now := h.clock.now()
	in, out := dayN(now, 10), dayN(now, 13)
	guest := customer()
	const bookings = "/customer-shortlet-bookings"
	request := bookingBody(l, in, out, "Guest")
	request["external_ref"] = key()
	version := l.Pricing.PricingVersionID
	const total = 18000000
	terms := func() map[string]any {
		return map[string]any{"pricing_version_id": version, "currency": "NGN", "total_minor": total}
	}
	// A date override changes the total without changing the base schedule's
	// pricing version. Comparing the nominal nightly price is insufficient.
	override := dayN(now, 11)
	h.expect(h.do(call{method: "PUT", path: api + path + "/rates", token: o.access, key: key(), body: map[string]any{
		"rates": []map[string]any{{"start_date": override, "end_date": override, "nightly_rate_minor": 8000000, "label": "Festival"}},
	}}), 200, "")
	unchanged := func() [5]int {
		return [5]int{
			h.count("SELECT count(*) FROM shortlet_bookings"),
			h.count("SELECT count(*) FROM shortlet_guests"),
			h.count("SELECT count(*) FROM availability_calendar"),
			h.count("SELECT count(*) FROM audit_events WHERE action='shortlet.booking.request'"),
			h.count("SELECT count(*) FROM outbox_events"),
		}
	}
	before := unchanged()
	for _, field := range []string{"pricing_version_id", "currency", "total_minor"} {
		price := terms()
		delete(price, field)
		request["expected_price"] = price
		h.expect(h.asCustomer(guest, "POST", bookings, request), 400, "INVALID_REQUEST")
		if unchanged() != before {
			t.Fatalf("incomplete %s reserved inventory", field)
		}
	}
	for field, wrong := range map[string]any{"pricing_version_id": ids.New(), "currency": "USD", "total_minor": 15000000} {
		price := terms()
		price[field] = wrong
		request["expected_price"] = price
		h.expect(h.asCustomer(guest, "POST", bookings, request), 409, "STAY_PRICE_CHANGED")
		if unchanged() != before {
			t.Fatalf("mismatched %s reserved inventory", field)
		}
	}
	for _, day := range h.calendarDays(o, l, in, out) {
		if day.Status != "AVAILABLE" || day.RefID != nil {
			t.Fatal("price rejection retained a date or turnover block")
		}
	}
	request["expected_price"] = terms()
	accepted := h.requestBooking(guest, request)
	if accepted.PricingVersionID != version || accepted.TotalMinor != total || accepted.Currency != "NGN" || accepted.Status != "PENDING_APPROVAL" {
		t.Fatal("accepted price differs from the computed stay")
	}
	after := unchanged()
	if after[0] != before[0]+1 || after[1] != before[1]+2 || after[3] != before[3]+1 || after[4] <= before[4] {
		t.Fatalf("unexpected effects after booking: %v vs %v", after, before)
	}
	if h.requestBooking(guest, request).ID != accepted.ID || unchanged() != after {
		t.Fatal("external reference replay duplicated the booking")
	}
	request["expected_price"].(map[string]any)["total_minor"] = total + 1
	h.expect(h.asCustomer(guest, "POST", bookings, request), 409, "STAY_PRICE_CHANGED")
	if unchanged() != after {
		t.Fatal("different terms changed an accepted reservation")
	}

	// Existing callers omit the whole object. They still receive Owner's
	// own computed terms and unchanged status.
	legacy := h.requestBooking(guest, bookingBody(l, dayN(now, 20), dayN(now, 22), "Guest"))
	if legacy.PricingVersionID != version || legacy.TotalMinor != 10000000 || legacy.Currency != "NGN" || legacy.Status != "PENDING_APPROVAL" {
		t.Fatal("original booking contract changed")
	}
}
