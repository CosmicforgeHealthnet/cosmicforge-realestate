package integration

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/marketplace-service/internal/market"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/marketplace-service/internal/supply"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

type hotel struct {
	m       *marketKit
	sup     *supply.Service
	conn    supply.Connection
	version int64
	from    time.Time
}

func newHotel(m *marketKit) *hotel {
	m.t.Helper()
	org := ids.New()
	h := &hotel{m: m, sup: &supply.Service{Pool: m.RT.Pool, TTL: time.Hour, Project: market.OnSupply}, from: time.Now().UTC().AddDate(0, 0, 10),
		conn: supply.Connection{ID: ids.New(), OrganisationID: org, PropertyID: ids.New(), ProviderAccountID: "cf-first-party:" + org.String(), CredentialReference: "vault:marketplace"}}
	if _, err := h.sup.Validate(m.t.Context(), org, h.conn); err != nil {
		m.t.Fatal(err)
	}
	return h
}

func (h *hotel) day(n int) string { return h.from.AddDate(0, 0, n).Format(time.DateOnly) }

// calendar opens five nights; the ones in shut are sold out.
func (h *hotel) calendar(price int64, shut ...int) []map[string]any {
	out := []map[string]any{}
	for i := range 5 {
		free := 2
		for _, x := range shut {
			if x == i {
				free = 0
			}
		}
		out = append(out, map[string]any{"day": h.day(i), "available": free, "amount_minor": price, "currency": "NGN", "minimum_nights": 1, "maximum_nights": 30})
	}
	return out
}

func (h *hotel) send(kind string, body map[string]any) {
	h.m.t.Helper()
	h.version++
	body["organisation_id"], body["property_id"], body["canonical_version"] = h.conn.OrganisationID, h.conn.PropertyID, h.version
	raw, _ := json.Marshal(body)
	hash, _ := supply.PayloadHash(raw)
	if _, err := h.sup.Apply(h.m.t.Context(), h.conn.OrganisationID, supply.Command{ContractVersion: supply.ContractVersion, JobID: ids.New(), Connection: h.conn, Kind: kind, CanonicalVersion: h.version, IdempotencyKey: "supply-" + ids.New().String(), PayloadHash: hash, Payload: raw}); err != nil {
		h.m.t.Fatal(err)
	}
}

func (h *hotel) room(listing, product ids.ID, title, kind string, price int64) map[string]any {
	return map[string]any{"listing_id": listing, "product": map[string]any{"id": product, "max_guests": 3}, "ari": h.calendar(price), "media": []ids.ID{ids.New()},
		"offered_by": map[string]any{"organisation_name": "Harbour Hotels", "property_name": "Harbour House", "timezone": "Africa/Lagos", "authority_verified": true, "authority_verified_at": time.Now(), "authority_expires_at": time.Now().AddDate(0, 6, 0)},
		"content": map[string]any{"title": title, "description": "A quiet room with a view of the water", "amenities": []string{"WIFI", "POOL"}, "house_rules": []string{"No smoking"}, "check_in_local": "14:00", "check_out_local": "11:00",
			"place": map[string]any{"property_type": kind, "city": "Lagos", "state_region": "Lagos", "country_code": "NG", "area_label": "Victoria Island", "instant_book": true, "meal_plan": "BREAKFAST", "cancellation": "FREE", "accessibility": []string{"step free entrance"}}}}
}

