package service

import (
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func (w *world) tender(more obj) obj {
	m := obj{"title": "Design and cost plan for a clinic", "services": []string{"ARCHITECTURAL_DESIGN", "QUANTITY_SURVEYING"}, "jurisdiction": "NG-LA", "scope": "Concept and construction drawings with a priced bill of quantities.", "deliverables": []string{"Drawings", "Bill"}, "confidentiality": "Keep the documents private.",
		"visibility": "PUBLIC", "party_role": "DEVELOPER", "authority_reference": "Board minute 14", "currency": "NGN", "budget_minor": 9000000, "minimum_score": 50, "issuer_name": "Clinic Developers Ltd", "closes_at": w.RT.Now().Add(48 * time.Hour),
		"criteria": []obj{{"code": "METHOD", "label": "Method", "weight_bps": 4000}, {"code": "TEAM", "label": "Team", "weight_bps": 2000}, {"code": "PRICE", "label": "Price", "weight_bps": 4000, "price": true}}}
	for k, v := range more {
		m[k] = v
	}
	return m
}

func bidBody(p *person, version any, service string, amount int, more obj) obj {
	m := obj{"version": version, "lead_id": p.id, "service": service, "arrangement": "JOINT", "amount_minor": amount, "expense_minor": 100000, "proposal": obj{"approach": "We measure first and draw after that.", "program_days": 60}}
	for k, v := range more {
		m[k] = v
	}
	return m
}

func points(digest any, method, team int, more obj) obj {
	m := obj{"digest": digest, "statement": "I have no interest in any bidder.", "scores": []obj{{"code": "METHOD", "points": method, "rationale": "Clear steps"}, {"code": "TEAM", "points": team, "rationale": "Relevant people"}}}
	for k, v := range more {
		m[k] = v
	}
	return m
}

// PS-J36 and PS-J37.
func TestPS27TenderCompetitionAndConsortium(t *testing.T) {
	w := newWorld(t)
	arch, qs, solo, rival := w.signUp("architect"), w.signUp("surveyor"), w.signUp("solo"), w.signUp("rival")
	arch.qualify("ARCHITECT", "NG")
	qs.qualify("QUANTITY_SURVEYOR", "NG")
	solo.qualify("ARCHITECT", "NG")
	rival.qualify("ARCHITECT", "NG")
	firm, _ := arch.firm("Design House Ltd")
	_ = firm
	u := w.customer(platform.BusinessOperationsService)
	u.org = ids.New()
	boss := &customer{w: w, service: u.service, domain: u.domain, id: ids.New(), org: u.org}
	stranger := w.customer(platform.BusinessOperationsService)

	u.refused(422, "INVALID_CRITERIA", "POST", "/tenders", w.tender(obj{"criteria": []obj{{"code": "PRICE", "label": "Price", "weight_bps": 10000, "price": true}}}))
	doc := w.setMedia(ids.New(), obj{"owner_domain": "business-operations", "owner_id": u.id})
	id := u.ok("POST", "/tenders", w.tender(obj{"documents": []obj{{"media_id": doc, "label": "Site plan"}}}))["id"].(string)
	arch.refused(404, "TENDER_NOT_FOUND", "GET", "/tenders/"+id, nil)
	stranger.refused(404, "TENDER_NOT_FOUND", "POST", "/tenders/"+id+"/publish", nil)
	boss.ok("POST", "/tenders/"+id+"/publish", nil)

	// Discovery hides the budget and the documents until registration.
	if l := items(arch.ok("GET", "/tenders?service=QUANTITY_SURVEYING&jurisdiction=NG", nil)); len(l) != 1 || l[0].(map[string]any)["budget_minor"] != nil {
		t.Fatalf("discovery %v", l)
	}
	if n := arch.ok("GET", "/tenders/"+id, nil); len(n["documents"].([]any)) != 0 {
		t.Fatal("documents before confidentiality")
	}
	arch.refused(404, "DOCUMENT_NOT_FOUND", "POST", "/tenders/"+id+"/documents/"+doc.String()+"/download", obj{"purpose": "Prepare a bid"})
	arch.refused(422, "CONFIDENTIALITY_REQUIRED", "POST", "/tenders/"+id+"/register", obj{"service": "ARCHITECTURAL_DESIGN"})
	reg := func(p *person, service string) map[string]any {
		return p.ok("POST", "/tenders/"+id+"/register", obj{"service": service, "accept_confidentiality": true})
	}
	b1 := reg(arch, "ARCHITECTURAL_DESIGN")
	arch.refused(409, "DUPLICATE", "POST", "/tenders/"+id+"/register", obj{"service": "ARCHITECTURAL_DESIGN", "accept_confidentiality": true})
	arch.ok("POST", "/tenders/"+id+"/documents/"+doc.String()+"/download", obj{"purpose": "Prepare a bid"})
	b2 := reg(solo, "ARCHITECTURAL_DESIGN")
	b3 := reg(rival, "ARCHITECTURAL_DESIGN")
	bid := func(b map[string]any) string { return "/bids/" + b["id"].(string) }

	// Questions are anonymous and answers reach everybody.
	q := solo.ok("POST", "/tenders/"+id+"/questions", obj{"body": "How many beds does the clinic have?"})
	d := u.ok("GET", "/tenders/"+id, nil)
	if m := d["messages"].([]any)[0].(map[string]any); m["workspace_id"] != nil || d["registered_bids"] != 3.0 {
		t.Fatalf("issuer view %v", d)
	}
	if l := items(rival.ok("GET", "/tenders/"+id+"/messages", nil)); len(l) != 0 {
		t.Fatal("a question leaked to a competitor")
	}
	u.ok("POST", "/tenders/"+id+"/reply", obj{"message_id": q["id"], "body": "Twenty beds."})
	if l := items(rival.ok("GET", "/tenders/"+id+"/messages", nil)); len(l) != 1 {
		t.Fatalf("answers %v", l)
	}

	// The firm leads a consortium; each partner consents to an exact part.
	b1 = arch.ok("POST", bid(b1)+"/content", bidBody(arch, 1, "ARCHITECTURAL_DESIGN", 8000000, nil))
	arch.refused(409, "SUBCONTRACTING_NOT_ALLOWED", "POST", bid(b1)+"/content", bidBody(arch, 2, "ARCHITECTURAL_DESIGN", 8000000, obj{"arrangement": "SUBCONTRACT"}))
	arch.stepUp()
	arch.refused(409, "SERVICE_NOT_COVERED", "POST", bid(b1)+"/submit", obj{"version": 2})
	part := obj{"workspace_id": qs.workspace(""), "service": "QUANTITY_SURVEYING", "responsibility": "The bill of quantities and cost plan.", "share_minor": 3000000}
	pt := arch.ok("POST", bid(b1)+"/partners", part)
	arch.refused(409, "PARTNER_NOT_ACCEPTED", "POST", bid(b1)+"/submit", obj{"version": 2})
	solo.refused(404, "", "POST", "/bid-invitations/"+pt["id"].(string)+"/answer", obj{"version": 1, "approve": true})
	qs.refused(403, "CONFLICT_BLOCKED", "POST", "/bid-invitations/"+pt["id"].(string)+"/answer", obj{"version": 1, "approve": true, "interests": []obj{{"code": "OWNS_PROPERTY", "detail": "I own the plot"}}})
	qs.ok("POST", "/bid-invitations/"+pt["id"].(string)+"/answer", obj{"version": 1, "approve": true})
	// A partner whose licence was taken away stops the whole bid.
	gone := w.signUp("gone")
	gone.qualify("QUANTITY_SURVEYOR", "NG")
	b3 = rival.ok("POST", bid(b3)+"/content", bidBody(rival, 1, "ARCHITECTURAL_DESIGN", 8000000, nil))
	part["workspace_id"] = gone.workspace("")
	x := rival.ok("POST", bid(b3)+"/partners", part)
	gone.ok("POST", "/bid-invitations/"+x["id"].(string)+"/answer", obj{"version": 1, "approve": true})
	w.exec(`UPDATE credentials SET state='REVOKED',version=version+1 WHERE account_id=$1`, gone.id)
	rival.stepUp()
	rival.refused(403, "BIDDER_NOT_ELIGIBLE", "POST", bid(b3)+"/submit", obj{"version": b3["version"]})
	b1 = arch.ok("POST", bid(b1)+"/submit", obj{"version": 2})
	arch.refused(409, "BID_SUBMITTED", "POST", bid(b1)+"/content", bidBody(arch, 3, "ARCHITECTURAL_DESIGN", 1, nil))
	solo.refused(404, "BID_NOT_FOUND", "POST", bid(b1)+"/withdraw", obj{"version": 3})
	u.refused(409, "BIDS_SEALED", "GET", "/tenders/"+id+"/bids", nil)
	u.refused(409, "STILL_OPEN", "POST", "/tenders/"+id+"/open", nil)
	if s := w.do2(u, "/tenders/"+id); strings.Contains(s, "8000000") {
		t.Fatal("a sealed price leaked")
	}

	// An amendment needs every bid to be confirmed again.
	open := u.ok("GET", "/tenders/"+id, nil)
	change := w.tender(obj{"services": []string{"ARCHITECTURAL_DESIGN"}, "version": open["version"], "closes_at": open["closes_at"]})
	u.refused(422, "REASON_REQUIRED", "POST", "/tenders/"+id+"/terms", change)
	change["note"] = "The bill of quantities is optional now."
	u.ok("POST", "/tenders/"+id+"/terms", change)
	b2 = solo.ok("POST", bid(b2)+"/content", bidBody(solo, 1, "ARCHITECTURAL_DESIGN", 4000000, nil))
	solo.stepUp()
	// PS-J58: 25 submissions at once give one sealed bid.
	sent := counts{}
	path, won := bid(b2)+"/submit", make(chan map[string]any, 25)
	together(25, func(int) {
		r := solo.do("POST", path, obj{"version": 2})
		if sent.add(r.Status); r.Status == 200 {
			won <- r.Data()
		}
	})
	if n := w.scan(`SELECT count(*)::text FROM bid_submissions WHERE bid_id=$1`, b2["id"]); n != "1" || sent.of(200) != 1 || sent.of(409) != 24 {
		t.Fatalf("%s submissions, answers %v", n, sent.m)
	}
	b2 = <-won
	b1 = arch.ok("POST", bid(b1)+"/reopen", obj{"version": b1["version"]})
	b1 = arch.ok("POST", bid(b1)+"/submit", obj{"version": b1["version"]})
	b3 = rival.ok("POST", bid(b3)+"/content", bidBody(rival, 2, "ARCHITECTURAL_DESIGN", 1000000, nil))
	w.now += 49 * time.Hour
	for _, p := range []*person{arch, qs, solo, rival} {
		w.session(p)
	}
	arch.use(b1["workspace_id"].(string))
	rival.stepUp()
	rival.refused(409, "TENDER_CLOSED", "POST", bid(b3)+"/submit", obj{"version": 3})
	arch.refused(409, "TENDER_CLOSED", "POST", bid(b1)+"/withdraw", obj{"version": b1["version"]})
	u.ok("POST", "/tenders/"+id+"/open", nil)

	// Scoring, ranking and one award by a second person.
	u.refused(409, "BID_CHANGED", "POST", bid(b1)+"/score", points(strings.Repeat("0", 64), 90, 90, nil))
	u.refused(403, "CONFLICT_BLOCKED", "POST", bid(b1)+"/score", points(b1["digest"], 90, 90, obj{"conflict_of_interest": true}))
	award := func(b map[string]any, reason string) obj {
		return obj{"bid_id": b["id"], "digest": b["digest"], "reason": reason}
	}
	boss.refused(409, "BID_NOT_RANKED", "POST", "/tenders/"+id+"/award", award(b1, "Best overall value"))
	u.ok("POST", bid(b1)+"/score", points(b1["digest"], 90, 90, nil))
	u.refused(409, "DUPLICATE", "POST", bid(b1)+"/score", points(b1["digest"], 95, 95, nil))
	u.ok("POST", bid(b2)+"/score", points(b2["digest"], 40, 40, nil))
	l := u.ok("GET", "/tenders/"+id+"/bids", nil)["items"].([]any)
	first := l[0].(map[string]any)
	// The cheap bid is below the minimum, so the price is measured without it.
	if len(l) != 2 || first["id"] != b1["id"] || first["total_score"] != "94.00" || first["rank"] != 1.0 || l[1].(map[string]any)["rank"] != 0.0 {
		t.Fatalf("ranking %v", l)
	}
	u.refused(403, "SECOND_PERSON_REQUIRED", "POST", "/tenders/"+id+"/award", award(b1, "Best overall value"))
	boss.refused(409, "BID_NOT_RANKED", "POST", "/tenders/"+id+"/award", award(b2, "We like this one"))
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() { boss.do("POST", "/tenders/"+id+"/award", award(b1, "Best overall value")) })
	}
	wg.Wait()
	boss.ok("POST", "/tenders/"+id+"/award", award(b1, "Best overall value")) // sent again
	if n := w.scan(`SELECT count(*)||':'||count(DISTINCT joint_group)||':'||sum(agreed_minor) FROM service_requests WHERE origin_type='TENDER_AWARD'`); n != "2:1:8000000" {
		t.Fatalf("contracts of the award %s", n)
	}
	if n := w.scan(`SELECT count(*)::text FROM mandates`); n != "0" {
		t.Fatal("an award signed a mandate by itself")
	}
	solo.ok("POST", "/tenders/"+id+"/appeals", obj{"body": "Please explain the score of my method."})
	arch.refused(409, "NOTHING_TO_APPEAL", "POST", "/tenders/"+id+"/appeals", obj{"body": "We would like more."})

	// The winner still checks conflicts and may only quote the awarded price.
	var req string
	for _, x := range items(arch.ok("GET", "/requests", nil)) {
		req = x.(map[string]any)["id"].(string)
	}
	arch.clear(req)
	arch.refused(409, "AWARD_TERMS", "POST", "/requests/"+req+"/quotes", obj{"basis": "FIXED", "lines": []obj{{"code": "ALL", "description": "Everything", "component": "MILESTONE", "amount_minor": 5000001}}, "deliverables": []string{"Drawings"}, "reliance": "The client only.", "ends_on": w.day(60), "valid_days": 5})
	quote := arch.quote(req, 5000000, nil)
	man := boss.ok("POST", "/quotes/"+quote["id"].(string)+"/accept", acceptance(quote))
	arch.stepUp()
	arch.ok("POST", "/mandates/"+man["id"].(string)+"/accept", obj{"terms_digest": man["terms_digest"]})
}

