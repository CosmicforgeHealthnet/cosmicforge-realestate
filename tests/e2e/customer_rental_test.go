package e2e

import (
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// opens publishes one payment policy, as finance staff do through Admin.
func (p *crossEnv) opens(key, contract, product, schedule string, conditions ...string) {
	p.t.Helper()
	finance := serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: ids.New()}
	p.checked(p.signedCall(platform.AdminService, platform.PaymentService, finance, "POST", "/internal/v1/financial-policies", fields{
		"policy_id": ids.New(), "policy_key": key, "version": "e2e-" + strings.ToLower(product), "jurisdiction": "NG", "currency": "NGN", "contract_type": contract, "product": product,
		"effective_from": time.Now().UTC().Add(-time.Hour), "active": true, "approval_ref": "e2e-approval", "cancellation_policy_ref": "e2e-cancellation", "refund_policy_ref": "e2e-refund",
		"dispute_policy_ref": "e2e-dispute", "adjustment_policy_ref": "e2e-adjustment", "release_conditions": conditions,
		"evidence_services": []string{string(platform.IndividualOwnerService)}, "schedules": []string{schedule}}, ids.New().String()), 200)
}

// takes lets the sandbox provider account carry these kinds of payment.
func (p *crossEnv) takes(keys ...string) {
	p.t.Helper()
	for _, env := range []map[string]string{p.apiEnv[platform.PaymentService], p.env[platform.PaymentService]} {
		config := strings.Replace(env["PAYMENT_PROVIDER_CONFIG"], `"MANAGER_FEE"`, `"MANAGER_FEE","`+strings.Join(keys, `","`)+`"`, 1)
		env["PAYMENT_PROVIDER_CONFIG"] = strings.Replace(config, `"max_minor":100000000,`, `"max_minor":100000000000,`, 1)
	}
	p.startAPI(platform.PaymentService)
	p.restartWorker(platform.PaymentService)
}

// seen finds the place of an owner's listing the way every customer does.
func (s *shopper) seen(journey string, m managedListing) (place string, version any) {
	s.p.t.Helper()
	eventually(s.p.t, 60*time.Second, "the listing at Marketplace", func() bool {
		for _, x := range s.items("/properties/search?journey=" + journey + "&limit=60") {
			id := idIn(x.(fields))
			if v := s.call(200, "GET", "/properties/"+id, nil)["property"].(fields); v["listing_id"] == m.listingID.String() {
				place, version = id, v["version"]
				return true
			}
		}
		return false
	})
	return place, version
}

// matter waits for one of the customer's matters in a state.
func (s *shopper) matter(family, kind string, states ...string) (found fields) {
	s.p.t.Helper()
	eventually(s.p.t, 60*time.Second, "a "+kind+" in "+strings.Join(states, " or "), func() bool {
		for _, x := range s.items("/transactions?limit=60&family=" + family) {
			if v := x.(fields); v["kind"] == kind && (len(states) == 0 || slices.Contains(states, v["state"].(string))) {
				found = v
				return true
			}
		}
		return false
	})
	return found
}

// answers does what next_actions names, on the version that was read.
func (s *shopper) answers(v fields, action string, more fields) {
	s.p.t.Helper()
	body := fields{"action": action, "version": v["version"]}
	for k, x := range more {
		body[k] = x
	}
	s.call(200, "POST", "/transactions/"+idIn(v)+"/actions", body)
}

// proves has the customer's identity checked.
func (s *shopper) proves() {
	t := s.p.t
	t.Helper()
	card := s.p.upload(s.token, "VERIFICATION_DOCUMENT", "passport.pdf", "application/pdf", pdf("passport"), fields{"document_type": "PASSPORT", "access_classification": "DOMAIN_RESTRICTED"})
	s.call(202, "POST", "/trust-passport/checks", fields{"kind": "IDENTITY", "document_type": "PASSPORT", "title": "Passport", "consent": true, "evidence": []fields{{"media_id": card, "kind": "ID_DOCUMENT_FRONT"}}})
	eventually(t, 90*time.Second, "a checked identity", func() bool {
		for _, x := range s.items("/trust-passport") {
			if v := x.(fields); v["kind"] == "IDENTITY" && v["state"] == "VERIFIED" {
				return true
			}
		}
		return false
	})
}

