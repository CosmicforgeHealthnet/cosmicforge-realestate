package e2e

import (
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// TestCustomerCompanyLeaseRealProcess is a business that leases a showroom
// from a company: a proposal, a letter of intent, the lease, and the first
// rent. The customer uses only Marketplace. The company's staff decide in
// their workspace and never see how the customer pays. The rent is paid to
// the company's own wallet, once.
func TestCustomerCompanyLeaseRealProcess(t *testing.T) {
	if !consolidatePropertyOperations() {
		t.Skip("bills belong to the consolidated Property Operations service")
	}
	p := startCrossPlatformWithDelivery(t, true, "", true)
	p.takes("COMMERCIAL_LEASE")
	p.opens("COMMERCIAL_LEASE", "COMMERCIAL_LEASE", "RENT", "ONE_TIME", "EXECUTED_LEASE")
	b := onboardBusinessAs(t, p, "Marina Places", "RC7654321", "leasing:read", "leasing:write", "land:read", "land:write", "finance:read", "finance:write", "content:read", "content:write")
	var development ids.ID
	b.supplyBusinessSite(nil, &development)
	ada, eve := p.shopper("ada.trades@lease.cross"), p.shopper("eve.trades@lease.cross")

	// The company offers the space. Another person of the company approves it.
	const rent = 2400000
	photo := p.upload(b.owner.access, "DOCUMENT", "plan.pdf", "application/pdf", pdf("floor plan"), fields{"document_type": "FLOOR_PLAN"})
	checkUnifiedOffers(t, b, development, photo)
	checkInventoryDrafts(t, b)
	eve.reservesUnit(ada, b, development, photo)
	ada.proposesVenture(eve, b, development, photo)
	offer := b.opsCreate(b.owner, "/market-offers", fields{"scope_id": b.property, "subject_id": b.unit, "kind": "COMMERCIAL_LEASE", "title": "Showroom on the marina", "amount_minor": rent, "currency": "NGN",
		"attributes": fields{"description": "A bright showroom on the ground floor, with parking and a loading bay behind.", "property_type": "SHOWROOM", "city": "Lagos", "state_region": "Lagos", "country_code": "NG",
			"media": []ids.ID{photo}, "terms": fields{"frequency": "ANNUAL", "term_months": 24, "permitted_use": []string{"RETAIL"}}}})
	offer = b.opsMove(b.owner, "/market-offers", offer, fields{"action": "SUBMIT"})
	b.stepUp(b.approver)
	b.opsMove(b.approver, "/market-offers", offer, fields{"action": "PUBLISH"})
	var place string
	var version any
	eventually(t, 60*time.Second, "the offer at Marketplace", func() bool {
		for _, x := range ada.items("/properties/search?journey=COMMERCIAL&limit=60") {
			if v := x.(fields); v["title"] == "Showroom on the marina" {
				place = idIn(v)
				version = ada.call(200, "GET", "/properties/"+place, nil)["property"].(fields)["version"]
				return true
			}
		}
		return false
	})

	// Everybody who sees the offer can open its plan; nothing else of the company.
	if link := eve.call(200, "POST", "/properties/"+place+"/media/"+photo.String()+"/link", nil); link["url"] == nil {
		t.Fatalf("the floor plan opens as %v", link)
	}
	eve.call(404, "POST", "/properties/"+place+"/media/"+ids.New().String()+"/link", nil)

	// The proposal, the letter and the lease.
	ada.call(201, "POST", "/letters-of-intent", fields{"property_id": place, "property_version": version, "business_name": "Ada Trading Ltd", "rent_minor": rent, "currency": "NGN", "frequency": "ANNUAL", "term_months": 24, "start_on": onDay(0),
		"commercial": fields{"permitted_use": "Retail showroom", "repairs_by": "SHARED", "insurance_by": "TENANT", "service_charge_by": "TENANT"}, "note": "We sell furniture"})
	talks := ada.matter("COMMERCIAL_LEASE", "commercial_deal", "LEAD")
	eve.call(404, "GET", "/transactions/"+idIn(talks), nil)
	var deals struct {
		Items []struct {
			opsRecord
			Counterparty string `json:"counterparty_reference"`
		} `json:"items"`
	}
	b.must(b.owner, "GET", "/commercial/deals?scope_id="+b.property.String(), nil, 200).data(t, &deals)
	if len(deals.Items) != 1 || !strings.HasPrefix(deals.Items[0].Counterparty, "marketplace-service:account:") {
		t.Fatalf("deals of the company %+v", deals.Items)
	}
	deal, customer := deals.Items[0].opsRecord, deals.Items[0].Counterparty
	paper := []ids.ID{p.upload(b.owner.access, "DOCUMENT", "lease.pdf", "application/pdf", pdf("commercial lease"), fields{"document_type": "LEASE_AGREEMENT"})}
	deal = b.opsMove(b.owner, "/commercial/deals", deal, fields{"action": "ISSUE_LOI", "evidence_refs": paper})
	lois := "/commercial/deals/" + deal.ID.String() + "/lois"
	letter := b.opsCreate(b.owner, lois, fields{"kind": "NON_BINDING", "title": "Letter of intent", "counterparty_reference": customer, "ends_at": time.Now().UTC().Add(20 * 24 * time.Hour)})
	b.opsMove(b.owner, lois, letter, fields{"action": "ISSUE", "evidence_refs": paper})
	ada.answers(ada.matter("LETTER_OF_INTENT", "commercial_loi", "ISSUED"), "SIGN", fields{"statement": "Ada Trading Ltd"})
	deal = b.opsMove(b.owner, "/commercial/deals", b.opsGet("/commercial/deals/"+deal.ID.String()), fields{"action": "NEGOTIATE", "amount_minor": rent, "currency": "NGN"})
	amount := int64(rent)
	approval := b.propertyApproval("COMMERCIAL_DEAL", "leasing:write", "", &amount, "NGN", map[string]any{"domain": "commercial_deal", "record_id": deal.ID, "action": "APPROVE", "version": deal.Version})
	b.stepUp(b.owner)
	deal = b.opsMove(b.owner, "/commercial/deals", deal, fields{"action": "APPROVE", "approval_id": approval})
	lease := b.opsCreate(b.owner, "/agreements", fields{"scope_id": b.property, "subject_id": deal.ID, "kind": "COMMERCIAL_LEASE", "title": "Commercial lease", "counterparty_reference": customer, "evidence_refs": paper})
	b.opsMove(b.owner, "/agreements", lease, fields{"action": "ISSUE", "evidence_refs": paper})
	ada.answers(ada.matter("AGREEMENT", "agreement", "ISSUED"), "SIGN", fields{"statement": "Ada Trading Ltd"})
	for _, step := range []fields{{"action": "SIGN", "evidence_refs": paper}, {"action": "ACTIVATE"}} {
		deal = b.opsMove(b.owner, "/commercial/deals", b.opsGet("/commercial/deals/"+deal.ID.String()), step)
	}
	ada.matter("COMMERCIAL_LEASE", "commercial_deal", "ACTIVE")

	// A charge can be paid when finance staff approved it, not before.
	starts := time.Now().UTC()
	charge := b.opsCreate(b.owner, "/rent-obligations", fields{"scope_id": b.property, "subject_id": deal.ID, "kind": "RENT", "title": "First year", "amount_minor": rent, "currency": "NGN", "starts_at": starts, "ends_at": starts.AddDate(1, 0, 0)})
	due := ada.matter("RENT", "rent_obligation")
	path := "/transactions/" + idIn(due) + "/payment"
	if bill := ada.call(200, "GET", path, nil); bill["payable"] != false || bill["reason"] != "NOT_BILLED_YET" {
		t.Fatalf("a charge without an approved receivable: %v", bill)
	}
	ada.call(409, "POST", path, fields{"amount_minor": rent})
	centre := dataOf[opsRecord](t, b.must(b.owner, "POST", "/cost-centres", fields{"property_id": b.property, "code": "LEASES", "name": "Leases", "reason": "Rent of the building"}, 201))
	owed := dataOf[opsRecord](t, b.must(b.owner, "POST", "/financial-obligations", fields{"property_id": b.property, "cost_centre_id": centre.ID, "direction": "RECEIVABLE", "category": "RENT", "counterparty_reference": customer,
		"source_type": "CONTRACT", "source_reference": "rent_obligation:" + charge.ID.String(), "amount_minor": rent, "currency": "NGN", "due_on": onDay(7), "reason": "First year of the lease"}, 201))
	charge = b.opsMove(b.owner, "/rent-obligations", b.opsGet("/rent-obligations/"+charge.ID.String()), fields{"action": "LINK_FINANCIAL_OBLIGATION", "external_reference": owed.ID.String()})
	ada.call(409, "POST", path, fields{"amount_minor": rent})
	approval = b.approval("COMMERCIAL_FINANCIAL_OBLIGATION", "finance:approve", "", &amount, "NGN", map[string]any{"obligation_id": owed.ID, "direction": "RECEIVABLE", "counterparty_reference": customer}, "COMPANY", b.owner.org)
	b.stepUp(b.owner)
	b.must(b.owner, "POST", "/financial-obligations/"+owed.ID.String()+"/approve", fields{"version": owed.Version, "approval_id": approval, "reason": "Due under the signed lease"}, 200)

	eve.call(404, "GET", path, nil)
	eve.call(404, "POST", path, fields{"amount_minor": rent})
	ref, shown := ada.opened(idIn(due), "")
	if shown["amount_minor"] != float64(rent) || shown["deposit_minor"] != 0.0 {
		t.Fatalf("rent bill %v", shown)
	}
	p.receives(ref, true)
	if paid := ada.matter("RENT", "rent_obligation", "SETTLED"); len(paid["next_actions"].([]any)) != 0 {
		t.Fatalf("a paid rent asks for %v", paid["next_actions"])
	}
	ada.call(409, "POST", path, fields{"amount_minor": rent})
	books := dataOf[struct {
		Obligation struct {
			State   string `json:"state"`
			Settled int64  `json:"settled_minor"`
		} `json:"obligation"`
	}](t, b.must(b.owner, "GET", "/financial-obligations/"+owed.ID.String(), nil, 200)).Obligation
	if books.State != "SETTLED" || books.Settled != rent {
		t.Fatalf("books of the company %+v", books)
	}

	// All of it went to the company, whose wallet is not the customer's.
	var intents, wallets int
	if err := p.paymentDB.Pool.QueryRow(t.Context(), `SELECT count(DISTINCT i.intent_id),count(DISTINCT l.wallet_id) FROM payment_intents i JOIN locked_quotes q ON q.quote_id=i.locked_quote_id JOIN allocation_snapshots a ON a.intent_id=i.intent_id JOIN allocation_lines l ON l.allocation_id=a.allocation_id WHERE q.business_ref=$1 AND l.wallet_id<>i.wallet_id`,
		"financial_obligation:"+owed.ID.String()+":1").Scan(&intents, &wallets); err != nil || intents != 1 || wallets != 1 {
		t.Fatalf("%d payments to %d wallets: %v", intents, wallets, err)
	}
}

// reservesUnit holds one unit of a development for a few days. Nobody else
// can hold it meanwhile.
func (s *shopper) reservesUnit(other *shopper, b *bizEnv, development, photo ids.ID) {
	t := s.p.t
	t.Helper()
	offer := b.opsCreate(b.owner, "/development-offers", fields{"scope_id": development, "subject_id": b.unit, "kind": "OFF_PLAN", "title": "Suite with a view, off plan", "amount_minor": 420000000, "currency": "NGN",
		"attributes": fields{"description": "A bright suite with a separate living room and balcony overlooking the bay.", "property_type": "APARTMENT", "city": "Lagos", "state_region": "Lagos", "country_code": "NG", "media": []ids.ID{photo}, "completion_on": "2028-01-31", "terms": fields{"frequency": "ONE_TIME"}}})
	offer = b.opsMove(b.owner, "/development-offers", offer, fields{"action": "SUBMIT"})
	b.stepUp(b.approver)
	b.opsMove(b.approver, "/development-offers", offer, fields{"action": "PUBLISH"})
	hold := fields{"note": "Held while I ask my bank"}
	eventually(t, 60*time.Second, "the unit at Marketplace", func() bool {
		for _, x := range s.items("/properties/search?limit=60") {
			if v := x.(fields); v["title"] == "Suite with a view, off plan" {
				hold["property_id"] = idIn(v)
				hold["property_version"] = s.call(200, "GET", "/properties/"+idIn(v), nil)["property"].(fields)["version"]
				return true
			}
		}
		return false
	})
	held := s.call(201, "POST", "/reservations", hold)
	other.call(409, "POST", "/reservations", hold)
	other.call(404, "GET", "/transactions/"+idIn(held), nil)
	if v := s.call(200, "GET", "/transactions/"+idIn(held)+"/progress", nil); v["steps"] == nil {
		t.Fatalf("progress %v", v)
	}
}

// proposesVenture offers to develop a company's land together with it, which
// only works where the company's offer asks for a partner.
func (s *shopper) proposesVenture(other *shopper, b *bizEnv, development, photo ids.ID) {
	t := s.p.t
	t.Helper()
	offers, parcels := map[string]fields{}, map[bool]ids.ID{}
	for title, open := range map[string]bool{"Land for a partner": true, "Land for sale only": false} {
		parcel := dataOf[bizNode](t, b.must(b.owner, "POST", "/parcels", fields{"parent_id": development, "code": map[bool]string{true: "SITE-PARTNER", false: "SITE-PLAIN"}[open], "name": title, "capacity_code": "HOSPITALITY"}, 201))
		b.parcel, parcels[open] = parcel.ID, parcel.ID
		b.verifies(parcel)
		offer := b.opsCreate(b.owner, "/market-offers", fields{"scope_id": parcel.ID, "kind": "LAND_SALE", "title": title, "amount_minor": 420000000, "currency": "NGN",
			"attributes": fields{"description": "A rectangular waterfront plot next to the entrance of the development site.", "property_type": "LAND", "land_area_sqm": 450, "city": "Lagos", "state_region": "Lagos", "country_code": "NG", "media": []ids.ID{photo},
				"terms": fields{"frequency": "ONE_TIME"}, "accepts_joint_venture": open}})
		offer = b.opsMove(b.owner, "/market-offers", offer, fields{"action": "SUBMIT"})
		b.stepUp(b.approver)
		b.opsMove(b.approver, "/market-offers", offer, fields{"action": "PUBLISH"})
	}
	eventually(t, 60*time.Second, "the land at Marketplace", func() bool {
		for _, x := range s.items("/properties/search?journey=LAND&limit=60") {
			v := x.(fields)
			if title := v["title"].(string); strings.HasPrefix(title, "Land for") {
				offers[title] = s.call(200, "GET", "/properties/"+idIn(v), nil)["property"].(fields)
			}
		}
		return len(offers) == 2
	})
	about := func(title string) fields {
		return fields{"property_id": offers[title]["id"], "property_version": offers[title]["version"], "business_name": "Ada Trading Ltd", "brings": []string{"MONEY", "CONSTRUCTION"}, "proposal": "We would build twelve flats there and share them with you.", "amount_minor": 900000000}
	}
	s.call(409, "POST", "/joint-ventures", about("Land for sale only"))
	asked := s.call(201, "POST", "/joint-ventures", about("Land for a partner"))
	if asked["family"] != "LAND" || asked["title"] != "Joint venture: Land for a partner" {
		t.Fatalf("interest %v", asked)
	}
	s.call(409, "POST", "/joint-ventures", about("Land for a partner")) // one is open
	other.call(404, "GET", "/transactions/"+idIn(asked), nil)
	if got := string(b.must(b.owner, "GET", "/land/transactions?scope_id="+parcels[true].String(), nil, 200).body); !strings.Contains(got, "share them with you") || !strings.Contains(got, "JOINT_VENTURE") || strings.Contains(got, s.email) {
		t.Fatalf("the company reads %s", got)
	}
	s.answers(asked, "WITHDRAW", nil)

	// Land is also simply for sale.
	plain := offers["Land for sale only"]
	bid := s.call(201, "POST", "/purchase-offers", fields{"property_id": plain["id"], "property_version": plain["version"], "amount_minor": 400000000, "currency": "NGN", "financing": "CASH"})
	if bid["family"] != "LAND" || bid["amount_minor"] != 400000000.0 {
		t.Fatalf("offer for the land %v", bid)
	}
}

// checkUnifiedOffers exercises both offer families without publishing drafts.
// The commercial lease above independently checks public distribution.
func checkUnifiedOffers(t *testing.T, b *bizEnv, development, photo ids.ID) {
	t.Helper()
	actor := &unified{member: member{p: b.p}, who: b.owner}
	firm := actor.adopt("BUSINESS", "REPRESENTATIVE")
	actor.in(firm, "business")
	property := idIn(b.p.canonical(actor.token, "POST", "/workspaces/"+firm+"/properties/import-origin", fields{"origin": "BUSINESS", "source_property_id": b.property}, 200))
	if property == b.property.String() {
		t.Fatal("missing canonical property")
	}
	parcel := dataOf[bizNode](t, b.must(b.owner, "POST", "/parcels", fields{"parent_id": development, "code": "SITE-ANNEX", "name": "Annex land"}, 201))
	for path, target := range map[string]ids.ID{"/parcels": parcel.ID, "/developments": development} {
		inventory := dataOf[fields](t, b.must(b.owner, "GET", path+"?offset=0&limit=20", nil, 200))
		if len(list(inventory)) != 1 || idIn(list(inventory)[0].(fields)) != target.String() || list(inventory)[0].(fields)["organisation_id"] != b.owner.org.String() {
			t.Fatal("wrong inventory selector data for " + path)
		}
	}
	const ordinary = "/market-offers"
	const offplan = "/development-offers"
	actor.refused(400, "", "GET", ordinary+"?scope_id="+property+"&property_id="+development.String(), nil)
	actor.refused(404, "", "GET", ordinary+"?scope_id="+b.property.String(), nil)
	actor.refused(404, "", "GET", offplan+"?scope_id="+property, nil)
	for _, c := range []struct{ path, other, kind, scope, source, header string }{
		{ordinary, offplan, "SALE", property, b.property.String(), property},
		{offplan, ordinary, "OFF_PLAN", development.String(), development.String(), ""},
		{ordinary, offplan, "LAND_SALE", parcel.ID.String(), parcel.ID.String(), ""},
	} {
		body := fields{"scope_id": c.scope, "subject_id": b.unit, "kind": c.kind, "title": "Review floor plans", "amount_minor": 420000000, "currency": "NGN", "reason": "Prepare an offer for review",
			"attributes": fields{"description": "A bright suite with a separate living room and balcony overlooking the bay.", "property_type": "APARTMENT", "city": "Lagos", "state_region": "Lagos", "country_code": "NG", "media": []ids.ID{photo}, "terms": fields{"frequency": "ONE_TIME"}}}
		if c.kind == "LAND_SALE" {
			delete(body, "subject_id")
			attrs := body["attributes"].(fields)
			attrs["land_area_sqm"] = 450
			attrs["property_type"] = "LAND"
			attrs["description"] = "A rectangular waterfront plot next to the development site entrance."
		}
		visit := func(method, path string, body any, status int) fields {
			t.Helper()
			res := mustStatus(t, actor.do(method, path, body), status)
			if res.header.Get("X-Canonical-Property-ID") != c.header {
				t.Fatalf("incorrect canonical property for %s", path)
			}
			return dataOf[fields](t, res)
		}
		draft := visit("POST", c.path, body, 201)
		if draft["scope_id"] != c.source || draft["kind"] != c.kind || draft["state"] != "DRAFT" {
			t.Fatal("incorrect company draft")
		}
		id := idIn(draft)
		listPage := visit("GET", c.path+"?scope_id="+c.scope+"&offset=0&limit=20&state=DRAFT", nil, 200)
		if len(list(listPage)) != 1 || idIn(list(listPage)[0].(fields)) != id {
			t.Fatal("offer list diverged from draft")
		}
		actor.refused(404, "", "GET", c.other+"/"+id, nil)
		detail := visit("GET", c.path+"/"+id, nil, 200)["record"].(fields)
		if idIn(detail) != id || detail["scope_id"] != c.source {
			t.Fatal("incorrect company offer")
		}
		action := fields{"version": detail["version"], "action": "SUBMIT", "reason": "Review verified plans"}
		actor.refused(404, "", "POST", c.other+"/"+id+"/transitions", action)
		path := c.path + "/" + id + "/transitions"
		reviewed := visit("POST", path, action, 200)
		if reviewed["state"] != "IN_REVIEW" {
			t.Fatal("missing independent review")
		}
		actor.confirms()
		actor.refused(403, "", "POST", path, fields{"version": reviewed["version"], "action": "PUBLISH", "reason": "Cannot publish own submission"})
		if visit("POST", path, fields{"version": reviewed["version"], "action": "WITHDRAW", "reason": "Keep these plans private"}, 200)["state"] != "WITHDRAWN" {
			t.Fatal("withdrawal failed")
		}
	}
}

// checkInventoryDrafts keeps structural edits away from the property being leased.
func checkInventoryDrafts(t *testing.T, b *bizEnv) {
	t.Helper()
	get := func(path string) fields { t.Helper(); return dataOf[fields](t, b.must(b.owner, "GET", path, nil, 200)) }
	branch := get("/properties/" + b.property.String())["branch_id"]
	refs := map[string]string{}
	for _, c := range []struct{ collection, parent, alias string }{
		{"portfolios", "", ""}, {"developments", "", ""}, {"development-phases", "developments", ""},
		{"parcels", "development-phases", ""}, {"properties", "parcels", ""}, {"buildings", "properties", ""},
		{"blocks", "buildings", ""}, {"floors", "blocks", ""}, {"units", "floors", ""}, {"room-types", "properties", ""},
		{"rooms", "units", ""}, {"facilities", "floors", ""}, {"common-areas", "buildings", ""}, {"assets", "common-areas", ""},
		{"development-phases", "developments", "phases"}, {"units", "properties", "units"}, {"room-types", "properties", "room-types"},
		{"rooms", "properties", "rooms"}, {"facilities", "properties", "facilities"},
	} {
		path := "/" + c.collection
		if c.alias != "" {
			path = "/" + c.parent + "/" + refs[c.parent] + "/" + c.alias
		}
		code := "QA-" + c.collection
		if c.alias != "" {
			code += "-nested"
		}
		t.Log("Company inventory", code)
		body := fields{"code": code, "name": "New " + code, "attributes": fields{"classification": "RESIDENTIAL"}}
		if c.parent == "" {
			body["branch_id"] = branch
		} else {
			body["parent_id"] = refs[c.parent]
		}
		if c.collection == "developments" {
			body["portfolio_ids"] = []string{refs["portfolios"]}
		}
		if c.collection == "rooms" {
			body["room_type_id"] = refs["room-types"]
		}
		b.stepUp(b.owner)
		draft := dataOf[fields](t, mustStatus(t, b.call(b.owner, "POST", path, body), 201))
		key := idIn(draft)
		if c.alias == "" {
			refs[c.collection] = key
		}
		if draft["state"] != "DRAFT" || draft["branch_id"] != branch || draft["organisation_id"] != b.owner.org.String() {
			t.Fatal("wrong draft context")
		}
		detail := "/" + c.collection + "/" + key
		n := get(detail)
		if idIn(n) != key || n["kind"] != draft["kind"] || n["code"] != code || n["version"] != draft["version"] {
			t.Fatal("draft not readable")
		}
		edit := fields{"version": n["version"], "reason": "Review draft label", "name": "Edited " + code, "code": code}
		changed := dataOf[fields](t, mustStatus(t, b.call(b.owner, "PATCH", detail, edit), 200))
		if idIn(changed) != key || changed["version"] == n["version"] || changed["name"] != edit["name"] || changed["attributes"].(fields)["classification"] != "RESIDENTIAL" {
			t.Fatal("inventory edit lost structure")
		}
		if c.collection == "assets" {
			mustStatus(t, b.call(b.owner, "PATCH", detail, edit), 409)
			history := get("/inventory-nodes/" + key + "/history?limit=20&offset=0")
			if len(list(history)) < 2 || list(history)[0].(fields)["operation"] != "UPDATED" {
				t.Fatal("missing history")
			}
		}
		page := get(path + "?limit=20&offset=0&state=DRAFT&q=" + code)
		found := false
		for _, item := range list(page) {
			if idIn(item.(fields)) == key {
				found = true
			}
		}
		if !found {
			t.Fatal("inventory missing from " + path)
		}
	}
}