func (w *world) do2(u *customer, path string) string { return string(u.do("GET", path, nil).Raw) }

// PS-J36 and PS-J37. Two envelopes, invitations, a firm as issuer and subcontracting.
func TestPS27FirmIssuerTwoEnvelopesAndSubcontract(t *testing.T) {
	w := newWorld(t)
	head, second, lead, sub, other := w.signUp("head"), w.signUp("second"), w.signUp("lead"), w.signUp("sub"), w.signUp("other")
	_, buyer := head.firm("Buying Practice Ltd")
	head.join(second, buyer, "PRACTICE_LEAD")
	lead.qualify("ARCHITECT", "NG")
	sub.qualify("QUANTITY_SURVEYOR", "NG")
	_, team := lead.firm("Leading Practice Ltd")
	lead.refused(422, "INVITATIONS_REQUIRED", "POST", "/commissions/tenders", w.tender(obj{"visibility": "INVITED"}))
	id := head.ok("POST", "/commissions/tenders", w.tender(obj{"visibility": "INVITED", "invite": []string{team}, "two_envelope": true, "subcontracting": true}))["id"].(string)
	head.refused(409, "SELF_DEALING", "POST", "/commissions/tenders", w.tender(obj{"invite": []string{buyer}}))
	head.ok("POST", "/commissions/tenders/"+id+"/publish", nil)
	other.refused(404, "TENDER_NOT_FOUND", "GET", "/tenders/"+id, nil)
	b := lead.ok("POST", "/tenders/"+id+"/register", obj{"service": "ARCHITECTURAL_DESIGN", "accept_confidentiality": true})
	path := "/bids/" + b["id"].(string)
	lead.ok("POST", path+"/content", bidBody(lead, 1, "ARCHITECTURAL_DESIGN", 6000000, obj{"arrangement": "SUBCONTRACT"}))
	pt := lead.ok("POST", path+"/partners", obj{"workspace_id": sub.workspace(""), "service": "QUANTITY_SURVEYING", "responsibility": "The bill of quantities.", "share_minor": 2000000})
	sub.ok("POST", "/bid-invitations/"+pt["id"].(string)+"/answer", obj{"version": 1, "approve": true})
	lead.stepUp()
	lead.ok("POST", path+"/submit", obj{"version": 2})
	// A partner who leaves takes the sealed bid back.
	sub.ok("POST", "/bid-invitations/"+pt["id"].(string)+"/answer", obj{"version": 2, "approve": false})
	if s := w.scan(`SELECT state FROM bids`); s != "DRAFT" {
		t.Fatalf("bid without its partner is %s", s)
	}
	pt = lead.ok("POST", path+"/partners", obj{"workspace_id": sub.workspace(""), "service": "QUANTITY_SURVEYING", "responsibility": "The bill of quantities.", "share_minor": 2000000})
	sub.ok("POST", "/bid-invitations/"+pt["id"].(string)+"/answer", obj{"version": 1, "approve": true})
	b = lead.ok("POST", path+"/submit", obj{"version": lead.ok("GET", "/tenders/"+id, nil)["bid"].(map[string]any)["version"]})
	w.now += 49 * time.Hour
	w.sweep()
	for _, p := range []*person{head, second, lead, sub} {
		w.session(p)
	}
	head.use(buyer)
	second.use(buyer)
	lead.use(team)
	c := "/commissions"
	head.ok("POST", c+"/tenders/"+id+"/open", nil)
	r := head.ok("GET", c+"/tenders/"+id+"/bids", nil)["items"].([]any)[0].(map[string]any)
	if r["amount_minor"] != nil || r["partners"].([]any)[0].(map[string]any)["share_minor"] != 0.0 {
		t.Fatalf("the price envelope is open: %v", r)
	}
	head.refused(409, "SCORES_MISSING", "POST", c+"/tenders/"+id+"/prices", nil)
	second.ok("POST", c+path+"/score", points(b["digest"], 80, 80, nil))
	head.ok("POST", c+"/tenders/"+id+"/prices", nil)
	win := obj{"bid_id": b["id"], "digest": b["digest"], "reason": "The only admitted bid"}
	second.refused(403, "PERMISSION_DENIED", "POST", c+"/tenders/"+id+"/award", win)
	head.refused(403, "STEP_UP_REQUIRED", "POST", c+"/tenders/"+id+"/award", win)
	head.stepUp()
	head.ok("POST", c+"/tenders/"+id+"/award", win)
	// The leader owes the partner; the issuer has one contract with the leader.
	if n := w.scan(`SELECT string_agg(party_org::text||' '||agreed_minor, ',' ORDER BY agreed_minor) FROM service_requests`); n != team+" 2000000,"+buyer+" 6000000" {
		t.Fatalf("contracts %s", n)
	}
	r = items(lead.ok("GET", c+"/requests", nil))[0].(map[string]any)
	sub.clear(r["id"].(string))
	quote := sub.quote(r["id"].(string), 2000000, obj{"expense_cap_minor": 0})
	man := lead.ok("POST", c+"/quotes/"+quote["id"].(string)+"/accept", acceptance(quote))
	sub.stepUp()
	sub.ok("POST", "/mandates/"+man["id"].(string)+"/accept", obj{"terms_digest": man["terms_digest"]})
	if l := items(lead.ok("GET", c+"/mandates", nil)); len(l) != 1 || l[0].(map[string]any)["state"] != "ACTIVE" {
		t.Fatalf("subcontract %v", l)
	}
	if l := items(head.ok("GET", c+"/mandates", nil)); len(l) != 0 {
		t.Fatal("the subcontract leaked to the issuer")
	}
}
