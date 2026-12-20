package e2e

import (
	"bytes"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// The customer commands are signed Marketplace fixture calls. The Owner
// approves the viewing and receives the same inquiry on the later application.
func (p *platformEnv) rentalViewing(tok string, property, listing ids.ID, customer serviceauth.Delegation) string {
	t := p.t
	t.Helper()
	other := serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: ids.New()}
	intake := map[string]any{"listing_id": listing, "customer_display_name": "Test Tenant", "external_ref": ids.New().String(), "occupants": 1}
	create := func() map[string]any {
		return p.checked(p.actor(platform.MarketplaceService, customer, "POST", "/inquiries", intake), 201)
	}
	inquiry := create()
	id := idOf(inquiry)
	if inquiry["property_id"] != property.String() || inquiry["customer_ref_id"] != customer.ActorID.String() || idOf(create()) != id {
		t.Fatal("signed inquiry reference did not match the property and customer on retry")
	}
	mustStatus(t, p.actor(platform.MarketplaceService, other, "POST", "/inquiries", intake), 409)
	lead := "/inquiries/" + id
	qualified := p.ownerCommand(tok, lead+"/qualify", map[string]any{"outcome": "QUALIFIED", "budget_within_range": true, "term_months": 12})
	if qualified["status"] != "QUALIFIED" || qualified["acknowledged_at"] == nil {
		t.Fatal("lead was not acknowledged and qualified")
	}
	start := time.Now().UTC().Add(48 * time.Hour).Truncate(time.Hour)
	slot := p.checked(p.asUser(tok, "POST", "/api/v1/owner/viewing-slots", map[string]any{
		"listing_id": listing, "starts_at": start, "ends_at": start.Add(time.Hour), "mode": "PHYSICAL", "capacity": 1,
	}, ids.New().String()), 201)
	request := map[string]any{"listing_id": listing, "inquiry_id": id, "customer_display_name": "Test Tenant", "mode": "PHYSICAL", "slot_id": idOf(slot)}
	viewing := p.checked(p.actor(platform.MarketplaceService, customer, "POST", "/viewings", request), 201)
	path := "/viewings/" + idOf(viewing)
	approved := p.ownerCommand(tok, path+"/approve", nil)
	mustStatus(t, p.actor(platform.MarketplaceService, other, "GET", path+"/access", nil), 404)
	access := p.checked(p.actor(platform.MarketplaceService, customer, "GET", path+"/access", nil), 200)
	code, _ := access["access_code"].(string)
	if approved["status"] != "CONFIRMED" || len(code) != 6 || code != approved["access_code"] {
		t.Fatal("confirmed viewing did not yield matching access for its customer")
	}
	p.ownerCommand(tok, path+"/check-in", map[string]any{"access_code": code})
	completed := p.ownerCommand(tok, path+"/outcome", map[string]any{"outcome": "COMPLETED", "rating": 5})
	attendance, _ := completed["attendance"].([]any)
	if completed["status"] != "COMPLETED" || completed["inquiry_id"] != id || completed["access_code_issued"] != false || len(attendance) != 2 {
		t.Fatal("completed viewing lost the inquiry or attendance, or retained admission")
	}
	return id
}

