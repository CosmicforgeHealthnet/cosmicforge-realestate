package e2e

import (
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// TestVendorResidentVisitRealProcess: the owner sends a plumber to a let flat.
// The tenant sees that visit and no other, reports unsafe work, and after the
// owner accepted the work rates it. Nobody else can do either.
func TestVendorResidentVisitRealProcess(t *testing.T) {
	if !consolidatePropertyOperations() {
		t.Skip("leases belong to the consolidated Property Operations service")
	}
	j := plumbingJourney{providerJourney: startProviderTestForSources(t, true, []string{"ARTISAN"}, "ARTISAN_SERVICE", "ARTISAN_RECURRING")}
	p := j.crossEnv
	j.registerTrade()
	ada, eve := p.shopper("ada.resident@home.cross"), p.shopper("eve.resident@home.cross")

	// The flat and its running lease, signed on paper and paid outside.
	buyer := verifiedOwnerProcurement(t, p)
	one := func(r response) fields { t.Helper(); return dataOf[fields](t, r) }
	home := "/properties/" + buyer.property.String()
	flat := one(buyer.post(home+"/units", fields{"unit_type": "UNIT", "label": "Flat 1", "bedrooms": 1}, 201))
	deed := p.platformEnv.upload(t, buyer.token, "DOCUMENT", "application/pdf", "DEED_OF_ASSIGNMENT", pdf("resident lease"))
	admin := serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: ids.New()}
	template := p.checked(p.actor(platform.AdminService, admin, "POST", "/admin/agreement-templates", fields{"code": "TEST_RESIDENT", "country": "NG", "agreement_kind": "RESIDENTIAL_LEASE", "title": "TEST fixture, not legally approved", "document_media_id": deed, "clauses": []any{}}), 201)
	lease := one(buyer.post("/agreements", fields{"property_id": buyer.property, "unit_id": flat["id"], "agreement_kind": "RESIDENTIAL_LEASE", "template_id": idIn(template), "document_media_id": deed,
		"terms":  fields{"start_date": onDay(0), "term_months": 12, "currency": "NGN", "rent_minor": 10000000, "frequency": "MONTHLY", "due_day": 1, "rent_collection": "OFF_PLATFORM", "deposit_handling": "NONE"},
		"tenant": fields{"display_name": "Ada Resident", "customer_ref_id": ada.account}}, 201))
	paper := "/agreements/" + idIn(lease)
	buyer.post(paper+"/submit-review", nil, 200)
	buyer.post(paper+"/send-for-signature", fields{"method": "OFFLINE"}, 200)
	lease = one(buyer.get(paper))
	for _, x := range lease["participants"].([]any) {
		buyer.post(paper+"/signatures", fields{"participant_id": idIn(x.(fields)), "evidence_media_id": deed, "signed_at": time.Now().UTC()}, 200)
	}
	ada.answers(ada.matter("AGREEMENT", "agreement"), "CONFIRM_SIGNATURE", nil)
	tenancy := one(buyer.post(paper+"/activate", nil, 200))["tenancy_id"].(string)
	visits := "/resident-visits/" + tenancy + "?relationship=TENANT"
	ada.call(404, "GET", visits, nil) // nobody moved in yet
	buyer.post("/tenancies/"+tenancy+"/move-in", nil, 200)
	if n := len(ada.call(200, "GET", visits, nil)["items"].([]any)); n != 0 {
		t.Fatalf("%d visits before the first one", n)
	}

	// The owner orders the repair for that flat and takes the price.
	const orders = "/supply/orders"
	unit := ids.MustParse(idIn(flat))
	draft := dataOf[domainkit.SupplyOrder](t, buyer.post(orders, domainkit.SupplyInput{Action: domainkit.ManagedService, Property: buyer.property, Terms: domainkit.ManagedTerms{SourceVersion: buyer.version, UnitID: &unit, Listing: ids.MustParse(j.followUp), Revision: 1, Currency: "NGN",
		Deadline: time.Now().UTC().Add(30 * time.Minute), Amount: 150000, Scope: "Repair damaged pipe on site", PropertyType: "RESIDENTIAL", Region: "NG-LA"}}, 201))
	path := orders + "/" + draft.ID.String()
	approve := func(o domainkit.SupplyOrder, action, digest string) {
		t.Helper()
		buyer.post(path+"/authorize", domainkit.SupplyReview{Version: o.Version, Action: action, Digest: digest}, 200)
	}
	refresh := func(state string) (o domainkit.SupplyOrder) {
		t.Helper()
		eventually(t, 40*time.Second, "the order "+state, func() bool {
			o = dataOf[domainkit.SupplyOrder](t, buyer.get(path))
			if r := buyer.request("POST", path+"/reconcile", fields{"version": o.Version}); r.status == 200 {
				o = dataOf[domainkit.SupplyOrder](t, r)
			}
			return o.State == state && o.Provider != nil
		})
		return o
	}
	approve(draft, "AUTHORIZE", draft.Digest)
	order := refresh("OPEN")
	job := providerPrefix + "/artisan/job-requests/" + order.Provider.ID.String()
	j.request(j.owner, "POST", job+"/assess", fields{"version": 1, "detail": "Reviewed the leaking section of pipe"}, 200)
	j.request(j.owner, "POST", job+"/quotes", fields{"version": 2, "estimate": domainkit.JobEstimate{Scope: "Repair damaged pipe on site", Exclusions: "Structural work", Warranty: "30 days", WarrantyDays: 30, Start: time.Now().UTC().Add(5 * time.Hour), Duration: 60, Zone: "Africa/Lagos", Until: time.Now().UTC().Add(20 * time.Minute),
		Lines: []domainkit.QuoteItem{{Kind: "LABOUR", Description: "Repair leaking pipe", Unit: "hours", Quantity: 1, Rate: 100000}}}}, 200)
	order = refresh("QUOTED")
	approve(order, "ACCEPT_QUOTE", order.Provider.Quote.Digest)
	order = refresh("ACCEPTED")
	booking := order.Provider.Booking.String()

	// A booking alone shows the tenant nothing: the plumber has to come first.
	if n := len(ada.call(200, "GET", visits, nil)["items"].([]any)); n != 0 {
		t.Fatalf("%d visits before anybody came", n)
	}
	j.visitWindow(booking, false)
	field := providerPrefix + "/artisan/bookings/" + booking + "/visit/"
	code := strings.ReplaceAll(ids.New().String(), "-", "")[:16]
	version := dataOf[domainkit.SupplyVisit](t, buyer.get(path+"/visit")).Version
	buyer.post(path+"/visit", domainkit.SupplyVisitCommand{Action: "AUTHORIZE", Version: version, Code: code}, 200)
	j.request(j.owner, "POST", field+"check-in", fields{"version": version + 1, "code": code}, 200)
	photo := func(kind string) []string {
		return []string{j.workspaceUpload("resident-"+kind+".png", "SERVICE_"+kind, "", "", booking)}
	}
	j.request(j.owner, "POST", field+"start", fields{"version": version + 2, "media_ids": photo("BEFORE"), "detail": "Checked access and isolated pipe"}, 200)
	seen := func() fields {
		t.Helper()
		items := ada.call(200, "GET", visits, nil)["items"].([]any)
		if len(items) != 1 {
			t.Fatalf("visits of the tenant %v", items)
		}
		return items[0].(fields)
	}
	visit := seen()
	if visit["command_id"] != draft.ID.String() || strings.Contains(asText(visit), booking) {
		t.Fatalf("the visit of the tenant %v", visit)
	}
	eve.call(404, "GET", visits, nil)
	ada.call(404, "GET", "/resident-visits/"+tenancy+"?relationship=GUEST", nil)
	ada.call(400, "GET", "/resident-visits/"+tenancy+"?relationship=OWNER", nil)

	// Unsafe work is reported at once and decided by staff.
	complaint := fields{"command_id": draft.ID, "version": visit["version"], "reason": "UNSAFE_WORK", "detail": "The gas line next to the pipe was left open"}
	eve.call(404, "POST", visits, complaint)
	late := fields{"command_id": draft.ID, "version": visit["version"].(float64) + 7, "reason": "UNSAFE_WORK", "detail": "An old page"}
	ada.call(409, "POST", visits, late)
	sent := ada.call(202, "POST", visits, complaint)
	if sent["kind"] != "REPORT" && sent["kind"] != "COMPLAINT" {
		t.Fatalf("complaint %v", sent)
	}
	if list := seen()["complaints"].([]any); len(list) != 1 || list[0].(fields)["reason"] != "UNSAFE_WORK" {
		t.Fatalf("complaints of the tenant %v", list)
	}
	review := fields{"command_id": draft.ID, "version": visit["version"], "detail": "Quick and tidy work in the kitchen", "public_review": fields{"independent_unpaid": true, "dimensions": fields{"quality": 4}}}
	ada.call(404, "POST", visits, review) // not before the work is accepted

	j.request(j.owner, "POST", field+"submit", fields{"version": version + 3, "media_ids": photo("AFTER"), "detail": "Pressure test complete, no active leaks"}, 200)
	done := dataOf[domainkit.SupplyVisit](t, buyer.get(path+"/visit"))
	buyer.post(path+"/visit", domainkit.SupplyVisitCommand{Action: "ACCEPT", Version: done.Version, Digest: done.Report, Detail: "Report reviewed and visit accepted"}, 200)
	review["version"] = seen()["version"]
	eve.call(404, "POST", visits, review)
	ada.call(202, "POST", visits, review)
	if list, _ := seen()["reviews"].([]any); len(list) != 1 {
		t.Fatalf("reviews of the tenant %v", list)
	}
}