// TestHotelRoomsAreFoundByTheirNights keeps two kinds of room of one hotel
// apart: each has its own price, nights and end.
func TestHotelRoomsAreFoundByTheirNights(t *testing.T) {
	m := newMarket(t)
	h := newHotel(m)
	standard, suite := ids.New(), ids.New()
	h.send("CONTENT", h.room(standard, ids.New(), "Standard room at Harbour", "HOTEL", 2_500_000))
	h.send("CONTENT", h.room(suite, ids.New(), "Harbour family suite", "SERVICED_APARTMENT", 6_000_000))
	ada := m.Account("ada@customer.test")
	find := func(query string) []any {
		t.Helper()
		return m.get(ada, "/properties/search?"+query, 200).Items()
	}
	rooms := find("journey=HOTELS_AND_RESORTS&city=lagos")
	if len(rooms) != 1 {
		t.Fatalf("%d hotel rooms", len(rooms))
	}
	card := rooms[0].(map[string]any)
	if card["price_minor"] != 2_500_000.0 || card["price_period"] != "NIGHTLY" || card["offered_by"] != "Harbour Hotels" || card["live"] != true || card["availability"] != "AVAILABLE" {
		t.Fatalf("card %v", card)
	}
	if n := len(find("journey=SHORT_LET")); n != 1 {
		t.Fatalf("%d apartments", n)
	}
	nights := func(a, b int) string { return "&check_in=" + h.day(a) + "&check_out=" + h.day(b) }
	if x := find("journey=HOTELS_AND_RESORTS&rooms=2" + nights(0, 3)); len(x) != 1 || x[0].(map[string]any)["stay_total_minor"] != 15_000_000.0 {
		t.Fatalf("three nights in two rooms %v", x)
	}
	if n := len(find("journey=HOTELS_AND_RESORTS" + nights(3, 7))); n != 0 {
		t.Fatal("nights outside the calendar were offered")
	}
	// The third night sells out; who waits for it hears when it opens.
	h.send("ARI", map[string]any{"listing_id": standard, "ari": h.calendar(2_500_000, 2)})
	if n := len(find("journey=HOTELS_AND_RESORTS" + nights(1, 4))); n != 0 {
		t.Fatal("a sold-out night was offered")
	}
	m.do(ada, "POST", "/saved-searches", map[string]any{"name": "Our weekend", "filters": map[string]string{"journey": "HOTELS_AND_RESORTS", "check_in": h.day(1), "check_out": h.day(4)}, "alerts": []string{"AVAILABLE_AGAIN"}}, 201)
	h.send("ARI", map[string]any{"listing_id": standard, "ari": h.calendar(2_500_000)})
	if err := m.service.SweepAlerts(t.Context()); err != nil {
		t.Fatal(err)
	}
	if r := m.get(ada, "/alerts", 200); !strings.Contains(string(r.Raw), "AVAILABLE_AGAIN") {
		t.Fatalf("no word of the open night: %s", r.Raw)
	}
	id := card["id"].(string)
	place := m.get(ada, "/properties/"+id, 200).Data()["property"].(map[string]any)
	if place["listing_id"] != standard.String() || place["max_guests"] != 3.0 {
		t.Fatalf("place %v", place)
	}
	// Each room is quoted by its own listing. The old link of the hotel
	// still opens one of them.
	for _, x := range []string{standard.String(), suite.String()} {
		if got := m.get(ada, "/listings/"+x, 200).Data()["listing_id"]; got != x {
			t.Fatalf("listing %v opened as %v", x, got)
		}
	}
	m.get(ada, "/listings/"+h.conn.ID.String(), 200)
	h.send("PAUSE", map[string]any{"listing_id": standard})
	if a, b := len(find("journey=HOTELS_AND_RESORTS")), len(find("journey=SHORT_LET")); a != 0 || b != 1 {
		t.Fatalf("after one pause %d rooms and %d apartments", a, b)
	}
	h.send("WITHDRAW", map[string]any{"reason": "the connection ends"})
	if n := len(find("journey=SHORT_LET")); n != 0 {
		t.Fatal("a withdrawn hotel is still offered")
	}
}