// opened opens the payment page of a bill and gives the provider's reference.
func (s *shopper) opened(matter, step string) (ref string, bill fields) {
	t := s.p.t
	t.Helper()
	path := "/transactions/" + matter + "/payment"
	query, body := "", fields{}
	if step != "" {
		query, body["step_id"] = "?step_id="+url.QueryEscape(step), step
	}
	bill = s.call(200, "GET", path+query, nil)
	if bill["payable"] != true || bill["payment_state"] != "NOT_STARTED" {
		t.Fatalf("bill %v", bill)
	}
	body["amount_minor"] = bill["amount_minor"].(float64) - 1
	s.call(409, "POST", path, body)
	body["amount_minor"] = bill["amount_minor"]
	first := s.call(200, "POST", path, body)
	again := s.call(200, "POST", path, body)
	link, _ := first["checkout_url"].(string)
	if link == "" || again["checkout_url"] != link || first["payment_state"] != "OPEN" {
		t.Fatalf("one bill has one payment: %v then %v", first, again)
	}
	return strings.TrimPrefix(link, "https://checkout.paystack.test/"), bill
}

// retried lets the provider refuse the first payment of a bill. The same
// bill is then paid on a new page, and the refused payment stays on record.
func (s *shopper) retried(matter, ref string) string {
	p, t := s.p, s.p.t
	t.Helper()
	if !p.paystack.pay(ref, "failed") {
		t.Fatalf("the provider has no charge %s", ref)
	}
	if r := p.paystack.webhook(t, p.gateway, p.providerAccount, "charge.failed", ref); r.status >= 300 {
		t.Fatalf("notice of the provider: %d %s", r.status, r.body)
	}
	path := "/transactions/" + matter + "/payment"
	var bill fields
	eventually(t, 150*time.Second, "the payment failed", func() bool {
		bill = s.call(200, "GET", path, nil)
		return bill["payment_state"] == "FAILED"
	})
	if bill["payable"] != true {
		t.Fatalf("a refused payment ends the bill: %v", bill)
	}
	next := s.call(200, "POST", path, fields{"amount_minor": bill["amount_minor"]})
	link, _ := next["checkout_url"].(string)
	again := strings.TrimPrefix(link, "https://checkout.paystack.test/")
	if again == "" || again == ref || next["payment_state"] != "OPEN" || s.call(200, "POST", path, fields{"amount_minor": bill["amount_minor"]})["checkout_url"] != link {
		t.Fatalf("second payment %v", next)
	}
	return again
}

// onlyOne is the single entry of a list that the owner reads. A customer
// never sees the owner's own identifiers.
func (p *crossEnv) onlyOne(m managedListing, path string) string {
	p.t.Helper()
	var all []fields
	mustStatus(p.t, p.as(m.tok, "GET", "/api/v1/owner"+path, nil), 200).data(p.t, &all)
	if len(all) != 1 {
		p.t.Fatalf("%s lists %v", path, all)
	}
	return idIn(all[0])
}

// receives lets the provider take the money and finance settle it. online
// says whether the provider's notice arrives. Without it Payment asks the
// provider itself.
func (p *crossEnv) receives(ref string, online bool) {
	t := p.t
	t.Helper()
	if !p.paystack.pay(ref, "success") {
		t.Fatalf("the provider has no charge %s", ref)
	}
	if online {
		for range 2 {
			if r := p.paystack.webhook(t, p.gateway, p.providerAccount, "charge.success", ref); r.status >= 300 {
				t.Fatalf("notice of the provider: %d %s", r.status, r.body)
			}
		}
	}
	intent := strings.TrimPrefix(ref, "cf-")
	finance := serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: ids.New()}
	settled := fields{"intent_id": intent, "settlement_ref": p.paystack.settle(ref), "cash_evidence_ref": "bank-" + intent, "approvers": []string{"finance-a", "finance-b"}}
	eventually(t, 150*time.Second, "Payment verified "+ref, func() bool {
		return p.signedCall(platform.AdminService, platform.PaymentService, finance, "POST", "/internal/v1/transaction-funding", settled, ids.New().String()).status == 200
	})
}

