package e2e

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// TestCustomerStayRealProcess is a short stay from the search to the review.
// Two customers want the same nights and one gets them. A second stay is
// paid, cancelled and refunded the way it was paid.
func TestCustomerStayRealProcess(t *testing.T) {
	if !consolidatePropertyOperations() {
		t.Skip("bills belong to the consolidated Property Operations service")
	}
	p := startCrossPlatformWithDelivery(t, true, "", true)
	for _, env := range []map[string]string{p.apiEnv[platform.PaymentService], p.env[platform.PaymentService]} {
		env["PAYMENT_PROVIDER_CONFIG"] = originalInstrumentRefundConfig(p.paystack, env["PAYMENT_PROVIDER_CONFIG"], "test-only-stays")
	}
	p.takes("RESIDENTIAL_INITIAL")
	p.opens("SHORT_LET", "SHORTLET_BOOKING", "ACCOMMODATION", "ONE_TIME", "CHECK_IN", "STAY_COMPLETE", "CHECK_OUT")
	home, adopt := p.managedListingIdentity(t, "stay", "SHORT_LET", []string{"property.view", "shortlet.manage", "shortlet.bookings"}, 0)
	settings := "/api/v1/owner/listings/" + home.listingID.String() + "/shortlet/settings"
	p.checked(p.ifMatch(home.tok, "PUT", settings, 0, fields{"max_guests": 2, "min_nights": 1, "max_nights": 30, "check_in_time": "00:00", "check_out_time": "11:00", "instant_book": true,
		"guest_verification_required": false, "payment_collection": "PLATFORM", "cancellation_policy": "FLEXIBLE", "turnover_buffer_days": 1}), 200)
	guests := []*shopper{p.shopper("ada.stays@home.cross"), p.shopper("eve.stays@home.cross")}
	place, _ := guests[0].seen("SHORT_LET", home)
	if place == "" {
		t.Fatal("no place to stay")
	}

	today := p.propertyLocalNow(home.tok, home.propertyID)
	quoted := func(s *shopper, from time.Time) fields {
		t.Helper()
		return s.call(201, "POST", "/personal/shortlets/quote", fields{"listing_id": home.listingID, "check_in": from.Format(time.DateOnly), "check_out": from.AddDate(0, 0, 1).Format(time.DateOnly), "guests": 1})
	}
	// Both hold a price for tonight and book at the same moment.
	quotes := []fields{quoted(guests[0], today), quoted(guests[1], today)}
	guests[1].call(404, "POST", "/personal/shortlets/bookings", fields{"quote_id": quotes[0]["quote_id"]})
	var both sync.WaitGroup
	answers := make([]response, 2)
	for i, s := range guests {
		both.Go(func() {
			answers[i] = p.as(s.token, "POST", "/api/v1/marketplace/personal/shortlets/bookings", fields{"quote_id": quotes[i]["quote_id"]})
		})
	}
	both.Wait()
	winner := 0
	if answers[1].status == 201 {
		winner = 1
	}
	if answers[winner].status != 201 || answers[1-winner].status != 409 {
		t.Fatalf("one night went to %d and %d: %s %s", answers[0].status, answers[1].status, answers[0].body, answers[1].body)
	}
	ada, eve := guests[winner], guests[1-winner]

	// Ada pays, comes, leaves and says how it was.
	stay := ada.matter("STAY", "shortlet", "PENDING_PAYMENT")
	eve.call(404, "GET", "/transactions/"+idIn(stay)+"/payment", nil)
	early := p.as(ada.token, "POST", "/api/v1/marketplace/place-reviews", fields{"record_id": stay["id"], "overall": 5, "body": "Lovely"})
	if early.status != 409 {
		t.Fatalf("a review before the stay returned %d %s", early.status, early.body)
	}
	ref, bill := ada.opened(idIn(stay), "")
	if bill["amount_minor"] != 5000000.0 {
		t.Fatalf("bill of the stay %v", bill)
	}
	p.receives(ref, true)
	ada.matter("STAY", "shortlet", "CONFIRMED")
	moved := func(id string, action string) fields {
		t.Helper()
		b := p.checked(p.as(home.tok, "GET", "/api/v1/owner/shortlet/bookings/"+id, nil), 200)
		return p.checked(p.ifMatch(home.tok, "PATCH", "/api/v1/owner/shortlet/bookings/"+id, versionOf(b), fields{"action": action}), 200)
	}
	var bookings []fields
	mustStatus(t, p.as(home.tok, "GET", "/api/v1/owner/shortlet/bookings?listing_id="+home.listingID.String(), nil), 200).data(t, &bookings)
	if len(bookings) != 1 {
		t.Fatalf("bookings of the owner %v", bookings)
	}
	moved(idIn(bookings[0]), "CHECK_IN")
	ada.matter("STAY", "shortlet", "CHECKED_IN")
	moved(idIn(bookings[0]), "CHECK_OUT")
	left := ada.matter("STAY", "shortlet", "CHECKED_OUT", "COMPLETED")
	eve.call(404, "POST", "/place-reviews", fields{"record_id": left["id"], "overall": 1, "body": "I was never there"})
	ada.call(201, "POST", "/place-reviews", fields{"record_id": left["id"], "overall": 5, "cleanliness": 4, "body": "Quiet and clean"})
	if said := eve.items("/properties/" + place + "/reviews"); len(said) != 1 || said[0].(fields)["overall"] != 5.0 {
		t.Fatalf("reviews of the place %v", said)
	}

	// The holder calls the review wrong, staff take it down, Ada appeals and
	// somebody else decides.
	space := adopt()
	desk := "/api/v1/property-operations/workspaces/" + space.workspace.String() + "/customer-reviews"
	said := list(p.checked(p.as(space.access, "GET", desk+"?property_id="+space.property.String(), nil), 200))[0].(fields)
	said = p.checked(p.as(space.access, "POST", desk+"/"+idIn(said)+"/answer", fields{"version": said["version"], "action": "CHALLENGE", "reason": "FACTUALLY_WRONG", "text": "The place was never that quiet."}), 200)
	first, second := ids.New(), ids.New()
	said = p.asStaff(first, "POST", "/reviews/"+idIn(said)+"/decision", fields{"version": said["version"], "decision": "REMOVE", "reason": "It looks like another place."}, 200)
	if n := len(eve.items("/properties/" + place + "/reviews")); n != 0 {
		t.Fatalf("%d reviews after the removal", n)
	}
	appeal := fields{"version": said["version"], "statement": "I stayed there and it was quiet."}
	eve.call(404, "POST", "/place-reviews/"+idIn(said)+"/appeal", appeal)
	said = ada.call(200, "POST", "/place-reviews/"+idIn(said)+"/appeal", appeal)
	if said["state"] != "APPEALED" {
		t.Fatalf("appeal %v", said)
	}
	keep := fields{"version": said["version"], "decision": "KEEP", "reason": "The booking shows that they stayed there."}
	p.asStaff(first, "POST", "/reviews/"+idIn(said)+"/decision", keep, 403)
	p.asStaff(second, "POST", "/reviews/"+idIn(said)+"/decision", keep, 200)
	if n := len(eve.items("/properties/" + place + "/reviews")); n != 1 {
		t.Fatalf("%d reviews after the appeal", n)
	}

	// Eve books other nights, pays and cancels in time. The refund is
	// decided by people and returns to the way Eve paid.
	eve.call(201, "POST", "/personal/shortlets/bookings", fields{"quote_id": quoted(eve, today.AddDate(0, 0, 12))["quote_id"]})
	other := eve.matter("STAY", "shortlet", "PENDING_PAYMENT")
	ref, _ = eve.opened(idIn(other), "")
	p.receives(ref, true)
	eve.stepUp()
	eve.answers(eve.matter("STAY", "shortlet", "CONFIRMED"), "CANCEL", nil)
	gone := eve.matter("STAY", "shortlet", "CANCELLED")
	paid := "/transactions/" + idIn(gone) + "/payment"
	if b := eve.call(200, "GET", paid, nil); b["payment_state"] != "RECEIVED" || b["refunded_minor"] != 0.0 {
		t.Fatalf("before the refund %v", b)
	}
	p.returns(home.tok, eve, ref)
	eventually(t, 30*time.Second, "the refund on Eve's bill", func() bool {
		return eve.call(200, "GET", paid, nil)["refunded_minor"] == 5000000.0
	})
	ada.call(404, "GET", paid, nil)
}