// TestGuestAsksTheHotelThroughTheirStay reads a stay and its requests, and
// shows them to nobody else.
func TestGuestAsksTheHotelThroughTheirStay(t *testing.T) {
	m := newMarket(t)
	h := newHotel(m)
	listing, product := ids.New(), ids.New()
	h.send("CONTENT", h.room(listing, product, "Standard room at Harbour", "HOTEL", 2_500_000))
	ada, eve := m.Account("ada@customer.test"), m.Account("eve@customer.test")
	stay, reservation := ids.New(), ids.New()
	if _, err := m.RT.Pool.Exec(t.Context(), `INSERT INTO checkouts(id,account_id,listing_id,connection_id,organisation_id,property_id,product_id,date_from,date_to,adults,quantity,business_quote_id,product_version,pool_version,amount_minor,currency,quote_expires_at,state,business_reservation_id,business_state)
 VALUES($1,$2,$3,$3,$4,$5,$6,$7::text::date,$8::text::date,2,1,$9,1,1,5000000,'NGN',now(),'CONFIRMED',$10,'CONFIRMED')`, stay, ada, h.conn.ID, h.conn.OrganisationID, h.conn.PropertyID, product, h.day(0), h.day(2), ids.New(), reservation); err != nil {
		t.Fatal(err)
	}
	request, down := ids.New(), false
	m.reply = func(c domaintest.Call) (int, any) {
		switch {
		case strings.HasSuffix(c.Path, "/desk/records"):
			return 200, map[string]any{"items": []any{}, "next_cursor": ""}
		case !strings.Contains(c.Path, "/business/reservations/"+reservation.String()+"/"):
			return 404, nil
		case down:
			return 503, nil
		case strings.HasSuffix(c.Path, "/guest-view"):
			return 200, map[string]any{"property_name": "Harbour House", "state": "CONFIRMED", "date_from": h.day(0), "date_to": h.day(2), "amount_minor": 5000000, "currency": "NGN", "may_ask": []string{"ARRIVAL_TIME"}, "rooms": []any{}, "stays": []any{}, "requests": []any{}}
		case strings.HasSuffix(c.Path, "/withdraw"):
			return 200, map[string]any{"id": request, "kind": "ARRIVAL_TIME", "state": "WITHDRAWN", "version": 2}
		}
		return 201, map[string]any{"id": request, "kind": "ARRIVAL_TIME", "state": "OPEN", "version": 1, "statement": "We land at nine"}
	}
	path := "/stays/" + stay.String()
	list := m.get(ada, "/stays?view=UPCOMING", 200).Items()
	if len(list) != 1 || list[0].(map[string]any)["id"] != stay.String() || list[0].(map[string]any)["title"] != "Standard room at Harbour" {
		t.Fatalf("stays %v", list)
	}
	if n := len(m.get(ada, "/stays?view=PAST", 200).Items()) + len(m.get(eve, "/stays", 200).Items()); n != 0 {
		t.Fatalf("%d stays in the wrong place", n)
	}
	m.get(eve, path, 404)
	ask := map[string]any{"kind": "ARRIVAL_TIME", "statement": "We land at nine"}
	m.do(eve, "POST", path+"/requests", ask, 404)
	m.do(ada, "POST", path+"/requests", map[string]any{"kind": "FREE_UPGRADE", "statement": "Please"}, 400)
	if r := m.get(ada, path, 200).Data(); r["current"] != true || r["hotel"].(map[string]any)["property_name"] != "Harbour House" {
		t.Fatalf("stay %v", r)
	}
	if r := m.do(ada, "POST", path+"/requests", ask, 201).Data(); r["id"] != request.String() {
		t.Fatalf("request %v", r)
	}
	calls := m.origin.Calls()
	last := calls[len(calls)-1]
	if last.Body["connection_id"] != h.conn.ID.String() || last.Body["statement"] != "We land at nine" {
		t.Fatalf("sent %v", last.Body)
	}
	m.do(ada, "POST", path+"/requests/"+request.String()+"/withdraw", map[string]any{"version": 1}, 200)

	// The hotel's answer becomes one alert without its words.
	for range 2 {
		b := domainkit.BusinessEvent{OrganisationID: h.conn.OrganisationID, TargetID: request, State: "DONE", Version: 3, Snapshot: domainkit.BusinessDetail{Kind: "ARRIVAL_TIME", SubjectID: &reservation, CounterpartyReference: string(m.RT.Cfg.Service) + ":account:" + ada.String()}}
		tx, err := m.RT.Pool.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if err = m.service.OnCompanyRecord(t.Context(), tx, events.Envelope{EventType: "stay.request.updated.v1"}, b); err != nil {
			t.Fatal(err)
		}
		if err = tx.Commit(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if r := m.get(ada, "/alerts", 200); len(r.Items()) != 1 || !strings.Contains(string(r.Raw), stay.String()) {
		t.Fatalf("alerts %s", r.Raw)
	}
	// An outage hides nothing that is known and says that it is old.
	down = true
	if r := m.get(ada, path, 200).Data(); r["current"] != false || r["hotel"] != nil || r["state"] != "CONFIRMED" {
		t.Fatalf("during the outage %v", r)
	}
	m.do(ada, "POST", path+"/requests", ask, 503)
}

// TestPrivateHostsAreFoundByTheirNights closes the nights of a booking and
// opens them when it is cancelled.
func TestPrivateHostsAreFoundByTheirNights(t *testing.T) {
	m := newMarket(t)
	listing := ids.New()
	flat := home(listing, 1, 5_000_000)
	flat["transaction_type"], flat["pricing"].(map[string]any)["base_period"] = "SHORT_LET", "NIGHT"
	flat["details"] = map[string]any{"max_guests": 4, "min_nights": 2, "check_in_time": "14:00", "check_out_time": "11:00"}
	m.ownerSays("PUBLISHED", flat)
	ada := m.Account("ada@customer.test")
	day := func(n int) string { return time.Now().UTC().AddDate(0, 0, 20+n).Format(time.DateOnly) }
	count := func(a, b int, more string) int {
		t.Helper()
		return len(m.get(ada, "/properties/search?journey=SHORT_LET&check_in="+day(a)+"&check_out="+day(b)+more, 200).Items())
	}
	if count(0, 3, "") != 1 || count(0, 1, "") != 0 || count(0, 3, "&rooms=2") != 0 {
		t.Fatal("a free home, its shortest stay or its single place was misread")
	}
	booking := ids.New()
	booked := func(status string, version int) {
		t.Helper()
		e := domaintest.Envelope(t, platform.IndividualOwnerService, "shortlet.booking.updated.v1", "shortlet_booking", booking, map[string]any{"booking_id": booking, "listing_id": listing, "customer_ref_id": ids.New(), "status": status, "check_in": day(1), "check_out": day(4), "booking_version": version})
		if err := m.Deliver(market.OwnerRecordsConsumer, market.OnOwnerRecord, e); err != nil {
			t.Fatal(err)
		}
	}
	booked("CONFIRMED", 2)
	booked("HOLD", 1) // late, and older
	if count(0, 3, "") != 0 || count(4, 7, "") != 1 {
		t.Fatal("the booking closed the wrong nights")
	}
	m.do(ada, "POST", "/saved-searches", map[string]any{"name": "Those days", "filters": map[string]string{"journey": "SHORT_LET", "check_in": day(0), "check_out": day(3)}, "alerts": []string{"AVAILABLE_AGAIN"}}, 201)
	booked("CANCELLED", 3)
	if count(0, 3, "") != 1 {
		t.Fatal("a cancelled booking keeps its nights")
	}
	if err := m.service.SweepAlerts(t.Context()); err != nil {
		t.Fatal(err)
	}
	if n := len(m.get(ada, "/alerts", 200).Items()); n != 1 {
		t.Fatalf("%d alerts for the open nights", n)
	}
}