// TestCustomerRentalRealProcess is a customer who finds a home, visits it,
// applies, signs, pays the deposit and the first rent, moves in, has
// something repaired, and leaves. The customer uses only Marketplace; the
// owner and the manager use only Property Operations.
func TestCustomerRentalRealProcess(t *testing.T) {
	if !consolidatePropertyOperations() {
		t.Skip("bills belong to the consolidated Property Operations service")
	}
	p := startCrossPlatformWithDelivery(t, true, "", true)
	for _, env := range []map[string]string{p.apiEnv[platform.PaymentService], p.env[platform.PaymentService]} {
		env["PAYMENT_PROVIDER_CONFIG"] = originalInstrumentRefundConfig(p.paystack, env["PAYMENT_PROVIDER_CONFIG"], "test-only-deposits")
	}
	p.takes("RESIDENTIAL_INITIAL", "RESIDENTIAL_DEPOSIT")
	p.opens("RESIDENTIAL_INITIAL", "RESIDENTIAL_LEASE", "RENT", "ANNUAL", "SIGNED_AGREEMENT")
	p.opens("RESIDENTIAL_DEPOSIT", "RESIDENTIAL_LEASE", "SECURITY_DEPOSIT", "ONE_TIME", "MOVE_OUT", "APPROVED_CLAIM", "DISPUTE_DECISION")
	admin := serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: ids.New()}
	ada, eve := p.shopper("ada.rents@home.cross"), p.shopper("eve.looks@home.cross")
	// Eve invited Ada. Both get points when Ada's first lease runs.
	programme := p.staffAt(ids.New(), 201, "POST", "/rewards/programmes", fields{"kind": "REFERRAL", "title": "Bring a friend", "terms": "Paid once after the other side confirmed the first deal.", "points": 100, "newcomer_points": 20, "yearly_limit": 5, "benefit": "A month of free alerts", "benefit_points": 90,
		"starts_at": time.Now().UTC().Add(-time.Hour), "ends_at": time.Now().UTC().AddDate(0, 1, 0)})
	ada.call(201, "POST", "/rewards/referrals", fields{"code": eve.call(200, "POST", "/rewards/referral-code", fields{})["referral_code"]})
	home, adopt := p.managedListingIdentity(t, "home", "RENT_LONG_TERM", []string{"property.view", "tenancy.manage"}, 0)
	owner := func(path string, body any) fields { t.Helper(); return p.ownerCommand(home.tok, path, body) }
	place, placeVersion := ada.seen("RENT", home)
	eve.looksAround(place)

	// A visit at a time that the owner opened. The code to get in is Ada's.
	start := time.Now().UTC().Add(48 * time.Hour).Truncate(time.Hour)
	slot := p.checked(p.as(home.tok, "POST", "/api/v1/owner/viewing-slots", fields{"listing_id": home.listingID, "starts_at": start, "ends_at": start.Add(time.Hour), "mode": "PHYSICAL", "capacity": 1}), 201)
	open := ada.call(200, "GET", "/properties/"+place+"/viewing-slots", nil)
	if open["slots"] == nil || len(open["slots"].([]any)) != 1 {
		t.Fatalf("open times %v", open)
	}
	ada.call(201, "POST", "/viewings", fields{"property_id": place, "mode": "PHYSICAL", "slot_id": slot["id"]})
	visit := ada.matter("VIEWING", "viewing")
	visitID := p.onlyOne(home, "/viewings?property_id="+home.propertyID.String())
	owner("/viewings/"+visitID+"/approve", nil)
	way := ada.call(200, "GET", "/transactions/"+idIn(visit)+"/access", nil)
	eve.call(404, "GET", "/transactions/"+idIn(visit)+"/access", nil)
	owner("/viewings/"+visitID+"/check-in", fields{"access_code": way["access_code"]})
	owner("/viewings/"+visitID+"/outcome", fields{"outcome": "COMPLETED", "rating": 5})

	// The application, the offer and the lease.
	draft := ada.call(201, "POST", "/applications", fields{"property_id": place, "content": fields{"desired_move_in": onDay(0), "term_months": 12, "occupants": 1, "tenancy_type": "RESIDENTIAL_LONG_TERM", "statement": "A quiet home near work",
		"applicants": []fields{{"role": "PRIMARY", "display_name": "Ada Rents", "employment_status": "EMPLOYED"}}}})
	eve.call(404, "GET", "/applications/"+idIn(draft), nil)
	ada.call(200, "POST", "/applications/"+idIn(draft)+"/submit", fields{"version": draft["version"], "property_version": placeVersion, "consent": true})
	ada.matter("APPLICATION", "application")
	application := p.onlyOne(home, "/applications?property_id="+home.propertyID.String())
	owner("/applications/"+application+"/decision", fields{"decision": "APPROVED"})
	offer := p.checked(p.as(home.tok, "POST", "/api/v1/owner/applications/"+application+"/offer", fields{"start_date": onDay(0), "term_months": 12}), 201)
	owner("/offers/"+idIn(offer)+"/send", nil)
	ada.answers(ada.matter("RENTAL_OFFER", "offer", "SENT"), "ACCEPT", nil)
	var drafts []fields
	mustStatus(t, p.as(home.tok, "GET", "/api/v1/owner/agreements?property_id="+home.propertyID.String(), nil), 200).data(t, &drafts)
	if len(drafts) != 1 {
		t.Fatalf("agreements %v", drafts)
	}
	lease := drafts[0]
	paper := "/agreements/" + idIn(lease)
	deed := p.platformEnv.upload(t, home.tok, "DOCUMENT", "application/pdf", "DEED_OF_ASSIGNMENT", pdf("signed lease"))
	template := p.checked(p.actor(platform.AdminService, admin, "POST", "/admin/agreement-templates", fields{"code": "TEST_CUSTOMER_RENT", "country": "NG", "agreement_kind": "RESIDENTIAL_LEASE", "title": "TEST fixture, not legally approved", "document_media_id": deed, "clauses": []any{}}), 201)
	terms := lease["current_version"].(fields)["terms"].(fields)
	terms["rent_collection"], terms["deposit_handling"] = "PLATFORM", "PLATFORM"
	p.checked(p.ifMatch(home.tok, "PATCH", "/api/v1/owner"+paper, versionOf(lease), fields{"terms": terms, "template_id": idIn(template), "document_media_id": deed}), 200)
	owner(paper+"/submit-review", nil)
	owner(paper+"/send-for-signature", fields{"method": "OFFLINE"})
	lease = p.checked(p.as(home.tok, "GET", "/api/v1/owner"+paper, nil), 200)
	for _, x := range lease["participants"].([]any) {
		owner(paper+"/signatures", fields{"participant_id": idIn(x.(fields)), "evidence_media_id": deed, "signed_at": time.Now().UTC()})
	}
	ada.answers(ada.matter("AGREEMENT", "agreement"), "CONFIRM_SIGNATURE", nil)
	tenancy := owner(paper+"/activate", nil)["tenancy_id"].(string)

	// The deposit stays Ada's, so Payment has to know who Ada is.
	deposit := ada.matter("DEPOSIT", "deposit", "REQUIRED")
	if deposit["next_actions"].([]any)[0] != "PAY" {
		t.Fatalf("deposit %v", deposit)
	}
	bill := "/transactions/" + idIn(deposit) + "/payment"
	eve.call(404, "GET", bill, nil)
	eve.call(404, "POST", bill, fields{"amount_minor": deposit["amount_minor"]})
	ada.call(409, "POST", bill, fields{"amount_minor": deposit["amount_minor"]})
	ada.proves()
	ref, shown := ada.opened(idIn(deposit), "")
	if shown["deposit_minor"] != shown["amount_minor"] || shown["amount_minor"] != 50000000.0 {
		t.Fatalf("deposit bill %v", shown)
	}
	ref = ada.retried(idIn(deposit), ref)
	p.receives(ref, true)
	ada.matter("DEPOSIT", "deposit", "HELD")
	held := ref

	// Ada pays the rent and loses the connection. No notice of the provider
	// arrives. Payment asks the provider, and nothing is charged twice.
	rent := ada.matter("RENT", "rent_obligation", "SCHEDULED", "DUE", "OVERDUE")
	ref, shown = ada.opened(idIn(rent), "")
	if shown["amount_minor"] != 360000000.0 || shown["deposit_minor"] != 0.0 {
		t.Fatalf("rent bill %v", shown)
	}
	ref = ada.retried(idIn(rent), ref)
	if b := ada.call(200, "GET", "/transactions/"+idIn(rent)+"/payment", nil); b["payment_state"] != "OPEN" {
		t.Fatalf("a bill is paid when Payment says so: %v", b)
	}
	p.receives(ref, false)
	paid := ada.matter("RENT", "rent_obligation", "PAID")
	if len(paid["next_actions"].([]any)) != 0 {
		t.Fatalf("a paid rent asks for %v", paid["next_actions"])
	}
	after := ada.call(200, "GET", "/transactions/"+idIn(rent)+"/payment", nil)
	if after["payment_state"] != "RECEIVED" || after["payable"] != false {
		t.Fatalf("bill after payment %v", after)
	}
	ada.call(409, "POST", "/transactions/"+idIn(rent)+"/payment", fields{"amount_minor": shown["amount_minor"]})
	var charges, lines int
	if err := p.paymentDB.Pool.QueryRow(t.Context(), `SELECT count(DISTINCT i.intent_id),count(l.line_id) FROM payment_intents i JOIN locked_quotes q ON q.quote_id=i.locked_quote_id JOIN allocation_snapshots a ON a.intent_id=i.intent_id JOIN allocation_lines l ON l.allocation_id=a.allocation_id WHERE q.business_ref LIKE 'rent_obligation:%'`).Scan(&charges, &lines); err != nil || charges != 1 || lines != 1 {
		t.Fatalf("%d charges and %d parts for one rent: %v", charges, lines, err)
	}

	// Living there: the handover of the home, a repair, and no way to close
	// the account while the lease runs.
	photo := p.platformEnv.upload(t, home.tok, "DOCUMENT", "application/pdf", "DEED_OF_ASSIGNMENT", pdf("entry"))
	stay := "/tenancies/" + tenancy
	owner(stay+"/move-in", nil)
	owner(stay+"/move-in-checklist/items", fields{"items": []fields{{"room": "Entry", "item": "Door", "condition": "GOOD", "media_ids": []ids.ID{photo}}}})
	owner(stay+"/move-in-checklist/submit", nil)
	ada.answers(ada.matter("MOVE_IN", "move_in_checklist", "SUBMITTED"), "ACKNOWLEDGE", nil)
	ada.answers(ada.matter("TENANCY", "tenancy", "ACTIVE"), "REPORT_PROBLEM", fields{"option": "PLUMBING", "statement": "Water runs under the kitchen sink"})
	var repairs []fields
	mustStatus(t, p.as(home.tok, "GET", "/api/v1/owner/maintenance?property_id="+home.propertyID.String(), nil), 200).data(t, &repairs)
	if len(repairs) != 1 {
		t.Fatalf("repairs of the owner %v", repairs)
	}
	space := adopt()
	ada.livesThere(space, idIn(ada.matter("TENANCY", "tenancy", "ACTIVE")), eve)
	ada.runsTheHome(home, space, idIn(ada.matter("TENANCY", "tenancy", "ACTIVE")), tenancy, eve)
	use := fields{"programme_id": idIn(programme)}
	eventually(t, 2*time.Minute, "the points of the invitation", func() bool { return eve.call(200, "GET", "/rewards", nil)["balance"] == 100.0 })
	ada.call(409, "POST", "/rewards/uses", use)
	if v := eve.call(201, "POST", "/rewards/uses", use); v["balance"] != 10.0 {
		t.Fatalf("points after the use %v", v)
	}
	eve.call(409, "POST", "/rewards/uses", use)
	ada.stepUp()
	ada.call(409, "POST", "/account-closure-requests", fields{"reason": "Moving away", "confirm": "CLOSE_MY_ACCOUNT"})

	// Ada gives notice, leaves, and the deposit comes up for its return.
	ada.answers(ada.matter("TENANCY", "tenancy", "ACTIVE"), "GIVE_NOTICE", fields{"statement": "I move to another city", "ends_on": onDay(0)})
	ada.matter("NOTICE", "notice")
	owner(stay+"/move-out", fields{"action": "START", "move_out_date": onDay(0), "notice_id": p.onlyOne(home, stay+"/notices")})
	owner(stay+"/move-out-checklist/items", fields{"items": []fields{{"room": "Entry", "item": "Door", "condition": "GOOD", "media_ids": []ids.ID{photo}}}})
	owner(stay+"/move-out-checklist/submit", nil)
	ada.answers(ada.matter("MOVE_OUT", "move_out_checklist", "SUBMITTED"), "ACKNOWLEDGE", nil)
	for _, step := range []string{"COMPLETE_INSPECTION", "KEYS_RETURNED"} {
		owner(stay+"/move-out", fields{"action": step})
	}
	// The lease does not end over the deposit: it goes back in full first.
	owner(stay+"/deposit/settlement", fields{"deductions": []fields{}})
	end := fields{"action": "COMPLETE", "return_to_market": true}
	if r := p.as(home.tok, "POST", "/api/v1/owner"+stay+"/move-out", end); r.status != 422 {
		t.Fatalf("a lease ended with the deposit open: %d %s", r.status, r.body)
	}
	p.returns(home.tok, ada, held)
	ada.matter("DEPOSIT", "deposit", "RELEASED")
	if b := ada.call(200, "GET", bill, nil); b["refunded_minor"] != 50000000.0 {
		t.Fatalf("the returned deposit reads %v", b)
	}
	owner(stay+"/move-out", end)
	ada.matter("TENANCY", "tenancy", "ENDED")
	if n := len(eve.items("/transactions?family=TENANCY")); n != 0 {
		t.Fatalf("a stranger reads %d matters of the lease", n)
	}
	ada.readsEverything()
	eve.readsEverything()
}