// Record a tenancy-linked reading and its correction. Allocation here is a
// utility statement, with no Payment receipt or collection asserted.
func (p *platformEnv) rentalUtilityHistory(tok string, property ids.ID, tenancy string, customer serviceauth.Delegation) func() {
	t := p.t
	t.Helper()
	root := "/api/v1/owner/properties/" + property.String()
	post := func(suffix string, body map[string]any) map[string]any {
		return p.checked(p.asUser(tok, "POST", root+suffix, body, ids.New().String()), 201)
	}
	utility := post("/utilities", map[string]any{
		"utility_type": "ELECTRICITY", "provider_name": "Test electric", "account_ref_last4": "3456",
		"meter_number": "MTR-1", "meter_type": "POSTPAID", "responsibility": "SHARED",
	})
	id := idOf(utility)
	if utility["property_id"] != property.String() {
		t.Fatal("utility does not belong to the rented property")
	}
	owner := map[string]any{"utility_account_id": id, "tenancy_id": tenancy, "reading_type": "MOVE_IN", "value": 1200.5, "unit": "KWH"}
	mustStatus(t, p.asUser(tok, "POST", root+"/meter-readings", owner, ids.New().String()), 422)
	image := append([]byte{0xff, 0xd8, 0xff, 0xe0}, bytes.Repeat([]byte("meter "+id), 100)...)
	photo := p.upload(t, tok, "IMAGE", "image/jpeg", "", image)
	owner["media_id"] = photo
	moveIn := post("/meter-readings", owner)
	meterPath := "/tenancies/" + tenancy + "/customer-meter-readings"
	periodic := map[string]any{"utility_account_id": id, "reading_type": "PERIODIC", "value": 1220.5, "unit": "KWH"}
	record := func(actor serviceauth.Delegation) response {
		return p.actor(platform.MarketplaceService, actor, "POST", meterPath, periodic)
	}
	mustStatus(t, record(serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: ids.New()}), 404)
	tenant := p.checked(record(customer), 201)
	correction := post("/meter-readings", map[string]any{
		"utility_account_id": id, "tenancy_id": tenancy, "reading_type": "CORRECTION", "value": 1221.5, "unit": "KWH", "corrects_id": idOf(tenant),
	})

	setShare := func(occupied int) {
		p.ownerCommand(tok, "/utilities/"+id+"/allocation-rule", map[string]any{
			"method": "PERCENTAGE", "shares": []map[string]any{{"party": "TENANT", "value": occupied}, {"party": "OWNER", "value": 10000 - occupied}},
		})
	}
	setShare(6000)
	end := time.Now().UTC()
	bill := post("/utility-bills", map[string]any{
		"utility_account_id": id, "period_start": end.AddDate(0, 0, -29).Format(time.DateOnly), "period_end": end.Format(time.DateOnly),
		"amount_minor": 1000000, "currency": "NGN",
	})
	billID := idOf(bill)
	act := func(body map[string]any) {
		bill = p.checked(p.ifMatch(tok, "POST", "/api/v1/owner/utility-bills/"+billID+"/action", versionOf(bill), body), 200)
	}
	act(map[string]any{"action": "ALLOCATE"})
	act(map[string]any{"action": "DISPUTE", "reason": "Incorrect consumption share"})
	setShare(4000)
	act(map[string]any{"action": "RESOLVE"})

	return func() {
		mustStatus(t, record(customer), 409)
		list := func(suffix string) []map[string]any {
			r := p.asUser(tok, "GET", root+suffix+"?utility_account_id="+id, nil, "")
			return dataOf[[]map[string]any](t, mustStatus(t, r, 200))
		}
		readings := map[string]map[string]any{}
		for _, reading := range list("/meter-readings") {
			if reading["tenancy_id"] != tenancy || reading["utility_account_id"] != id {
				t.Fatal("meter history escaped its tenancy or account")
			}
			readings[idOf(reading)] = reading
		}
		first, original, adjusted := readings[idOf(moveIn)], readings[idOf(tenant)], readings[idOf(correction)]
		if len(readings) != 3 || first["media_id"] != photo.String() || first["recorded_by_party"] != "OWNER" ||
			original["recorded_by_party"] != "TENANT" || original["value"] != 1220.5 || adjusted["corrects_id"] != idOf(tenant) || adjusted["value"] != 1221.5 {
			t.Fatal("meter proof, tenant reading or correction history was lost")
		}
		bills := list("/utility-bills")
		if len(bills) != 1 || idOf(bills[0]) != billID || bills[0]["status"] != "RESOLVED" || bills[0]["allocation_rule_version"] != 2.0 || bills[0]["utility_account_id"] != id {
			t.Fatal("resolved utility bill did not survive the restart")
		}
		for field, amount := range map[string]float64{"original_allocation": 600000, "allocation": 400000} {
			parts, _ := bills[0][field].([]any)
			shares := map[string]any{}
			for _, part := range parts {
				item := part.(map[string]any)
				shares[item["party"].(string)] = item["amount_minor"]
			}
			if len(parts) != 2 || shares["TENANT"] != amount || shares["OWNER"] != 1000000-amount {
				t.Fatalf("allocation history mismatch in %s", field)
			}
		}
	}
}