// returns has people decide the refund of a cancelled stay, or of a deposit,
// and the provider return the money to the instrument that paid.
func (p *crossEnv) returns(owner string, guest *shopper, ref string) {
	t := p.t
	t.Helper()
	var business, line string
	var amount int64
	if err := p.paymentDB.Pool.QueryRow(t.Context(), `SELECT q.business_ref,l.line_id::text,l.amount_minor FROM payment_intents i JOIN locked_quotes q ON q.quote_id=i.locked_quote_id
 JOIN allocation_snapshots a ON a.intent_id=i.intent_id JOIN allocation_lines l ON l.allocation_id=a.allocation_id WHERE i.intent_id=$1`, ref[len("cf-"):]).Scan(&business, &line, &amount); err != nil {
		t.Fatal(err)
	}
	kind, record, _ := strings.Cut(business, ":")
	version := "1"
	if kind == "shortlet_booking" {
		view := p.checked(p.as(owner, "GET", "/api/v1/owner/shortlet/bookings/"+record, nil), 200)
		if view["refund_due_minor"] != float64(amount) {
			t.Fatalf("a cancelled stay owes %v", view["refund_due_minor"])
		}
		version = fmt.Sprint(view["version"])
	}
	finance := serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: ids.New()}
	admin := func(path string, body any) fields {
		t.Helper()
		return p.checked(p.signedCall(platform.AdminService, platform.PaymentService, finance, "POST", "/internal/v1/"+path, body, ids.New().String()), 200)
	}
	admin("remedy-policies", fields{"policy_id": p.policyOf(ref), "approval_ref": "test-stay-review", "claim_seconds": 3600, "challenge_seconds": 3600, "review_seconds": 3600, "refund_seconds": 3600, "escalation_seconds": 3600,
		"reserve_extension_seconds": 3600, "notice_seconds": 3600, "cooling_seconds": 60, "dual_above_minor": 1, "allow_uncontested": true, "refund_strategies": []string{"ORIGINAL_INSTRUMENT"}, "evidence_services": []string{string(platform.IndividualOwnerService)}})
	holder := serviceauth.Delegation{ActorDomain: platform.DomainIndividualOwner, ActorID: ids.MustParse(p.checked(p.as(owner, "GET", "/api/v1/owner/me", nil), 200)["account_id"].(string))}
	evidence, matter, party := ids.New(), ids.New(), "marketplace:"+guest.account.String()
	p.checked(p.signedCall(platform.IndividualOwnerService, platform.PaymentService, holder, "POST", "/internal/v1/remedy-evidence", fields{"evidence_id": evidence, "business_ref": business, "reference": "returned:" + record, "version": version,
		"actor_ref": party, "hash_ref": fmt.Sprintf("%x", sha256.Sum256([]byte(business+":"+ref))), "observed_at": time.Now().Add(-time.Second), "expires_at": time.Now().Add(time.Hour)}, ids.New().String()), 200)
	at := "/api/v1/owner/financial-business/" + record
	authority := business + ":owner-decision"
	p.checked(p.as(owner, "POST", at+"/cases", fields{"business_type": kind, "case_id": matter, "line_id": line, "kind": "REFUND_REVIEW", "contested_minor": amount, "reason_ref": "returned-to-customer", "evidence_ids": []ids.ID{evidence}}), 200)
	admin("financial-case-facts", fields{"case_id": matter, "fact_id": ids.New(), "kind": "REVIEW", "actor_ref": "reviewer", "authority_ref": authority, "reason_ref": "checked", "evidence_ids": []ids.ID{evidence}})
	admin("financial-case-decisions", fields{"case_id": matter, "fact_id": ids.New(), "kind": "DECISION", "actor_ref": "decision-maker", "authority_ref": authority, "reason_ref": "return-payer", "evidence_ids": []ids.ID{evidence},
		"outcome": "RETURN_TO_PAYER", "reviewer_ref": "reviewer", "executor_ref": "executor", "approvers": []string{"approver-a", "approver-b"}})
	refund := "refunds/" + admin("refunds", fields{"case_id": matter, "line_id": line, "amount_minor": amount, "destination_strategy": "ORIGINAL_INSTRUMENT", "authority_ref": authority, "approvers": []string{"approver-a", "approver-b"}, "evidence_ids": []ids.ID{evidence}})["refund_id"].(string)
	admin(refund+"/submit", nil)
	if s := admin(refund+"/resolve", nil)["state"]; s != "CONFIRMED_REFUNDED" {
		t.Fatalf("refund %v", s)
	}
}

func (p *crossEnv) policyOf(ref string) (policy string) {
	p.t.Helper()
	if err := p.paymentDB.Pool.QueryRow(p.t.Context(), `SELECT q.policy_id::text FROM payment_intents i JOIN locked_quotes q ON q.quote_id=i.locked_quote_id WHERE i.intent_id=$1`, ref[len("cf-"):]).Scan(&policy); err != nil {
		p.t.Fatal(err)
	}
	return policy
}
