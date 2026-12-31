package integration

import (
	"context"
	"encoding/json"
	"maps"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/marketplace-service/internal/customer"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/marketplace-service/internal/market"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/marketplace-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// marketKit is Marketplace with contract doubles of Property Operations and
// Notifications. The origin answers with whatever the test put there.
type marketKit struct {
	*domaintest.Kit
	t       *testing.T
	origin  *domaintest.FakeBusiness
	checks  *domaintest.FakeBusiness
	verdict func(domaintest.Call) (int, any)
	notices *domaintest.FakeBusiness
	pay     func(domaintest.Call) (int, any)
	experts *domaintest.FakeBusiness
	service *market.Service
	reply   func(domaintest.Call) (int, any)
	at      time.Time
}

func newMarket(t *testing.T) *marketKit {
	t.Helper()
	m := &marketKit{t: t, at: time.Now().UTC().Add(-time.Hour)}
	var deps customer.Deps
	m.Kit = domaintest.New(t, platform.MarketplaceService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App { return customer.NewWith(rt, deps) }, func(k *domaintest.Kit) {
		client := func(peer platform.Service, url string) *httpx.Client {
			c, err := httpx.NewClient(httpx.ClientConfig{BaseURL: url, Audience: string(peer), Tokens: k.RT.Cfg.Identity.Signer, MaxAttempts: 1})
			if err != nil {
				t.Fatal(err)
			}
			return c
		}
		var origin, notices, checks string
		m.checks, checks = k.NewRecorder(platform.VerificationService, func(c domaintest.Call) (int, any) {
			if m.verdict == nil {
				return 503, nil
			}
			return m.verdict(c)
		})
		m.origin, origin = k.NewRecorder(platform.PropertyOperationsService, func(c domaintest.Call) (int, any) {
			if m.reply == nil {
				return 503, nil
			}
			return m.reply(c)
		})
		m.notices, notices = k.NewRecorder(platform.NotificationService, func(c domaintest.Call) (int, any) { return 503, nil })
		deps.Properties, deps.Notifications = client(platform.PropertyOperationsService, origin), client(platform.NotificationService, notices)
		deps.Verification = client(platform.VerificationService, checks)
		_, money := k.NewRecorder(platform.PaymentService, func(c domaintest.Call) (int, any) {
			if m.pay == nil {
				return 503, nil
			}
			return m.pay(c)
		})
		var experts string
		m.experts, experts = k.NewRecorder(platform.ProfessionalServicesService, func(domaintest.Call) (int, any) { return 200, map[string]any{} })
		deps.Professionals = client(platform.ProfessionalServicesService, experts)
		deps.Payment, deps.LegalEntity = client(platform.PaymentService, money), "cosmicforge-ng"
		deps.Partners = map[string]market.Partner{}
		m.service = &market.Service{Partners: deps.Partners, RT: k.RT, Properties: deps.Properties, Notifications: deps.Notifications, Verification: deps.Verification}
	})
	return m
}

func (m *marketKit) tick() time.Time { m.at = m.at.Add(time.Second); return m.at }

func (m *marketKit) get(account ids.ID, path string, status int) domaintest.Response {
	m.t.Helper()
	r := m.Actor(account, "GET", path, "", nil)
	if r.Status != status {
		m.t.Fatalf("GET %s returned %d, want %d: %s", path, r.Status, status, r.Raw)
	}
	return r
}

func (m *marketKit) do(account ids.ID, method, path string, body any, status int) domaintest.Response {
	m.t.Helper()
	r := m.Actor(account, method, path, ids.New().String(), body)
	if r.Status != status {
		m.t.Fatalf("%s %s returned %d, want %d: %s", method, path, r.Status, status, r.Raw)
	}
	return r
}

// home is an owner's statement of a home to rent.
func home(listing ids.ID, version int, rent int64) map[string]any {
	return map[string]any{"listing_id": listing, "property_id": ids.New(), "version_no": version, "transaction_type": "RENT_LONG_TERM", "category": "RESIDENTIAL", "property_type": "APARTMENT", "title": "Bright flat near the lake",
		"description": "Three quiet rooms with a balcony.", "bedrooms": 3, "bathrooms": 2, "floor_area_sqm": 100, "city": "Ibadan", "state_region": "Oyo", "country_code": "NG", "area_label": "Bodija", "latitude": nil, "longitude": nil,
		"details":  map[string]any{"furnishing": "FURNISHED", "min_term_months": 12, "pets_allowed": true, "parking_spaces": 2},
		"features": []any{map[string]any{"key": "borehole", "category": "UTILITY", "value": nil}, map[string]any{"key": "inverter", "category": "UTILITY", "value": "5kVA"}}, "media": []any{map[string]any{"media_id": ids.New(), "position": 0, "is_cover": true, "media_status": "READY"}},
		"pricing": map[string]any{"pricing_version_id": ids.New(), "currency": "NGN", "base_amount_minor": rent, "base_period": "YEAR", "payment_cycle": "ANNUAL", "negotiable": true, "active": true},
		"all_in_cost": map[string]any{"currency": "NGN", "upfront_total_minor": rent + 50_000_000, "refundable_total_minor": 20_000_000, "recurring_per_cycle_minor": rent + 15_000_000, "assumptions": []string{"One year, paid yearly."},
			"lines": []any{map[string]any{"code": "BASE", "label": "Rent", "amount_minor": rent, "timing": "RECURRING"}, map[string]any{"code": "DEPOSIT", "label": "Deposit", "amount_minor": 20_000_000, "refundable": true, "timing": "UPFRONT"},
				map[string]any{"code": "SERVICE_CHARGE", "label": "Service charge", "amount_minor": 15_000_000, "timing": "RECURRING"}, map[string]any{"code": "LEGAL", "label": "Legal fee", "amount_minor": 10_000_000, "timing": "UPFRONT"}, map[string]any{"code": "OTHER", "label": "Caution", "amount_minor": 5_000_000, "timing": "UPFRONT"}}},
		"availability": map[string]any{"status": "AVAILABLE", "available_from": "2027-02-01", "last_confirmed_at": time.Now().UTC()}, "authority_verified": true, "verification_level": "VERIFIED"}
}

func (m *marketKit) ownerSays(status string, snapshot map[string]any) {
	m.t.Helper()
	at := m.tick()
	id, version := snapshot["listing_id"].(ids.ID), snapshot["version_no"].(int)
	typ := map[string]string{"PUBLISHED": "listing.published.v1", "PAUSED": "listing.paused.v1", "WITHDRAWN": "listing.withdrawn.v1"}[status]
	p := map[string]any{"schema_version": 1, "listing_id": id, "property_id": snapshot["property_id"], "status": status, "version_no": version, "occurred_at": at}
	if status == "PUBLISHED" {
		p["snapshot"] = snapshot
	}
	if err := m.Deliver(customer.OwnerConsumer, customer.OwnerHandler(m.RT), domaintest.Envelope(m.t, platform.IndividualOwnerService, typ, "listing", id, p)); err != nil {
		m.t.Fatal(err)
	}
}

// offer is a company's statement of a place it offers.
func offer(kind, title string, attributes map[string]any) map[string]any {
	a := map[string]any{"description": "A place offered by a company with every charge stated.", "property_type": "OFFICE", "city": "Ibadan", "state_region": "Oyo", "country_code": "NG", "organisation_name": "Harbour Estates", "authority_verified": true,
		"authority_verified_at": time.Now().UTC().Add(-time.Hour), "authority_expires_at": time.Now().UTC().Add(24 * time.Hour), "published_at": time.Now().UTC(), "media": []any{ids.New()}, "terms": map[string]any{"frequency": "ANNUAL", "deposit_minor": 10_000_000}}
	maps.Copy(a, attributes)
	return map[string]any{"domain": "market_offer", "kind": kind, "scope_id": ids.New(), "subject_id": ids.New(), "title": title, "amount_minor": 120_000_000, "currency": "NGN", "attributes": a}
}

func (m *marketKit) companySays(org, id ids.ID, version int64, state string, snapshot map[string]any) {
	m.t.Helper()
	payload := map[string]any{"organisation_id": org, "target_id": id, "operation": "PUBLISH", "state": state, "version": version, "snapshot": snapshot}
	e := domaintest.Envelope(m.t, platform.BusinessOperationsService, "market.offer.updated.v1", "market_offer", id, payload)
	e.OccurredAt = m.tick()
	err := m.Deliver(market.CompanyConsumer, func(ctx context.Context, tx pgx.Tx, e events.Envelope) error {
		var b domainkit.BusinessEvent
		if err := e.DecodePayload(&b); err != nil {
			return err
		}
		return market.OnCompanyOffer(ctx, tx, e, b)
	}, e)
	if err != nil {
		m.t.Fatal(err)
	}
}

func titles(r domaintest.Response) []string {
	out := []string{}
	for _, x := range r.Items() {
		out = append(out, x.(map[string]any)["title"].(string))
	}
	return out
}

func TestMarketDiscoveryFindsOwnersAndCompanies(t *testing.T) {
	m := newMarket(t)
	none := ids.Nil
	flat := ids.New()
	m.ownerSays("PUBLISHED", home(flat, 1, 200_000_000))
	org, office, land := ids.New(), ids.New(), ids.New()
	m.companySays(org, office, 3, "PUBLISHED", offer("COMMERCIAL_LEASE", "Open office on the ring road", map[string]any{"floor_area_sqm": 300, "latitude": 7.40, "longitude": 3.90, "terms": map[string]any{"frequency": "MONTHLY", "deposit_minor": 5_000_000, "service_charge_minor": 1_000_000, "permitted_use": []string{"Offices", "Training"}, "undisclosed_charges": []string{"Diesel"}, "escalation_bps": 500}}))
	m.companySays(org, land, 2, "PUBLISHED", offer("LAND_SALE", "Farmland by the river", map[string]any{"land_area_sqm": 10_000, "property_type": "AGRICULTURAL_LAND", "city": "Oyo", "latitude": 7.85, "longitude": 3.93, "terms": map[string]any{"frequency": "ONE_TIME"}}))

	all := m.get(none, "/properties/search?facets=true", 200)
	if len(all.Items()) != 3 {
		t.Fatalf("found %v", titles(all))
	}
	facets := all.Data()["facets"].(map[string]any)
	if len(facets["journey"].([]any)) != 3 || len(facets["features"].([]any)) != 2 {
		t.Fatalf("facets %v", facets)
	}
	for query, want := range map[string][]string{
		"journey=RENT": {"Bright flat near the lake"}, "journey=RENT&bedrooms_min=3&features=borehole,inverter&pets=true&furnishing=FURNISHED": {"Bright flat near the lake"}, "journey=RENT&bedrooms_min=4": {}, "q=river%20farm": {"Farmland by the river"},
		"q=harb": {"Farmland by the river", "Open office on the ring road"}, "journey=COMMERCIAL&permitted_use=training": {"Open office on the ring road"}, "charges_known=true": {"Bright flat near the lake", "Farmland by the river"}, "currency=NGN&total_max=250000000&journey=RENT": {"Bright flat near the lake"},
		"currency=NGN&total_max=249999999&journey=RENT": {}, "bounds=3.8,7.3,4.0,7.5": {"Open office on the ring road"}, "near=7.41,3.91&radius_km=5": {"Open office on the ring road"}, "near=7.41,3.91&radius_km=80&sort=distance": {"Farmland by the river", "Open office on the ring road"},
		"journey=LAND&land_area_min=9000&currency=NGN&price_per_sqm_max=12000": {"Farmland by the river"}, "journey=RENT&currency=NGN&deposit_max=1000": {}, "journey=RENT&currency=NGN&service_charge_max=15000000": {"Bright flat near the lake"}, "available_by=2027-01-01&journey=RENT": {}, "q=%27%3B--": {"x"},
	} {
		r := m.get(none, "/properties/search?"+query, 200)
		got := titles(r)
		slices.Sort(got)
		if query == "q=%27%3B--" {
			if len(got) != 0 && len(got) != 3 {
				t.Fatalf("punctuation found %v", got)
			}
			continue
		}
		if !slices.Equal(got, want) {
			t.Fatalf("%s found %v, want %v", query, got, want)
		}
	}
	for query, code := range map[string]string{"journey=HOTELS_AND_RESORTS&land_area_min=1": "FILTER_NOT_APPLICABLE", "colour=red": "FILTER_NOT_SUPPORTED", "price_max=5": "INVALID", "sort=price": "INVALID", "sort=distance": "INVALID", "bounds=1,2": "INVALID", "journey=CASTLE": "INVALID"} {
		if r := m.get(none, "/properties/search?"+query, 400); !strings.Contains(string(r.Raw), code) {
			t.Fatalf("%s: %s", query, r.Raw)
		}
	}
	small := m.get(none, "/properties/search?journey=RENT&view=compact", 200).Items()[0].(map[string]any)
	if small["title"] != "Bright flat near the lake" || small["features"] != nil {
		t.Fatalf("a compact answer carries %v", small)
	}
	// Pages neither repeat nor lose a place, in every order.
	for _, order := range []string{"newest", "price&currency=NGN", "price_desc&currency=NGN", "total&currency=NGN", "relevance", "verification", "confirmed", "rating", "price_per_sqm&currency=NGN", "distance&near=7.4,3.9&radius_km=100"} {
		seen, after := []string{}, ""
		for range 5 {
			r := m.get(none, "/properties/search?limit=1&sort="+order+"&cursor="+url.QueryEscape(after), 200)
			seen = append(seen, titles(r)...)
			if after = r.Data()["next_cursor"].(string); after == "" {
				break
			}
		}
		want := 3
		if strings.HasPrefix(order, "distance") {
			want = 2
		}
		slices.Sort(seen)
		if len(slices.Compact(seen)) != want || len(seen) != want {
			t.Fatalf("%s paged %v", order, seen)
		}
	}
	id := m.get(none, "/properties/search?journey=RENT", 200).Items()[0].(map[string]any)["id"].(string)

	// Without the origin the page says that it could not check.
	page := m.get(none, "/properties/"+id, 200).Data()
	if page["freshness"].(map[string]any)["checked_with_source"] != false || !strings.Contains(string(mustJSON(page["trust"])), "not a confirmation by a land registry") {
		t.Fatalf("page %v", page)
	}
	cost := m.get(none, "/properties/"+id+"/cost", 200).Data()["cost"].(map[string]any)
	if cost["monthly_equivalent_minor"] != 16_666_667.0 || cost["due_before_start_minor"] != 250_000_000.0 || cost["refundable_minor"] != 20_000_000.0 || len(cost["lines"].([]any)) != 5 {
		t.Fatalf("cost %v", cost)
	}

	// The origin withdraws the listing: the page and the search follow.
	m.reply = func(c domaintest.Call) (int, any) {
		if c.Path != "/internal/v1/property-operations/personal/listings/"+flat.String() || !c.Actor.IsZero() {
			t.Errorf("unexpected origin call %+v", c)
		}
		return 404, nil
	}
	m.get(none, "/properties/"+id, 404)
	if n := len(m.get(none, "/properties/search?journey=RENT", 200).Items()); n != 0 {
		t.Fatalf("a withdrawn place is still found %d times", n)
	}
	// A company whose proof ends disappears without any event.
	if _, err := m.RT.Pool.Exec(t.Context(), `UPDATE market_properties SET verified_until=now()-interval '1 second' WHERE listing_id=$1`, office); err != nil {
		t.Fatal(err)
	}
	if got := titles(m.get(none, "/properties/search", 200)); !slices.Equal(got, []string{"Farmland by the river"}) {
		t.Fatalf("found %v", got)
	}
	// An older statement never brings it back.
	m.companySays(org, land, 3, "PAUSED", offer("LAND_SALE", "Farmland by the river", nil))
	m.companySays(org, land, 2, "PUBLISHED", offer("LAND_SALE", "Farmland by the river", nil))
	if n := len(m.get(none, "/properties/search", 200).Items()); n != 0 {
		t.Fatal("an older statement brought a paused place back")
	}
}

func mustJSON(v any) []byte { b, _ := json.Marshal(v); return b }

func TestMarketSavedSearchAlertsAndComparisons(t *testing.T) {
	m := newMarket(t)
	ada, ben := m.Account("ada.search@example.test"), m.Account("ben.search@example.test")
	flat := ids.New()
	first := home(flat, 1, 200_000_000)
	m.ownerSays("PUBLISHED", first)
	id := m.get(ada, "/properties/search", 200).Items()[0].(map[string]any)["id"].(string)
	m.do(ada, "PUT", "/saved-properties/"+id, map[string]any{"note": "Ask about parking"}, 200)
	search := m.do(ada, "POST", "/saved-searches", map[string]any{"name": "Ibadan rent", "filters": map[string]string{"journey": "RENT", "city": "ibadan", "currency": "NGN", "price_max": "190000000"}, "alerts": []string{"NEW", "PRICE_DROP"}}, 201).Data()
	m.do(ada, "POST", "/saved-searches", map[string]any{"name": "Bad", "filters": map[string]string{"journey": "LAND", "bedrooms_min": "2"}}, 400)
	sweep := func() {
		t.Helper()
		for range 2 {
			if err := m.service.SweepAlerts(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
	}
	sweep()
	if m.get(ada, "/alerts", 200).Data()["unread"] != 0.0 {
		t.Fatal("an old change raised an alert")
	}
	// The price falls: one alert although the place and the search both match.
	second := maps.Clone(first)
	second["version_no"], second["pricing"] = 2, map[string]any{"pricing_version_id": ids.New(), "currency": "NGN", "base_amount_minor": 180_000_000, "base_period": "YEAR", "payment_cycle": "ANNUAL"}
	m.ownerSays("PUBLISHED", second)
	m.ownerSays("PUBLISHED", second)
	sweep()
	alerts := m.get(ada, "/alerts", 200)
	if len(alerts.Items()) != 1 || alerts.Items()[0].(map[string]any)["kind"] != "PRICE_DROP" || !strings.Contains(string(alerts.Raw), `"price_before_minor":200000000`) {
		t.Fatalf("alerts %s", alerts.Raw)
	}
	if len(m.get(ben, "/alerts", 200).Items()) != 0 {
		t.Fatal("another customer got the alert")
	}
	m.do(ada, "PATCH", "/saved-searches/"+search["id"].(string), map[string]any{"name": "Ibadan rent", "filters": search["filters"], "alerts": []string{}, "version": 1}, 200)
	m.do(ada, "PATCH", "/saved-searches/"+search["id"].(string), map[string]any{"name": "Again", "filters": search["filters"], "version": 1}, 409)
	m.do(ben, "PATCH", "/saved-searches/"+search["id"].(string), map[string]any{"name": "Mine", "filters": search["filters"], "version": 2}, 404)
	m.do(ada, "DELETE", "/saved-properties/"+id, nil, 200)
	other := home(ids.New(), 1, 100_000_000)
	m.ownerSays("PUBLISHED", other)
	third := maps.Clone(second)
	third["version_no"], third["pricing"] = 3, map[string]any{"pricing_version_id": ids.New(), "currency": "NGN", "base_amount_minor": 150_000_000, "base_period": "YEAR", "payment_cycle": "ANNUAL"}
	m.ownerSays("PUBLISHED", third)
	sweep()
	if n := len(m.get(ada, "/alerts", 200).Items()); n != 1 {
		t.Fatalf("unsubscribed customer has %d alerts", n)
	}
	m.do(ada, "POST", "/alerts/read", map[string]any{"all": true}, 200)
	if m.get(ada, "/alerts?unread=true", 200).Data()["unread"] != 0.0 {
		t.Fatal("alerts stay unread")
	}
	if steps := m.get(ada, "/properties/"+id+"/price-history", 200).Items(); len(steps) != 3 {
		t.Fatalf("price history %v", steps)
	}

	// Compare a yearly with a monthly rent, share it and take the link back.
	org, unit := ids.New(), ids.New()
	m.companySays(org, unit, 1, "PUBLISHED", offer("RENT", "Company flat", map[string]any{"property_type": "APARTMENT", "terms": map[string]any{"frequency": "MONTHLY"}}))
	second2 := m.get(ada, "/properties/search?source=COMPANY", 200).Items()[0].(map[string]any)["id"].(string)
	c := m.do(ada, "POST", "/property-comparisons", map[string]any{"title": "Two flats", "property_ids": []string{id, second2}}, 201).Data()["id"].(string)
	view := m.get(ada, "/property-comparisons/"+c, 200)
	places := view.Data()["places"].([]any)
	a, b := places[0].(map[string]any), places[1].(map[string]any)
	if a["monthly_equivalent_minor"] != 12_500_000.0 || b["monthly_equivalent_minor"] != 120_000_000.0 || a["deposit_minor"] != 20_000_000.0 || b["deposit_minor"] != nil || !strings.Contains(string(mustJSON(b["unknown"])), "deposit not stated") {
		t.Fatalf("comparison %s", view.Raw)
	}
	link := m.do(ada, "POST", "/property-comparisons/"+c+"/shares", map[string]any{"label": "Sister", "may_comment": true}, 201).Data()
	token := link["token"].(string)
	open := func(status int) {
		t.Helper()
		if r := m.Actor(ids.Nil, "POST", "/property-comparisons/shared", "", map[string]any{"token": token}); r.Status != status {
			t.Fatalf("shared comparison returned %d: %s", r.Status, r.Raw)
		}
	}
	open(200)
	m.do(ben, "POST", "/property-comparisons/shared/notes", map[string]any{"token": token, "property_id": id, "body": "The road floods."}, 201)
	if !strings.Contains(string(m.get(ada, "/property-comparisons/"+c, 200).Raw), "The road floods.") {
		t.Fatal("the note is missing")
	}
	m.get(ben, "/property-comparisons/"+c, 404)
	m.do(ada, "DELETE", "/property-comparisons/"+c+"/shares/"+link["share"].(map[string]any)["id"].(string), nil, 200)
	open(404)

	// Recent views feed suggestions until the person says no.
	m.get(ada, "/properties/"+id, 200)
	if r := m.get(ada, "/properties/recent", 200).Data(); len(r["viewed"].([]any)) != 1 || len(r["searches"].([]any)) == 0 {
		t.Fatalf("recent %v", r)
	}
	if r := m.get(ada, "/properties/recommended", 200).Data(); r["personalised"] != true || len(r["items"].([]any)) != 2 {
		t.Fatalf("recommended %v", r)
	}
	m.do(ada, "PUT", "/property-preferences", map[string]any{"personalisation": false, "preferences": map[string]string{}, "version": 0}, 200)
	m.get(ada, "/properties/"+id, 200)
	if r := m.get(ada, "/properties/recent", 200).Data(); len(r["viewed"].([]any)) != 0 {
		t.Fatal("views are kept after the person said no")
	}

	// Pushes: Notifications is asked once per alert and followed.
	if err := m.service.SweepPushes(t.Context()); err != nil {
		t.Fatal(err)
	}
	if n := len(m.notices.Calls()); n != 1 {
		t.Fatalf("%d push requests", n)
	}
}

func TestMarketAreaFactsAreSourcedOrUnknown(t *testing.T) {
	m := newMarket(t)
	for i := range 5 {
		h := home(ids.New(), 1, int64(100+i)*1_000_000)
		h["latitude"], h["longitude"] = 7.41, 3.91
		m.ownerSays("PUBLISHED", h)
	}
	staff := ids.New()
	call := func(path string, body map[string]any) domaintest.Response {
		return m.ServiceAs(platform.AdminService, serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: staff}, "POST", "/marketplace/area-indicators"+path, ids.New().String(), body)
	}
	fact := map[string]any{"country_code": "NG", "state_region": "Oyo", "city": "Ibadan", "area_label": "Bodija", "indicator": "POWER", "value": "About 14 hours a day", "source_name": "Distribution company report", "observed_on": "2026-11-01", "coverage": "Bodija feeder", "confidence": "MEDIUM", "limitations": "Monthly average"}
	made := call("", fact)
	if made.Status != 201 {
		t.Fatalf("%d %s", made.Status, made.Raw)
	}
	delete(fact, "source_name")
	if r := call("", fact); r.Status != 400 {
		t.Fatal("a fact without a source was stored")
	}
	area := m.get(ids.Nil, "/areas/indicators?state=Oyo&city=Ibadan&area=Bodija", 200)
	facts := area.Data()["indicators"].([]any)
	known := 0
	for _, x := range facts {
		f := x.(map[string]any)
		if f["known"] == true {
			known++
			continue
		}
		if f["value"] != "UNKNOWN" || !strings.Contains(f["limitations"].(string), "does not mean") {
			t.Fatalf("fact %v", f)
		}
	}
	prices := area.Data()["market"].([]any)
	if known != 1 || len(facts) != len(market.Indicators) || len(prices) != 1 || prices[0].(map[string]any)["median_price_minor"] != 102_000_000.0 {
		t.Fatalf("area %s", area.Raw)
	}
	id := m.get(ids.Nil, "/properties/search", 200).Items()[0].(map[string]any)["id"].(string)
	far := m.get(ids.Nil, "/properties/"+id+"/area?to=6.45,3.40", 200).Data()["distances"].([]any)[0].(map[string]any)
	if km := far["straight_line_km"].(float64); km < 115 || km > 125 {
		t.Fatalf("distance %v", far)
	}
	if len(m.get(ids.Nil, "/properties/"+id+"/similar", 200).Items()) != 4 {
		t.Fatal("similar places are missing")
	}
	if r := call("/"+made.Data()["id"].(string)+"/withdraw", map[string]any{"reason": "The report was corrected"}); r.Status != 200 {
		t.Fatalf("%d %s", r.Status, r.Raw)
	}
}
