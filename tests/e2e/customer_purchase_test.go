package e2e

import (
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// cleared has staff read the papers of a purchase, on the buyer's request.
func (s *shopper) cleared(purchase string) {
	t := s.p.t
	t.Helper()
	path := "/acquisitions/" + purchase
	s.call(200, "POST", path+"/sharing-consents", fields{"documents": true, "consent_text_version": "2026-12-purchase-sharing"})
	deed := s.p.upload(s.token, "DOCUMENT", "deed.pdf", "application/pdf", pdf("registered deed"), fields{"document_type": "DEED_OF_ASSIGNMENT"})
	bought := s.call(200, "GET", path, nil)
	bought = s.call(200, "POST", path+"/reviews", fields{"version": bought["version"], "evidence": []ids.ID{deed}})
	var checks []fields
	for _, code := range []string{"HOLDER_IDENTITY", "AUTHORITY_TO_OFFER", "TITLE_DOCUMENT", "DUPLICATES_AND_CONFLICTS"} {
		checks = append(checks, fields{"code": code, "outcome": "SATISFIED", "method": "DOCUMENT_REVIEW", "note": "Read the papers and compared the records."})
	}
	s.p.decides("/purchases/"+purchase+"/decision", fields{"version": bought["version"], "decision": "CLEAR", "reason": "Deed and survey agree with the sale", "checks": checks})
}

// plansWith plans a building on a plot that two people bought. Nothing starts
// without the other buyer, and a helper has no say about money.
func (s *shopper) plansWith(partner *shopper, purchase string) {
	t := s.p.t
	t.Helper()
	project := s.call(201, "POST", "/projects", fields{"acquisition_id": purchase, "title": "Two houses", "kind": "NEW_BUILD", "budget_minor": 10_000_000_00, "starts_on": onDay(0), "ends_on": onDay(200), "brief": fields{"purpose": "A house for each of us", "storeys": 1}})
	path := "/projects/" + idIn(project)
	partner.call(200, "POST", path+"/consents", fields{"plan_version": project["plan_version"], "agree": true})
	plan := fields{"version": s.call(200, "GET", path, nil)["version"], "title": "Two houses and a wall", "kind": "NEW_BUILD", "budget_minor": 12_000_000_00, "starts_on": onDay(0), "ends_on": onDay(220), "brief": fields{"purpose": "A house for each of us", "storeys": 1}}
	stranger := s.p.shopper("hal.looks@buyers.cross")
	stranger.call(404, "PATCH", path+"/brief", plan)
	project = s.call(200, "PATCH", path+"/brief", plan)
	s.call(409, "PATCH", path+"/brief", plan)
	s.call(409, "POST", path+"/start", fields{"version": project["version"]}) // the other buyer agrees again
	partner.call(200, "POST", path+"/consents", fields{"plan_version": project["plan_version"], "agree": true})
	family := s.call(201, "POST", "/groups", fields{"kind": "FAMILY", "name": "Helpers"})["circle"].(fields)
	invite := s.call(201, "POST", "/groups/"+idIn(family)+"/invitations", fields{"name": "Fay", "role": "REPRESENTATIVE", "permissions": []string{"VIEW"}})
	fay := s.p.shopper("fay.helps@buyers.cross")
	fay.call(200, "POST", "/group-invitations/answer", fields{"token": invite["token"], "accept": true})
	var member any
	for _, m := range s.call(200, "GET", "/groups/"+idIn(family), nil)["members"].([]any) {
		if m.(fields)["me"] == false {
			member = m.(fields)["id"]
		}
	}
	fay.call(404, "GET", path, nil)
	s.call(200, "POST", path+"/people", fields{"group_id": family["id"], "member_id": member, "name": "Fay", "permissions": []string{"EVIDENCE"}, "days": 30})
	helped := fay.call(200, "POST", path+"/people/answer", fields{"accept": true})
	fay.call(403, "POST", path+"/cancel", fields{"version": helped["version"], "reason": "I say so"})
	helper := s.call(200, "GET", path, nil)["people"].([]any)[0].(fields)
	s.call(200, "DELETE", path+"/people/"+idIn(helper), nil)
	fay.call(404, "GET", path, nil)
	if v := s.call(200, "POST", path+"/cancel", fields{"version": s.call(200, "GET", path, nil)["version"], "reason": "We build later"}); v["state"] != "CANCELLED" {
		t.Fatalf("project %v", v["state"])
	}
	s.call(200, "DELETE", "/groups/"+idIn(family), nil)
}

// TestCustomerBuyersRealProcess has two people buy one plot together and a
// third person buy another for a company. Partners see what they share and
// nothing private of each other. The company's plot reaches the company and
// nobody's personal workspace. Sellers keep nothing.
func TestCustomerBuyersRealProcess(t *testing.T) {
	if !consolidatePropertyOperations() {
		t.Skip("purchases belong to the consolidated Property Operations service")
	}
	p := startCrossPlatformWithDelivery(t, true, "", true)
	ada, ben, eve := p.shopper("ada.half@buyers.cross"), p.shopper("ben.half@buyers.cross"), p.shopper("eve.looks@buyers.cross")

	// Two people, one plot.
	joint := p.managedListingOf(t, "joint", "SALE", []string{"property.view"}, 0)
	purchase := ada.buys(joint)
	path := "/acquisitions/" + purchase
	group := ada.call(201, "POST", "/groups", fields{"kind": "JOINT_BUYERS", "name": "Our plot"})["circle"].(fields)
	invite := ada.call(201, "POST", "/groups/"+idIn(group)+"/invitations", fields{"name": "Ben", "role": "JOINT_BUYER", "permissions": []string{"VIEW", "SIGN"}})
	ben.call(200, "POST", "/group-invitations/answer", fields{"token": invite["token"], "accept": true})
	var partner any
	for _, m := range ada.call(200, "GET", "/groups/"+idIn(group), nil)["members"].([]any) {
		if m.(fields)["me"] == false {
			partner = m.(fields)["id"]
		}
	}
	if partner == nil {
		t.Fatal("Ben did not join")
	}
	buyers := fields{"version": ada.call(200, "GET", path, nil)["version"], "group_id": group["id"], "buyers": []fields{{"kind": "PERSON", "name": "Ada Half", "share_bps": 6000}, {"kind": "PERSON", "name": "Ben Half", "member_id": partner, "share_bps": 4000}}}
	ada.call(200, "POST", path+"/buyers", buyers)
	ben.call(200, "POST", path+"/answer", fields{"decision": "CONFIRM"})
	for _, s := range []*shopper{ada, ben} {
		other := ada
		if s == ada {
			other = ben
		}
		view := p.as(s.token, "GET", "/api/v1/marketplace"+path, nil)
		if view.status != 200 || strings.Contains(string(view.body), other.email) || strings.Contains(string(view.body), other.account.String()) || strings.Contains(string(view.body), other.id) {
			t.Fatalf("one buyer reads the other: %d %s", view.status, view.body)
		}
	}
	eve.call(404, "GET", path, nil)
	eve.call(404, "GET", path+"/history", nil)
	if n := len(ben.items(path + "/history")); n == 0 {
		t.Fatal("the purchase has no history")
	}
	ada.cleared(purchase)
	ada.plansWith(ben, purchase)

	// Each buyer receives their own share, by their own decision.
	first := ada.opensSpace(p.linker(platform.DomainPropertyOperations, "ada.keeps@buyers.cross"))
	first.receives(p, first.space)
	second := ben.opensSpace(p.linker(platform.DomainPropertyOperations, "ben.keeps@buyers.cross"))
	plot := "/api/v1/owner/properties/" + joint.propertyID.String()
	mustStatus(t, p.as(first.own, "GET", plot, nil), 200)
	mustStatus(t, p.as(second.own, "GET", plot, nil), 404)
	mustStatus(t, p.as(joint.tok, "GET", plot, nil), 404)
	ben.call(200, "POST", path+"/sharing-consents", fields{"consent_text_version": "2026-12-purchase-sharing"})
	second.receives(p, second.space)
	mustStatus(t, p.as(first.own, "GET", plot, nil), 200)
	for _, b := range []buyerSpace{first, second} {
		if n := len(b.candidates(p)); n != 0 {
			t.Fatalf("%d purchases left to receive", n)
		}
	}
	parties := p.as(first.own, "GET", plot, nil)
	for _, secret := range []string{ben.email, "ben.keeps@buyers.cross", ben.account.String()} {
		if strings.Contains(string(parties.body), secret) {
			t.Fatalf("one owner reads the other's contact: %s", parties.body)
		}
	}

	// Somebody is named as the buyer of a plot and says that it is not theirs.
	// The consent to share it can be taken back, and the purchase is held.
	gil := p.shopper("gil.regrets@buyers.cross")
	wrong := "/acquisitions/" + gil.buys(p.managedListingOf(t, "regretted", "SALE", []string{"property.view"}, 0))
	gil.call(200, "POST", wrong+"/sharing-consents", fields{"consent_text_version": "2026-12-purchase-sharing"})
	eve.call(404, "DELETE", wrong+"/sharing-consents", nil)
	gil.call(200, "DELETE", wrong+"/sharing-consents", nil)
	regret := gil.opensSpace(p.linker(platform.DomainPropertyOperations, "gil.keeps@buyers.cross"))
	if n := len(regret.candidates(p)); n != 0 {
		t.Fatalf("%d purchases offered without a consent", n)
	}
	eve.call(404, "POST", wrong+"/disputes", fields{"statement": "Mine"})
	gil.call(200, "POST", wrong+"/disputes", fields{"statement": "I never signed for this plot."})
	if v := gil.call(200, "GET", wrong, nil); v["state"] != "HELD" {
		t.Fatalf("a disputed purchase is %v", v["state"])
	}
	gil.call(409, "POST", wrong+"/disputes", fields{"statement": "I never signed for this plot."})

	// One person buys for a company, which is not that person.
	dee := p.shopper("dee.signs@buyers.cross")
	b := onboardBusinessAs(t, p, "Dee Holdings", "RC-771204")
	b.must(b.owner, "POST", "/branches", fields{"name": "Lagos branch", "timezone": "Africa/Lagos", "currency": "NGN"}, 201)
	single := p.managedListingOf(t, "corporate", "SALE", []string{"property.view"}, 0)
	bought := dee.buys(single)
	mandate := p.upload(dee.token, "DOCUMENT", "resolution.pdf", "application/pdf", pdf("board resolution"), fields{"document_type": "BOARD_RESOLUTION"})
	corporate := []fields{{"kind": "COMPANY", "name": "Dee Holdings Limited", "registration_number": "RC-771204", "share_bps": 10000}}
	version := func() any { t.Helper(); return dee.call(200, "GET", "/acquisitions/"+bought, nil)["version"] }
	if r := p.as(dee.token, "POST", "/api/v1/marketplace/acquisitions/"+bought+"/buyers", fields{"version": version(), "buyers": corporate}); r.status != 400 {
		t.Fatalf("a company without a mandate returned %d %s", r.status, r.body)
	}
	corporate[0]["evidence"] = []ids.ID{mandate}
	dee.call(200, "POST", "/acquisitions/"+bought+"/buyers", fields{"version": version(), "buyers": corporate})
	dee.cleared(bought)
	home := &linker{domain: platform.DomainPropertyOperations, email: b.owner.email, user: b.owner}
	eventually(t, 30*time.Second, "an Ownesto ID for the representative", func() bool {
		own := p.link(home, "GET", "/me/ownesto-id", nil, 200)
		home.id, _ = own["ownesto_id"].(string)
		return own["status"] == "ASSIGNED"
	})
	personal := dee.opensSpace(home)
	if r := personal.start(p, personal.space); r.status != 409 || !strings.Contains(string(r.body), "COMPANY_MISMATCH") {
		t.Fatalf("a company's plot in a personal workspace: %d %s", r.status, r.body)
	}
	office := p.link(home, "POST", "/workspaces/import-origin", fields{"origin": "BUSINESS"}, 200)["id"].(string)
	personal.receives(p, office)
	held := b.must(b.owner, "GET", "/properties", nil, 200)
	if n := strings.Count(string(held.body), `"code":"PUR-`); n != 1 {
		t.Fatalf("the company has %d plots: %s", n, held.body)
	}
	var own []fields
	mustStatus(t, p.as(personal.own, "GET", "/api/v1/owner/properties", nil), 200).data(t, &own)
	if len(own) != 0 {
		t.Fatalf("the representative personally has %v", own)
	}
	stranger := onboardBusinessAs(t, p, "Eve Holdings", "RC-771205")
	if r := stranger.must(stranger.owner, "GET", "/properties", nil, 200); strings.Contains(string(r.body), `"code":"PUR-`) {
		t.Fatalf("another company reads the plot: %s", r.body)
	}
	// The seller keeps their own closed record, and nothing of the company's.
	if kept := p.checked(p.as(single.tok, "GET", "/api/v1/owner/properties/"+single.propertyID.String(), nil), 200); kept["status"] != "ARCHIVED" {
		t.Fatalf("the seller still holds %v", kept["status"])
	}
}
