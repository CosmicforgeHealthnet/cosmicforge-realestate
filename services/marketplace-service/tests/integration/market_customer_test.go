package integration

import (
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/marketplace-service/internal/market"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

const (
	personal = "/internal/v1/property-operations/personal"
	company  = "/internal/v1/property-operations/business"
	desk     = "/internal/v1/property-operations/desk"
)

// deskDouble is a labelled contract double of Property Operations: it keeps
// the records of customers and answers with their real shapes. The process
// tests in tests/e2e run the same journeys against the real service.
type deskDouble struct {
	m       *marketKit
	records map[ids.ID][]map[string]any
	places  map[ids.ID]map[string]any // published owner homes
	offers  map[ids.ID]map[string]any
	down    bool
	writes  []domaintest.Call
	byKey   map[string]any
	onWrite func(domaintest.Call) (int, any)
}

func newDesk(m *marketKit) *deskDouble {
	d := &deskDouble{m: m, records: map[ids.ID][]map[string]any{}, places: map[ids.ID]map[string]any{}, offers: map[ids.ID]map[string]any{}, byKey: map[string]any{}}
	m.reply = d.answer
	return d
}

func (d *deskDouble) add(account ids.ID, x map[string]any) ids.ID {
	at := time.Now().UTC()
	r := map[string]any{"source_domain": "individual-owner", "id": ids.New(), "parent_kind": "", "parent_id": nil, "listing_id": nil, "property_id": nil, "unit_id": nil, "organisation_id": nil, "state": "OPEN", "title": "Bright flat", "starts_at": nil, "ends_at": nil, "respond_by": nil,
		"amount_minor": nil, "currency": nil, "next_actions": []string{}, "version": 1, "created_at": at, "updated_at": at}
	maps.Copy(r, x)
	d.records[account] = append(d.records[account], r)
	return r["id"].(ids.ID)
}

func (d *deskDouble) change(account, id ids.ID, x map[string]any) {
	for _, r := range d.records[account] {
		if r["id"] == id {
			maps.Copy(r, x)
			r["version"], r["updated_at"] = r["version"].(int)+1, time.Now().UTC()
		}
	}
}

func (d *deskDouble) answer(c domaintest.Call) (int, any) {
	if d.down {
		return 503, nil
	}
	last, _ := ids.Parse(c.Path[strings.LastIndex(c.Path, "/")+1:])
	switch {
	case c.Path == desk+"/records":
		return 200, map[string]any{"items": append([]map[string]any{}, d.records[c.Actor]...), "next_cursor": ""}
	case c.Method == "GET" && strings.HasPrefix(c.Path, personal+"/listings/"):
		h, ok := d.places[last]
		if !ok {
			return 404, nil
		}
		return 200, map[string]any{"listing_id": last, "status": "PUBLISHED", "published_version_no": h["version_no"], "authority_verified": true, "bookable": true, "snapshot": h}
	case c.Method == "GET" && strings.HasPrefix(c.Path, company+"/market-offers/"):
		o, ok := d.offers[last]
		if !ok {
			return 404, nil
		}
		return 200, o
	case c.Method == "GET":
		return 200, map[string]any{"id": last, "read_at_origin": true}
	}
	if x, ok := d.byKey[c.Key]; ok {
		return 201, x
	}
	d.writes = append(d.writes, c)
	status, body := d.onWrite(c)
	if status < 300 {
		d.byKey[c.Key] = body
	}
	return status, body
}

func (m *marketKit) named(email string) ids.ID {
	id := m.Account(email)
	if _, err := m.RT.Pool.Exec(m.t.Context(), `UPDATE domain_accounts SET display_name=$2 WHERE id=$1`, id, "Person "+strings.SplitN(email, "@", 2)[0]); err != nil {
		m.t.Fatal(err)
	}
	return id
}

func obj(v any) map[string]any { return v.(map[string]any) }

func TestMarketTransactionsWithAnOwner(t *testing.T) {
	m := newMarket(t)
	ada, ben := m.named("ada.deals@example.test"), m.named("ben.deals@example.test")
	d := newDesk(m)
	flat := ids.New()
	h := home(flat, 3, 200_000_000)
	m.ownerSays("PUBLISHED", h)
	d.places[flat] = h
	place := obj(m.get(ada, "/properties/search", 200).Items()[0])["id"].(string)

	// The place takes a viewing; the owner's record appears in the list.
	d.onWrite = func(c domaintest.Call) (int, any) {
		if c.Path != personal+"/viewings" || c.Actor != ada || c.Body["listing_id"] != flat.String() || c.Body["customer_display_name"] != "Person ada.deals" {
			t.Errorf("unexpected request %+v", c)
		}
		id := d.add(ada, map[string]any{"kind": "viewing", "listing_id": flat, "state": "REQUESTED", "starts_at": time.Now().Add(48 * time.Hour).UTC(), "next_actions": []string{"CANCEL"}})
		return 201, map[string]any{"id": id, "status": "REQUESTED"}
	}
	at := time.Now().Add(48 * time.Hour).UTC().Truncate(time.Second)
	m.do(ada, "POST", "/viewings", map[string]any{"property_id": place, "mode": "PHYSICAL", "starts_at": at.Add(-96 * time.Hour)}, 400)
	key := ids.New().String()
	body := map[string]any{"property_id": place, "mode": "PHYSICAL", "starts_at": at}
	first := m.Actor(ada, "POST", "/viewings", key, body)
	if first.Status != 201 || first.Data()["family"] != "VIEWING" || first.Data()["property_id"] != place {
		t.Fatalf("viewing %d %s", first.Status, first.Raw)
	}
	if again := m.Actor(ada, "POST", "/viewings", key, body); again.Status != 201 || again.Data()["id"] != first.Data()["id"] || len(d.writes) != 1 {
		t.Fatalf("a repeated request made another viewing: %s", again.Raw)
	}
	body["mode"] = "VIRTUAL_LIVE"
	if r := m.Actor(ada, "POST", "/viewings", key, body); r.Status != 409 {
		t.Fatalf("the same key took another request: %d", r.Status)
	}
	viewing := first.Data()["id"].(string)
	m.get(ben, "/transactions/"+viewing, 404)
	source := d.records[ada][0]["id"].(ids.ID)

	// The owner proposes another time: one alert, one task, a calendar entry.
	d.change(ada, source, map[string]any{"state": "RESCHEDULE_PROPOSED", "next_actions": []string{"ACCEPT_RESCHEDULE", "CANCEL"}, "respond_by": time.Now().Add(3 * time.Hour).UTC()})
	if err := m.Deliver(market.OwnerRecordsConsumer, market.OnOwnerRecord, domaintest.Envelope(t, platform.IndividualOwnerService, "viewing.updated.v1", "viewing", source, map[string]any{"viewing_id": source, "customer_ref_id": ada})); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := m.service.SweepRecords(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	alerts := m.get(ada, "/alerts", 200).Items()
	if len(alerts) != 1 || obj(alerts[0])["kind"] != "ACTION_NEEDED" {
		t.Fatalf("alerts %v", alerts)
	}
	tasks := m.get(ada, "/tasks", 200).Items()
	if len(tasks) < 1 || obj(tasks[0])["id"] != viewing || obj(tasks[0])["priority"] != 1.0 || !slices.Equal(obj(tasks[0])["actions"].([]any), []any{"ACCEPT_RESCHEDULE"}) {
		t.Fatalf("tasks %v", tasks)
	}
	if days := m.get(ada, "/calendar", 200).Items(); len(days) != 2 {
		t.Fatalf("calendar %v", days)
	}
	page := m.get(ada, "/transactions/"+viewing, 200).Data()
	record := obj(page["record"])
	if page["checked_with_source"] != true || len(page["timeline"].([]any)) != 3 || obj(page["property"])["id"] != place {
		t.Fatalf("page %v", page)
	}

	// Stale versions and impossible actions go nowhere.
	d.writes = nil
	m.do(ada, "POST", "/transactions/"+viewing+"/actions", map[string]any{"action": "ACCEPT_RESCHEDULE", "version": 1}, 409)
	m.do(ada, "POST", "/transactions/"+viewing+"/actions", map[string]any{"action": "GIVE_NOTICE", "version": record["version"]}, 409)
	m.do(ben, "POST", "/transactions/"+viewing+"/actions", map[string]any{"action": "ACCEPT_RESCHEDULE", "version": record["version"]}, 404)
	if len(d.writes) != 0 {
		t.Fatalf("a refused action reached the owner: %v", d.writes)
	}
	d.onWrite = func(c domaintest.Call) (int, any) {
		if c.Path != personal+"/viewings/"+source.String()+"/customer-response" || c.Body["action"] != "ACCEPT_RESCHEDULE" {
			t.Errorf("unexpected action %+v", c)
		}
		d.change(ada, source, map[string]any{"state": "CONFIRMED", "next_actions": []string{"CANCEL", "GET_ACCESS"}, "respond_by": nil})
		return 200, map[string]any{"id": source}
	}
	done := m.do(ada, "POST", "/transactions/"+viewing+"/actions", map[string]any{"action": "accept_reschedule", "version": record["version"]}, 200).Data()
	if obj(done["record"])["state"] != "CONFIRMED" {
		t.Fatalf("after accepting %v", done["record"])
	}

	// An outage is told. The list still answers with what is known.
	d.down = true
	if _, err := m.RT.Pool.Exec(t.Context(), `UPDATE market_record_sync SET synced_at=now()-interval '1 hour'`); err != nil {
		t.Fatal(err)
	}
	if r := m.get(ada, "/transactions", 200).Data(); r["checked_with_source"] != false || len(r["items"].([]any)) != 1 {
		t.Fatalf("during an outage %v", r)
	}
	if r := m.get(ada, "/home", 200).Data(); !slices.Contains(r["unavailable"].([]any), any("transactions_may_be_old")) || r["task_count"] == nil {
		t.Fatalf("home during an outage %v", r)
	}
	m.do(ada, "POST", "/viewings", map[string]any{"property_id": place, "mode": "PHYSICAL", "starts_at": at}, 503)
	d.down = false

	// The other side ended the access: the record is gone, its history stays.
	d.records[ada] = nil
	if r := m.get(ada, "/transactions", 200).Data(); len(r["items"].([]any)) != 0 {
		t.Fatalf("lost access still lists %v", r)
	}
	m.get(ada, "/transactions/"+viewing, 404)

	// A place that changed or left takes no request.
	m.do(ada, "POST", "/purchase-offers", map[string]any{"property_id": place, "property_version": 3, "amount_minor": 1000, "currency": "NGN", "financing": "CASH"}, 409)
	delete(d.places, flat)
	d.writes = nil
	m.do(ada, "POST", "/viewings", map[string]any{"property_id": place, "mode": "PHYSICAL", "starts_at": at}, 404)
	if len(d.writes) != 0 {
		t.Fatal("a request went out for a place that is gone")
	}
}

func TestMarketRentalApplicationIsDraftedAndSubmittedOnce(t *testing.T) {
	m := newMarket(t)
	ada, ben := m.named("ada.apply@example.test"), m.named("ben.apply@example.test")
	d := newDesk(m)
	flat := ids.New()
	h := home(flat, 1, 200_000_000)
	m.ownerSays("PUBLISHED", h)
	d.places[flat] = h
	place := obj(m.get(ada, "/properties/search", 200).Items()[0])["id"].(string)
	proof := ids.New()
	content := map[string]any{"desired_move_in": "2027-03-01", "occupants": 2, "applicants": []any{map[string]any{"role": "PRIMARY", "display_name": "Person ada", "declared_monthly_income_minor": 90_000_000, "income_currency": "NGN"}}, "evidence": []any{map[string]any{"media_id": proof, "evidence_type": "PROOF_OF_INCOME"}}}
	draft := m.do(ada, "POST", "/applications", map[string]any{"property_id": place, "content": content}, 201).Data()
	id := draft["id"].(string)
	m.do(ada, "POST", "/applications", map[string]any{"property_id": place, "content": content}, 409)
	m.get(ben, "/applications/"+id, 404)
	m.do(ben, "DELETE", "/applications/"+id, nil, 404)
	// A draft that was thrown away makes room for another.
	m.do(ada, "DELETE", "/applications/"+id, nil, 200)
	id = m.do(ada, "POST", "/applications", map[string]any{"property_id": place, "content": content}, 201).Data()["id"].(string)
	if missing := m.get(ada, "/applications/"+id, 200).Data()["missing"].([]any); !slices.Equal(missing, []any{"term_months"}) {
		t.Fatalf("missing %v", missing)
	}
	submit := map[string]any{"version": 1, "property_version": 1, "consent": true}
	m.do(ada, "POST", "/applications/"+id+"/submit", submit, 422)
	// Somebody who never accepted cannot be named with their account.
	stranger := maps.Clone(content)
	stranger["applicants"] = append(content["applicants"].([]any), map[string]any{"role": "GUARANTOR", "display_name": "Person ben", "account_id": ben})
	m.do(ada, "PATCH", "/applications/"+id, map[string]any{"version": 1, "content": stranger}, 422)
	content["term_months"] = 12
	m.do(ada, "PATCH", "/applications/"+id, map[string]any{"version": 1, "content": content}, 200)
	submit["version"] = 2
	m.do(ada, "POST", "/applications/"+id+"/submit", map[string]any{"version": 2, "property_version": 1}, 422)
	m.do(ada, "POST", "/applications/"+id+"/submit", map[string]any{"version": 2, "property_version": 9, "consent": true}, 409)

	// The evidence fails after the application was made. Submitting again
	// continues it and makes no second one.
	made, fail := ids.New(), true
	d.onWrite = func(c domaintest.Call) (int, any) {
		switch c.Path {
		case personal + "/applications":
			if c.Body["consent"] != true || c.Body["term_months"] != 12.0 || len(c.Body["participants"].([]any)) != 1 {
				t.Errorf("application %v", c.Body)
			}
			d.add(ada, map[string]any{"kind": "application", "id": made, "listing_id": flat, "state": "SUBMITTED", "next_actions": []string{"WITHDRAW", "PROVIDE_EVIDENCE"}})
			return 201, map[string]any{"id": made}
		case personal + "/applications/" + made.String() + "/evidence":
			if fail {
				return 503, nil
			}
			return 200, map[string]any{"id": made}
		}
		t.Errorf("unexpected %+v", c)
		return 500, nil
	}
	m.do(ada, "POST", "/applications/"+id+"/submit", submit, 503)
	if m.get(ada, "/applications/"+id, 200).Data()["application"].(map[string]any)["state"] != "DRAFT" {
		t.Fatal("a half-sent application says that it was sent")
	}
	fail = false
	sent := m.do(ada, "POST", "/applications/"+id+"/submit", submit, 200).Data()
	if obj(sent["application"])["state"] != "SUBMITTED" || len(d.records[ada]) != 1 || obj(sent["record"])["family"] != "APPLICATION" {
		t.Fatalf("submitted %v", sent)
	}
	m.do(ada, "PATCH", "/applications/"+id, map[string]any{"version": 3, "content": content}, 409)
	shared := 0
	for _, c := range m.Media.Calls() {
		if c.Method == http.MethodPut && strings.HasSuffix(c.Path, proof.String()+"/access-policy") {
			shared++
			if len(c.Body["grants"].([]any)) != 2 {
				t.Errorf("grants %v", c.Body)
			}
			for _, g := range c.Body["grants"].([]any) { // Media refuses this name
				if g.(map[string]any)["service"] == string(platform.PropertyOperationsService) {
					t.Error("shared with a name that Media does not know")
				}
			}
		}
	}
	if shared == 0 {
		t.Fatal("the owner cannot read the evidence")
	}
}

func TestMarketCompanyRequestsKeepTheOffer(t *testing.T) {
	m := newMarket(t)
	ada := m.named("ada.company@example.test")
	d := newDesk(m)
	org, office := ids.New(), ids.New()
	o := offer("COMMERCIAL_LEASE", "Harbour office", map[string]any{"floor_area_sqm": 200})
	m.companySays(org, office, 4, "PUBLISHED", o)
	d.offers[office] = map[string]any{"record": map[string]any{"id": office, "kind": "COMMERCIAL_LEASE", "state": "PUBLISHED", "title": "Harbour office", "scope_id": o["scope_id"], "subject_id": o["subject_id"], "amount_minor": 120_000_000, "currency": "NGN", "version": 4}, "attributes": o["attributes"]}
	place := obj(m.get(ada, "/properties/search", 200).Items()[0])["id"].(string)
	d.onWrite = func(c domaintest.Call) (int, any) {
		if c.Path != company+"/customer-records" || c.Org != org || c.Actor != ada || c.Body["offer_id"] != office.String() || c.Body["offer_version"] != 4.0 || c.Body["kind"] != "APPLICATION" || obj(c.Body["person"])["display_name"] != "Person ada.company" {
			t.Errorf("unexpected %+v", c)
		}
		id := d.add(ada, map[string]any{"source_domain": "business-operations", "kind": "commercial_deal", "listing_id": office, "organisation_id": org, "state": "INQUIRY", "next_actions": []string{"WITHDRAW", "COUNTER"}})
		return 201, map[string]any{"id": id}
	}
	terms := map[string]any{"property_id": place, "property_version": 4, "business_name": "Ada Textiles", "rent_minor": 110_000_000, "currency": "NGN", "frequency": "ANNUAL", "term_months": 24, "start_on": "2027-04-01"}
	m.do(ada, "POST", "/letters-of-intent", terms, 400) // no commercial terms
	terms["commercial"] = map[string]any{"permitted_use": "Showroom", "repairs_by": "TENANT", "insurance_by": "OWNER", "service_charge_by": "TENANT"}
	terms["currency"] = "USD"
	m.do(ada, "POST", "/letters-of-intent", terms, 400)
	terms["currency"] = "NGN"
	r := m.do(ada, "POST", "/letters-of-intent", terms, 201).Data()
	if r["family"] != "COMMERCIAL_LEASE" || r["organisation_id"] != org.String() || r["property_id"] != place {
		t.Fatalf("record %v", r)
	}
	id := d.records[ada][0]["id"].(ids.ID)
	d.onWrite = func(c domaintest.Call) (int, any) {
		if c.Path != company+"/customer-records/commercial_deal/"+id.String()+"/actions" || c.Body["amount_minor"] != 105_000_000.0 || c.Body["action"] != "COUNTER" {
			t.Errorf("unexpected %+v", c)
		}
		return 409, nil
	}
	m.do(ada, "POST", "/transactions/"+r["id"].(string)+"/actions", map[string]any{"action": "COUNTER", "version": 1, "amount_minor": 105_000_000, "currency": "NGN"}, 409)
}

// Holding a unit of a development goes to the company that sells it, for the
// offer and the version that the customer saw.
func TestCustomerHoldsAUnit(t *testing.T) {
	m := newMarket(t)
	ada := m.named("ada.holds@example.test")
	d := newDesk(m)
	org, flat, office := ids.New(), ids.New(), ids.New()
	for id, kind := range map[ids.ID]string{flat: "OFF_PLAN", office: "COMMERCIAL_LEASE"} {
		o := offer(kind, "Unit "+kind, map[string]any{"floor_area_sqm": 90})
		m.companySays(org, id, 3, "PUBLISHED", o)
		d.offers[id] = map[string]any{"record": map[string]any{"id": id, "kind": kind, "state": "PUBLISHED", "title": o["title"], "scope_id": o["scope_id"], "subject_id": o["subject_id"], "amount_minor": 120_000_000, "currency": "NGN", "version": 3}, "attributes": o["attributes"]}
	}
	places := map[string]string{}
	for _, x := range m.get(ada, "/properties/search", 200).Items() {
		places[obj(x)["title"].(string)] = obj(x)["id"].(string)
	}
	free := true
	d.onWrite = func(c domaintest.Call) (int, any) {
		if c.Path != company+"/customer-records" || c.Org != org || c.Actor != ada || c.Body["kind"] != "RESERVATION" || c.Body["offer_id"] != flat.String() || c.Body["offer_version"] != 3.0 {
			t.Errorf("unexpected %+v", c)
		}
		if !free {
			return 409, nil
		}
		return 201, map[string]any{"id": d.add(ada, map[string]any{"source_domain": "business-operations", "kind": "commercial_deal", "listing_id": flat, "organisation_id": org, "state": "RESERVED", "next_actions": []string{"WITHDRAW"}})}
	}
	hold := map[string]any{"property_id": places["Unit OFF_PLAN"], "property_version": 3, "note": "Second floor please"}
	m.do(ada, "POST", "/reservations", map[string]any{"property_id": places["Unit COMMERCIAL_LEASE"], "property_version": 3}, 409)
	m.do(ada, "POST", "/reservations", map[string]any{"property_id": places["Unit OFF_PLAN"], "property_version": 2}, 409)
	if r := m.do(ada, "POST", "/reservations", hold, 201).Data(); r["state"] != "RESERVED" || r["property_id"] != places["Unit OFF_PLAN"] {
		t.Fatalf("record %v", r)
	}
	free = false
	m.do(ada, "POST", "/reservations", hold, 409)
}

func TestMarketGroupsShareOnlyWhatTheyShould(t *testing.T) {
	m := newMarket(t)
	ada, ben, cyn := m.named("ada.group@example.test"), m.named("ben.group@example.test"), m.named("cyn.group@example.test")
	d := newDesk(m)
	lease := d.add(ada, map[string]any{"kind": "tenancy", "state": "ACTIVE", "next_actions": []string{"GIVE_NOTICE", "REPORT_PROBLEM"}})
	d.add(ada, map[string]any{"kind": "viewing", "state": "REQUESTED"})
	records := m.get(ada, "/transactions?family=TENANCY", 200).Items()
	record := obj(records[0])["id"].(string)

	group := m.do(ada, "POST", "/groups", map[string]any{"kind": "HOUSEHOLD", "name": "Lake flat"}, 201).Data()
	id := obj(group["circle"])["id"].(string)
	m.get(ben, "/groups/"+id, 404)
	m.do(ada, "POST", "/groups/"+id+"/invitations", map[string]any{"name": "Grace", "role": "GUARANTOR", "permissions": []string{"VIEW", "SIGN"}}, 400)
	invite := m.do(ada, "POST", "/groups/"+id+"/invitations", map[string]any{"name": "Ben", "role": "ROOMMATE", "permissions": []string{"VIEW", "EXPENSES", "ACT"}}, 201).Data()
	token := map[string]any{"token": invite["token"]}
	if p := m.do(ben, "POST", "/group-invitations/preview", token, 200).Data(); p["group_name"] != "Lake flat" || p["invited_by"] != "Person ada.group" {
		t.Fatalf("preview %v", p)
	}
	token["accept"] = true
	m.do(ben, "POST", "/group-invitations/answer", token, 200)
	m.do(cyn, "POST", "/group-invitations/answer", token, 404) // it works once
	m.get(ben, "/transactions/"+record, 404)
	m.do(ada, "POST", "/groups/"+id+"/records", map[string]any{"record_id": record, "shared": true}, 200)
	m.do(ben, "POST", "/groups/"+id+"/records", map[string]any{"record_id": record, "shared": false}, 404)
	page := m.get(ben, "/groups/"+id, 200).Data()
	if len(page["records"].([]any)) != 1 || len(m.get(ben, "/transactions", 200).Items()) != 0 {
		t.Fatalf("shared %v", page["records"])
	}
	if strings.Contains(string(m.get(ben, "/groups/"+id, 200).Raw), "@example.test") {
		t.Fatal("a contact leaked to the group")
	}

	// Ben may report a problem for the household, and may not end the lease.
	d.onWrite = func(c domaintest.Call) (int, any) {
		if c.Actor != ada || c.Path != personal+"/resident-issues/"+lease.String() || c.Body["relationship"] != "TENANT" {
			t.Errorf("unexpected %+v", c)
		}
		return 200, map[string]any{"id": ids.New()}
	}
	m.do(ben, "POST", "/transactions/"+record+"/actions", map[string]any{"action": "GIVE_NOTICE", "version": 1, "statement": "We leave"}, 403)
	m.do(ben, "POST", "/transactions/"+record+"/actions", map[string]any{"action": "REPORT_PROBLEM", "version": 1, "option": "PLUMBING", "statement": "The sink leaks"}, 200)

	// Costs split to the last unit, are corrected by a new one, and stay.
	page = m.get(ada, "/groups/"+id, 200).Data()
	people := page["members"].([]any)
	parts := []any{map[string]any{"member_id": obj(people[0])["id"], "value": 2}, map[string]any{"member_id": obj(people[1])["id"], "value": 1}}
	cost := m.do(ben, "POST", "/groups/"+id+"/expenses", map[string]any{"kind": "UTILITY", "title": "December power", "amount_minor": 100, "currency": "NGN", "rule": "SHARES", "parts": parts, "due_on": "2027-01-10"}, 201).Data()
	shares := cost["shares"].([]any)
	if obj(shares[0])["amount_minor"] != 67.0 || obj(shares[1])["amount_minor"] != 33.0 {
		t.Fatalf("shares %v", shares)
	}
	settle := func(cost map[string]any, amount int64, status int) {
		t.Helper()
		m.do(ada, "POST", "/groups/"+id+"/expenses/"+cost["id"].(string)+"/settlements", map[string]any{"member_id": obj(people[0])["id"], "amount_minor": amount}, status)
	}
	settle(cost, 68, 409)
	settle(cost, 60, 200)
	m.do(ada, "POST", "/groups/"+id+"/expenses", map[string]any{"kind": "UTILITY", "title": "December power", "amount_minor": 90, "currency": "USD", "rule": "EQUAL", "parts": parts, "corrects_id": cost["id"]}, 409)
	fixed := m.do(ada, "POST", "/groups/"+id+"/expenses", map[string]any{"kind": "UTILITY", "title": "December power", "amount_minor": 91, "currency": "NGN", "rule": "EQUAL", "parts": parts, "corrects_id": cost["id"]}, 201).Data()
	settle(cost, 5, 409)
	if a, b := obj(fixed["shares"].([]any)[0])["amount_minor"], obj(fixed["shares"].([]any)[1])["amount_minor"]; a != 46.0 || b != 45.0 {
		t.Fatalf("equal shares %v %v", a, b)
	}
	if n := len(m.get(ben, "/groups/"+id+"/expenses", 200).Items()); n != 2 {
		t.Fatalf("%d costs remain", n)
	}

	// Ben leaves. Nothing is left to him, and the sole manager cannot vanish.
	m.do(ben, "POST", "/groups/"+id+"/messages", map[string]any{"kind": "MESSAGE", "body": "I move out"}, 201)
	m.do(ada, "PATCH", "/groups/"+id+"/members/"+obj(people[0])["id"].(string), map[string]any{"end": true, "version": 1}, 409)
	m.do(ben, "PATCH", "/groups/"+id+"/members/"+obj(people[1])["id"].(string), map[string]any{"end": true, "version": 2}, 200)
	m.get(ben, "/groups/"+id, 404)
	m.get(ben, "/transactions/"+record, 404)
	if n := len(m.get(ada, "/groups/"+id+"/messages", 200).Items()); n != 1 {
		t.Fatalf("%d messages", n)
	}
}

func TestMarketTrustPassportProvesOnlyWhatWasChecked(t *testing.T) {
	m := newMarket(t)
	ada, ben := m.named("ada.trust@example.test"), m.named("ben.trust@example.test")
	newDesk(m)
	file := ids.New()
	income := m.do(ada, "POST", "/trust-passport/items", map[string]any{"kind": "INCOME", "title": "Salary 2026", "facts": map[string]any{"monthly_income_from_minor": 80_000_000, "monthly_income_to_minor": 100_000_000, "currency": "NGN"}, "evidence": []any{file}}, 201).Data()
	if income["basis"] != "DOCUMENT" || income["meaning"] != "The customer added a document. Nobody checked it." {
		t.Fatalf("item %v", income)
	}
	m.do(ada, "POST", "/trust-passport/items", map[string]any{"kind": "IDENTITY", "title": "I am verified"}, 400)

	// The identity check is decided by the Verification service alone.
	check, status, basis, subject := ids.New(), "MANUAL_REVIEW", any(nil), ada
	m.verdict = func(c domaintest.Call) (int, any) {
		if c.Method == "POST" {
			return 201, map[string]any{"verification_id": check, "status": "DRAFT"}
		}
		return 200, map[string]any{"verification_id": check, "verification_type": "IDENTITY", "status": status, "decision_basis": basis, "decided_at": time.Now().UTC(), "expires_at": time.Now().Add(20 * 24 * time.Hour).UTC(), "subject": map[string]any{"subject_type": "USER", "subject_domain": "marketplace", "subject_id": subject}}
	}
	ask := map[string]any{"kind": "IDENTITY", "document_type": "PASSPORT", "title": "Passport", "evidence": []any{map[string]any{"media_id": ids.New(), "kind": "ID_DOCUMENT_FRONT"}, map[string]any{"media_id": ids.New(), "kind": "SELFIE"}}}
	m.do(ada, "POST", "/trust-passport/checks", ask, 422)
	ask["consent"] = true
	identity := m.do(ada, "POST", "/trust-passport/checks", ask, 202).Data()
	if identity["state"] != "UNDER_REVIEW" {
		t.Fatalf("check %v", identity)
	}
	state := func(id any) map[string]any {
		t.Helper()
		for _, x := range m.get(ada, "/trust-passport", 200).Items() {
			if obj(x)["id"] == id {
				return obj(x)
			}
		}
		return nil
	}
	share := map[string]any{"recipient": "Harbour Estates", "purpose": "RENTAL_APPLICATION", "item_ids": []any{income["id"], identity["id"]}, "history": []any{"LEASES"}, "documents": true, "expires_in_hours": 24, "consent": true}
	m.do(ada, "POST", "/trust-passport/shares", share, 422) // still under review
	status, basis, subject = "VERIFIED", "DOCUMENT_REVIEW", ben
	if x := state(identity["id"]); x["state"] != "UNDER_REVIEW" {
		t.Fatalf("a check of somebody else counted: %v", x)
	}
	subject = ada
	if x := state(identity["id"]); x["state"] != "VERIFIED" || !strings.Contains(x["meaning"].(string), "No official register answered") {
		t.Fatalf("verified %v", x)
	}
	if err := m.service.SweepChecks(t.Context()); err != nil {
		t.Fatal(err)
	}
	if kinds := string(m.get(ada, "/alerts", 200).Raw); !strings.Contains(kinds, "CHECK_VERIFIED") || strings.Count(kinds, "DOCUMENT_EXPIRING") != 1 {
		t.Fatalf("alerts %s", kinds)
	}

	made := m.do(ada, "POST", "/trust-passport/shares", share, 201).Data()
	open := map[string]any{"token": made["token"], "reader_name": "Letting desk"}
	seen := m.do(ids.Nil, "POST", "/trust-shares/open", open, 200).Data()
	if len(seen["items"].([]any)) != 2 || len(seen["documents"].([]any)) != 1 || obj(seen["documents"].([]any)[0])["media_id"] != file.String() {
		t.Fatalf("shared %v", seen)
	}
	open["media_id"] = ids.New()
	m.do(ids.Nil, "POST", "/trust-shares/document", open, 404)
	id := obj(made["share"])["id"].(string)
	m.get(ben, "/trust-passport/shares/"+id+"/reads", 200)
	if n := len(m.get(ada, "/trust-passport/shares/"+id+"/reads", 200).Items()); n != 1 {
		t.Fatalf("%d reads", n)
	}
	// Withdrawing the consent ends the share at once.
	consents := m.get(ada, "/privacy/consents", 200).Items()
	if len(consents) != 2 || obj(consents[0])["audience"] != "Harbour Estates" {
		t.Fatalf("consents %v", consents)
	}
	m.do(ben, "DELETE", "/privacy/consents/"+obj(consents[0])["id"].(string), nil, 404)
	m.do(ada, "DELETE", "/privacy/consents/"+obj(consents[0])["id"].(string), nil, 200)
	delete(open, "media_id")
	m.do(ids.Nil, "POST", "/trust-shares/open", open, 404)

	// A referee answers once, and the customer can challenge the answer.
	ref := m.do(ada, "POST", "/trust-passport/items", map[string]any{"kind": "RENTAL_REFERENCE", "title": "Flat in Ring Road 2023"}, 201).Data()
	link := m.do(ada, "POST", "/trust-passport/items/"+ref["id"].(string)+"/referee", map[string]any{"name": "Mr Bello"}, 201).Data()
	answer := map[string]any{"token": link["token"], "confirm": false, "name": "A. Bello", "statement": "I do not know this person"}
	m.do(ids.Nil, "POST", "/references/open", map[string]any{"token": link["token"]}, 200)
	m.do(ids.Nil, "POST", "/references/answer", answer, 200)
	m.do(ids.Nil, "POST", "/references/answer", answer, 404)
	c := m.do(ada, "POST", "/trust-passport/items/"+ref["id"].(string)+"/challenge", map[string]any{"category": "REFERENCE_CHALLENGE", "statement": "The link went to the wrong person"}, 201).Data()
	if state(ref["id"])["state"] != "CHALLENGED" {
		t.Fatal("a challenged answer still counts")
	}

	// Staff decide; somebody else decides the appeal.
	staff := func(who ids.ID, method, path string, body any) domaintest.Response {
		return m.ServiceAs(platform.AdminService, serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: who}, method, "/marketplace/cases"+path, ids.New().String(), body)
	}
	caseID := obj(c["case"])["id"].(string)
	first, second := ids.New(), ids.New()
	if r := staff(first, "GET", "", nil); len(r.Items()) != 1 {
		t.Fatalf("queue %s", r.Raw)
	}
	if r := staff(ids.Nil, "POST", "/"+caseID+"/work", map[string]any{"action": "TAKE", "version": 1}); r.Status < 400 {
		t.Fatal("nobody took a case")
	}
	work := func(who ids.ID, body map[string]any, want int) {
		t.Helper()
		if r := staff(who, "POST", "/"+caseID+"/work", body); r.Status != want {
			t.Fatalf("%v returned %d %s", body, r.Status, r.Raw)
		}
	}
	work(first, map[string]any{"action": "NOTE", "text": "Phone number does not match", "internal": true, "version": 1}, 200)
	work(first, map[string]any{"action": "DECIDE", "outcome": "NOT_UPHELD", "text": "The answer stands", "version": 2}, 200)
	mine := m.get(ada, "/cases/"+caseID, 200)
	if strings.Contains(string(mine.Raw), "does not match") || !strings.Contains(string(mine.Raw), "APPEAL") {
		t.Fatalf("customer sees %s", mine.Raw)
	}
	m.do(ada, "POST", "/cases/"+caseID+"/actions", map[string]any{"action": "APPEAL", "statement": "Please call the landlord", "version": 3}, 200)
	work(first, map[string]any{"action": "DECIDE", "outcome": "UPHELD", "text": "Changed my mind", "version": 4}, 403)
	work(second, map[string]any{"action": "DECIDE", "outcome": "UPHELD", "text": "The wrong person answered", "version": 4}, 200)
}

func TestMarketReportsPassOnFraudAndKeepSafety(t *testing.T) {
	m := newMarket(t)
	ada := m.named("ada.report@example.test")
	d := newDesk(m)
	flat := ids.New()
	h := home(flat, 1, 200_000_000)
	m.ownerSays("PUBLISHED", h)
	place := obj(m.get(ada, "/properties/search", 200).Items()[0])["id"].(string)
	d.onWrite = func(c domaintest.Call) (int, any) {
		if c.Path != desk+"/reports" || c.Body["category"] != "PAYMENT_DIVERSION" || c.Body["source_domain"] != "individual-owner" || c.Body["listing_id"] != flat.String() {
			t.Errorf("unexpected %+v", c)
		}
		return 201, map[string]any{"id": ids.New(), "state": "UNDER_REVIEW"}
	}
	body := map[string]any{"area": "FRAUD", "category": "PAYMENT_DIVERSION", "property_id": place, "statement": "They asked me to pay to a private account"}
	r := m.do(ada, "POST", "/protection-requests", body, 201).Data()
	if obj(r["case"])["priority"] != "URGENT" || !strings.Contains(r["guidance"].(string), "Do not pay") || len(d.writes) != 1 {
		t.Fatalf("report %v", r)
	}
	m.do(ada, "POST", "/protection-requests", body, 409)
	m.do(ada, "POST", "/protection-requests", map[string]any{"area": "DISPUTE", "category": "DEPOSIT", "statement": "They keep my deposit"}, 400)
	// A safety report is kept although the other side cannot be reached.
	d.down = true
	s := m.do(ada, "POST", "/protection-requests", map[string]any{"area": "SAFETY", "category": "PROHIBITED_CAMERA", "property_id": place, "statement": "There is a camera in the bathroom"}, 201).Data()
	if !strings.Contains(s["guidance"].(string), "112") {
		t.Fatalf("guidance %v", s["guidance"])
	}
}

func TestMarketUtilitiesKeepMetersAndBills(t *testing.T) {
	m := newMarket(t)
	ada, ben := m.named("ada.meter@example.test"), m.named("ben.meter@example.test")
	d := newDesk(m)
	d.add(ada, map[string]any{"kind": "tenancy", "state": "ACTIVE"})
	record := obj(m.get(ada, "/transactions", 200).Items()[0])["id"]
	u := m.do(ada, "POST", "/utilities", map[string]any{"record_id": record, "kind": "ELECTRICITY", "supplier": "Ibadan Power", "number_ends_with": "4821", "billing": "SHARED", "who_pays": "SHARED", "my_share_bps": 3333}, 201).Data()
	id := u["id"].(string)
	m.get(ben, "/utilities/"+id, 404)
	read := func(value, on string, extra map[string]any, want int) map[string]any {
		t.Helper()
		b := map[string]any{"purpose": "PERIODIC", "value": value, "unit": "kWh", "read_on": on}
		maps.Copy(b, extra)
		return m.do(ada, "POST", "/utilities/"+id+"/readings", b, want).Data()
	}
	read("100", "2026-11-01", map[string]any{"purpose": "MOVE_IN"}, 201)
	page := read("400.5", "2026-12-01", nil, 201)
	last := obj(page["readings"].([]any)[0])
	if last["used_since_previous"] != "300.500" {
		t.Fatalf("reading %v", last)
	}
	read("90", "2026-12-20", nil, 422)
	page = read("140", "2026-12-01", map[string]any{"corrects_id": last["id"]}, 201)
	if x := obj(page["readings"].([]any)[0]); x["used_since_previous"] != "40.000" {
		t.Fatalf("corrected %v", x)
	}
	read("150", "2099-01-01", nil, 400)
	bill := map[string]any{"kind": "BILL", "reference": "INV-9", "period_from": "2026-11-01", "period_to": "2026-11-30", "total_minor": 10_001, "currency": "NGN", "estimated": true, "due_on": "2027-01-05"}
	page = m.do(ada, "POST", "/utilities/"+id+"/bills", bill, 201).Data()
	m.do(ada, "POST", "/utilities/"+id+"/bills", bill, 409)
	b := obj(page["bills"].([]any)[0])
	if b["my_part_minor"] != 3333.0 {
		t.Fatalf("part %v", b)
	}
	path := "/utility-bills/" + b["id"].(string)
	m.do(ada, "POST", path+"/payments", map[string]any{"amount_minor": 4000, "version": 1}, 409)
	m.do(ada, "POST", path+"/payments", map[string]any{"amount_minor": 1000, "version": 1}, 200)
	m.do(ben, "POST", path+"/dispute", map[string]any{"statement": "This is an estimate"}, 404)
	m.do(ada, "POST", path+"/dispute", map[string]any{"statement": "This is an estimate, not my meter"}, 201)
	if x := obj(m.get(ada, "/utilities/"+id, 200).Data()["bills"].([]any)[0]); x["state"] != "DISPUTED" || x["case_id"] == nil {
		t.Fatalf("bill %v", x)
	}
}

func TestMarketAccountClosesOnlyWithoutObligations(t *testing.T) {
	m := newMarket(t)
	mail := "ada.close@example.test"
	ada := m.named(mail)
	d := newDesk(m)
	lease := d.add(ada, map[string]any{"kind": "tenancy", "state": "ACTIVE", "next_actions": []string{"GIVE_NOTICE"}})
	page := m.get(ada, "/account-closure-requests", 200).Data()
	if page["can_close"] != false || len(page["obligations"].([]any)) != 1 {
		t.Fatalf("checklist %v", page)
	}
	closeIt := map[string]any{"confirm": "CLOSE_MY_ACCOUNT"}
	m.do(ada, "POST", "/account-closure-requests", closeIt, 403) // a proof is needed
	session := func() ids.ID {
		var id ids.ID
		if err := m.RT.Pool.QueryRow(t.Context(), `UPDATE auth_sessions SET step_up_at=now() WHERE account_id=$1 AND id=(SELECT id FROM auth_sessions WHERE account_id=$1 AND revoked_at IS NULL ORDER BY created_at DESC LIMIT 1) RETURNING id`, ada).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}()
	ask := func(want int) domaintest.Response {
		t.Helper()
		r := m.ActorSession(ada, session, "POST", "/account-closure-requests", ids.New().String(), closeIt)
		if r.Status != want {
			t.Fatalf("closure returned %d %s", r.Status, r.Raw)
		}
		return r
	}
	ask(409)
	d.change(ada, lease, map[string]any{"state": "ENDED", "next_actions": []string{}})
	d.down = true
	ask(503) // what is open cannot be checked
	d.down = false
	if r := ask(202); r.Data()["state"] != "WAITING" {
		t.Fatalf("closure %s", r.Raw)
	}
	m.do(ada, "DELETE", "/account-closure-requests", nil, 200)
	ask(202)
	export := m.get(ada, "/privacy/export", 200)
	if !strings.Contains(string(export.Raw), mail) || !strings.Contains(string(export.Raw), "Bright flat") {
		t.Fatalf("export %s", export.Raw)
	}
	sweep := func() {
		t.Helper()
		if _, err := m.RT.Pool.Exec(t.Context(), `UPDATE market_closures SET closes_at=now()-interval '1 second' WHERE state='WAITING'`); err != nil {
			t.Fatal(err)
		}
		if err := m.service.SweepClosures(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	// A dispute that came meanwhile stops the closure.
	dispute := d.add(ada, map[string]any{"kind": "deposit", "state": "DISPUTED"})
	sweep()
	if m.get(ada, "/account-closure-requests", 200).Data()["state"] != "BLOCKED" {
		t.Fatal("the account closed with an open dispute")
	}
	d.change(ada, dispute, map[string]any{"state": "SETTLED"})
	m.do(ada, "DELETE", "/account-closure-requests", nil, 200)
	ask(202)
	sweep()
	var status string
	var records int
	if err := m.RT.Pool.QueryRow(t.Context(), `SELECT status,(SELECT count(*) FROM market_records WHERE account_id=$1) FROM domain_accounts WHERE id=$1`, ada).Scan(&status, &records); err != nil || status != "CLOSED" || records != 2 {
		t.Fatalf("closed %s with %d records, %v", status, records, err)
	}
	if r := m.Actor(ada, "GET", "/home", "", nil); r.Status < 400 {
		t.Fatalf("a closed account still works: %d", r.Status)
	}
	// Asking for it back never says whether the account exists.
	a := m.do(ids.Nil, "POST", "/account-appeals", map[string]any{"email": mail, "statement": "I want my account back"}, 202)
	b := m.do(ids.Nil, "POST", "/account-appeals", map[string]any{"email": "nobody@example.test", "statement": "I want my account back"}, 202)
	if a.Data()["message"] != b.Data()["message"] {
		t.Fatal("the answer tells whether an account exists")
	}
	var cases int
	if err := m.RT.Pool.QueryRow(t.Context(), `SELECT count(*) FROM market_cases WHERE category='REACTIVATION'`).Scan(&cases); err != nil || cases != 1 {
		t.Fatalf("%d appeals, %v", cases, err)
	}
}
