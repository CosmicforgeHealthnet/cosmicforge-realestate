package e2e

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// client is a shopper at the professional-services pages of Marketplace.
func (s *shopper) client() *member {
	return &member{p: s.p, token: s.token, base: "/api/v1/marketplace/professional-services/client", id: s.account}
}

// hires ends with an active mandate for a published service.
func (u *member) hires(e *expert, offering, service, role string, more fields) string {
	u.p.t.Helper()
	q := e.quote(u.request(offering, service, role, more), 5000000)
	return e.begins(u.ok("POST", "/quotes/"+idIn(q)+"/accept", accepts(q)))
}

// shares attaches a document that the client may open.
func (e *expert) shares(mandate, category, label string) string {
	e.p.t.Helper()
	doc := e.p.upload(e.token, "DOCUMENT", "note.pdf", "application/pdf", pdf(label), fields{"document_type": "PROFESSIONAL_EVIDENCE"})
	return idIn(e.ok("POST", "/mandates/"+mandate+"/evidence", fields{"category": category, "label": label, "confidentiality": "STANDARD", "media_id": doc, "provenance": "Official copy", "client_visible": true}))
}

// rules is a decision of Admin about a complaint, a review or an appeal.
func (p *crossEnv) rules(kind string, x fields, outcome, ref string) {
	p.t.Helper()
	p.checked(p.signedCall(platform.AdminService, platform.ProfessionalServicesService, serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: ids.New()}, "POST", "/internal/v1/professionals/quality/decisions",
		fields{"subject_type": kind, "subject_id": x["id"], "subject_version": x["version"], "outcome": outcome, "reason": "Decided after reading both statements in full.", "decision_reference": ref}, ids.New().String()), 201)
}

// opens downloads through the short-lived link a service gave.
func opensLink(t *testing.T, d fields) {
	t.Helper()
	link, _ := d["url"].(string)
	res, err := http.Get(link)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("download link %v answered %d", d, res.StatusCode)
	}
}

// TestProfessionalClientMattersRealProcess is everything a customer does in
// one professional engagement after it was agreed: messages, conflicts,
// questions, visits, changes, approvals, warnings, evidence, conversations,
// a payment outside the platform, complaints, the review and the handover to
// another professional. A stranger tries each step first.
func TestProfessionalClientMattersRealProcess(t *testing.T) {
	p := startCrossPlatform(t)
	p.professionalFees()
	first, second := p.expert("ada@inspect.cross"), p.expert("bola@inspect.cross")
	first.qualify("INSPECTOR")
	second.qualify("INSPECTOR")
	const service = "BUILDING_INSPECTION"
	offering, other := first.publish(service), second.publish(service)
	buyer, stranger := p.shopper("matters@buyer.cross").client(), p.shopper("nosy@buyer.cross").client()

	// Before the contract: a question, a declined price, a withdrawal and the
	// informed consent to a disclosed interest.
	r := buyer.request(offering, service, "BUYER", nil)
	note := fields{"body": "May I be there?"}
	stranger.refused(404, "REQUEST_NOT_FOUND", "POST", "/requests/"+r+"/messages", note)
	buyer.ok("POST", "/requests/"+r+"/messages", note)
	first.ok("POST", "/requests/"+r+"/messages", fields{"body": "Yes, please bring the plans."})
	q := first.quote(r, 9000000)
	stranger.refused(404, "QUOTE_NOT_FOUND", "POST", "/quotes/"+idIn(q)+"/decline", fields{"reason": "Too much for us"})
	buyer.ok("POST", "/quotes/"+idIn(q)+"/decline", fields{"reason": "Too much for us"})
	buyer.refused(409, "", "POST", "/quotes/"+idIn(q)+"/accept", accepts(q))
	r = buyer.request(offering, service, "BUYER", nil)
	stranger.refused(404, "REQUEST_NOT_FOUND", "POST", "/requests/"+r+"/withdraw", fields{})
	buyer.ok("POST", "/requests/"+r+"/withdraw", fields{"reason": "The seller withdrew."})
	if s := buyer.ok("GET", "/requests/"+r, nil)["state"]; s != "WITHDRAWN" {
		t.Fatalf("request %v", s)
	}
	home := ids.New().String()
	shop := &member{p: p, base: "/api/v1/marketplace/professional-services"}
	if o := shop.ok("GET", "/offerings/"+offering, nil); !strings.Contains(asText(o), service) {
		t.Fatalf("offering %v", o)
	}
	shop.refused(404, "", "GET", "/offerings/"+ids.New().String(), nil)
	if e := buyer.ok("GET", "/"+first.id.String()+"/eligibility?service="+service+"&jurisdiction=NG-LA", nil); e["eligible"] != true || e["service"] != service {
		t.Fatalf("eligibility %v", e)
	}
	if e := buyer.ok("GET", "/"+first.id.String()+"/eligibility?service=LEGAL_REVIEW&jurisdiction=NG-LA", nil); e["eligible"] != false {
		t.Fatalf("an inspector may give legal advice: %v", e)
	}
	r = buyer.request(offering, service, "BUYER", fields{"property_ref": home})
	told := first.ok("POST", "/requests/"+r+"/conflicts", fields{"statement": "I searched my records and asked my colleagues about this matter.", "interests": []fields{{"code": "PRIOR_WORK", "detail": "I advised the seller's bank in 2020."}}})
	yes := fields{"digest": told["digest"], "name": "Chidi Buyer"}
	stranger.refused(404, "", "POST", "/requests/"+r+"/conflict/waive", yes)
	buyer.refused(404, "CONFLICT_DISCLOSURE_NOT_FOUND", "POST", "/requests/"+r+"/conflict/waive", fields{"digest": strings.Repeat("0", 64), "name": "Chidi Buyer"})
	if c := buyer.ok("GET", "/requests/"+r+"/conflict", nil); c["digest"] != told["digest"] {
		t.Fatalf("disclosure %v", c)
	}
	buyer.ok("POST", "/requests/"+r+"/conflict/waive", yes)
	q = first.offer(r, 5000000)
	m := first.begins(buyer.ok("POST", "/quotes/"+idIn(q)+"/accept", accepts(q)))
	at := "/mandates/" + m

	// Questions both ways, permission for AI, and a visit.
	ask := fields{"question": "When will you come?"}
	stranger.refused(404, "MANDATE_NOT_FOUND", "POST", at+"/questions", ask)
	mine := buyer.ok("POST", at+"/questions", ask)
	first.ok("POST", at+"/questions/"+idIn(mine)+"/answer", fields{"answer": "On Monday."})
	theirs := "/questions/" + idIn(first.ok("POST", at+"/questions", fields{"question": "Who has the keys?"})) + "/answer"
	stranger.refused(404, "", "POST", at+theirs, fields{"answer": "I have them."})
	buyer.ok("POST", at+theirs, fields{"answer": "The caretaker."})
	if n := len(list(buyer.ok("GET", at+"/questions", nil))); n != 2 {
		t.Fatalf("%d questions", n)
	}
	agree := fields{"allow": true, "statement": "Excerpts may be read by CosmicForge AI"}
	stranger.refused(404, "MANDATE_NOT_FOUND", "POST", at+"/ai-consent", agree)
	buyer.ok("POST", at+"/ai-consent", agree)
	buyer.ok("POST", at+"/ai-consent", fields{"allow": false})
	if c := buyer.ok("GET", at+"/ai-consent", nil); c["allowed"] == true || c["allow"] == true {
		t.Fatalf("consent was taken back: %v", c)
	}
	visit := first.ok("POST", "/bookings", fields{"mandate_id": m, "kind": "SITE_VISIT", "mode": "IN_PERSON", "title": "First visit", "local_start": time.Now().UTC().AddDate(0, 0, 5).Format(time.DateOnly) + "T10:00", "timezone": "Africa/Lagos", "minutes": 60})
	come := fields{"version": visit["version"], "state": "CONFIRMED", "allows_access": true, "scope": "All rooms"}
	stranger.refused(404, "", "POST", "/bookings/"+idIn(visit)+"/answer", come)
	if b := buyer.ok("POST", "/bookings/"+idIn(visit)+"/answer", come); b["state"] != "CONFIRMED" {
		t.Fatalf("visit %v", b)
	}
	buyer.refused(409, "", "POST", "/bookings/"+idIn(visit)+"/answer", come)

	// A higher fee counts only after the client accepted that exact change.
	x := first.ok("POST", at+"/changes", fields{"kind": "FEE", "description": "A second inspection.", "amount_minor": 500000})
	change := at + "/changes/" + idIn(x) + "/answer"
	stranger.refused(404, "", "POST", change, fields{"accept": true, "digest": x["digest"]})
	buyer.refused(409, "", "POST", change, fields{"accept": true, "digest": strings.Repeat("0", 64)})
	buyer.ok("POST", change, fields{"accept": true, "digest": x["digest"]})
	if v := buyer.ok("GET", at, nil); v["fee_minor"] != 5500000.0 {
		t.Fatalf("fee %v", v["fee_minor"])
	}

	// An immediate danger reaches the client, who confirms the warning.
	k := idIn(first.ok("POST", at+"/cases/inspection", fields{"title": "Purchase inspection", "service": service, "data": fields{"type": "PRE_PURCHASE", "inspected_on": onDay(0)}}))
	first.record(k, "defects", fields{"title": "Live wire", "location": "Kitchen", "detail": "Bare live wire beside the sink.", "severity": "CRITICAL", "priority": "URGENT", "responsible": "OWNER", "immediate_danger": true, "advice": "Switch off the main breaker. Keep out."})
	danger := "/escalations/" + idIn(list(buyer.ok("GET", at+"/escalations", nil))[0].(fields)) + "/acknowledge"
	stranger.refused(404, "ESCALATION_NOT_FOUND", "POST", danger, nil)
	buyer.ok("POST", danger, nil)
	if e := list(buyer.ok("GET", at+"/escalations", nil))[0].(fields); e["acknowledged_at"] == nil {
		t.Fatalf("warning %v", e)
	}

	// Evidence and the signed report with its attachment.
	look := fields{"purpose": "Read it before I sign"}
	paper, closed := first.shares(m, "AGREEMENT", "Sale agreement"), first.attach(m, "AGREEMENT", "Working note")
	stranger.refused(404, "", "POST", "/evidence/"+paper+"/download", look)
	opensLink(t, buyer.ok("POST", "/evidence/"+paper+"/download", look))
	if r := buyer.do("POST", "/evidence/"+closed+"/download", look); r.status < 400 {
		t.Fatal("the client opened a working note")
	}
	// Only what was shared with the client is listed.
	stranger.refused(404, "MANDATE_NOT_FOUND", "GET", at+"/evidence", nil)
	if files := list(buyer.ok("GET", at+"/evidence", nil)); len(files) != 1 || idIn(files[0].(fields)) != paper {
		t.Fatalf("documents of the client %v", files)
	}
	photo := first.attach(m, "PHOTO", "Roof")
	report := first.report(m, "GENERAL_REPORT", service, nil, photo)
	rep := "/reports/" + idIn(report)
	stranger.refused(404, "REPORT_NOT_FOUND", "POST", rep+"/files/"+photo+"/download", look)
	opensLink(t, buyer.ok("POST", rep+"/files/"+photo+"/download", look))
	stranger.refused(404, "REPORT_NOT_FOUND", "POST", rep+"/query", fields{"notes": "Which tiles?"})
	buyer.ok("POST", rep+"/query", fields{"notes": "Which tiles exactly?"})

	// The property passport takes the report only with the client's consent.
	offer := first.ok("POST", rep+"/passport", fields{"source": "individual-owner", "property_ref": home, "public_summary": "An inspection for a buyer.", "visibility": "PUBLIC"})
	consent := fields{"version": offer["version"], "allow": true}
	stranger.refused(404, "COMPONENT_NOT_FOUND", "POST", "/passport-consents/"+idIn(offer), consent)
	if n := len(list(buyer.ok("GET", "/passport-consents", nil))); n != 1 {
		t.Fatalf("%d consents are asked", n)
	}
	offer = buyer.ok("POST", "/passport-consents/"+idIn(offer), consent)
	if s := buyer.ok("POST", "/passport-consents/"+idIn(offer), fields{"version": offer["version"], "allow": false})["state"]; s != "REJECTED" {
		t.Fatalf("consent %v", s)
	}

	// A conversation opens per matter, with each person's own permissions.
	about := fields{"subject_type": "MANDATE", "subject_id": m, "messages": true}
	stranger.refused(404, "", "POST", "/conversations", about)
	talk := buyer.ok("POST", "/conversations", about)
	room := "/conversations/" + idIn(talk)
	if again := first.ok("POST", "/conversations", about); idIn(again) != idIn(talk) {
		t.Fatalf("two conversations about one matter: %v %v", talk, again)
	}
	stranger.refused(404, "CONVERSATION_NOT_FOUND", "POST", room+"/consent", fields{"messages": true})
	buyer.ok("POST", room+"/consent", fields{"messages": true, "voice": true})
	stranger.refused(404, "CONVERSATION_NOT_FOUND", "GET", room, nil)
	if c := buyer.ok("GET", room, nil); idIn(c) != idIn(talk) {
		t.Fatalf("conversation %v", c)
	}
	stranger.refused(404, "CONVERSATION_NOT_FOUND", "POST", room+"/leave", nil)
	buyer.ok("POST", room+"/leave", nil)

	// Paid outside the platform: the professional's word is not enough.
	invoice, charge := first.invoice(m, 1000000)
	bill := "/charges/" + idIn(charge)
	stranger.refused(404, "", "GET", "/invoices/"+invoice, nil)
	stranger.refused(404, "", "GET", bill, nil)
	stranger.refused(404, "MANDATE_NOT_FOUND", "GET", at+"/invoices", nil)
	if v := buyer.ok("GET", "/invoices/"+invoice, nil); idIn(v) != invoice {
		t.Fatalf("invoice %v", v)
	}
	if v := buyer.ok("GET", bill, nil); v["digest"] != charge["digest"] {
		t.Fatalf("charge %v", v)
	}
	if v := list(buyer.ok("GET", at+"/invoices", nil)); len(v) != 1 || idIn(v[0].(fields)) != invoice {
		t.Fatalf("invoices %v", v)
	}
	receipt := p.upload(first.token, "DOCUMENT", "transfer.pdf", "application/pdf", pdf("transfer"), fields{"document_type": "PROFESSIONAL_EVIDENCE"})
	paid := first.ok("POST", bill+"/external-payments", fields{"amount_minor": 1000000, "currency": "NGN", "method": "BANK_TRANSFER", "reference": "TRF-77", "paid_on": onDay(0), "media_id": receipt})
	confirm := fields{"version": paid["version"], "approve": true}
	stranger.refused(404, "", "POST", "/external-payments/"+idIn(paid)+"/confirm", confirm)
	buyer.ok("POST", bill+"/answer", fields{"digest": charge["digest"], "approve": true})
	if r := buyer.do("POST", bill+"/pay", nil); r.status != 409 {
		t.Fatalf("a payment already recorded was collected again: %d %s", r.status, r.body)
	}
	trouble := fields{"open": true, "reason": "The kitchen was not inspected."}
	stranger.refused(404, "", "POST", bill+"/dispute", trouble)
	buyer.ok("POST", bill+"/dispute", trouble)
	buyer.ok("POST", bill+"/dispute", fields{"open": false, "reason": "It was inspected today."})
	buyer.ok("POST", "/external-payments/"+idIn(paid)+"/confirm", confirm)
	buyer.refused(409, "", "POST", "/external-payments/"+idIn(paid)+"/confirm", confirm)
	if n := len(p.paystack.charges); n != 0 {
		t.Fatalf("%d provider charges for a payment made elsewhere", n)
	}

	// One complaint is settled; another is decided, and appealed once.
	wrong := fields{"kind": "DELAY", "statement": "The report took three weeks longer than agreed.", "wanted": "A lower fee", "evidence_ids": []string{paper}}
	stranger.refused(404, "MANDATE_NOT_FOUND", "POST", at+"/complaints", wrong)
	c := buyer.ok("POST", at+"/complaints", wrong)
	buyer.refused(409, "DUPLICATE", "POST", at+"/complaints", wrong)
	settle := func(action string, from fields) fields {
		t.Helper()
		in := fields{"version": from["version"], "action": action}
		stranger.refused(404, "COMPLAINT_NOT_FOUND", "POST", "/complaints/"+idIn(from)+"/settle", in)
		return buyer.ok("POST", "/complaints/"+idIn(from)+"/settle", in)
	}
	buyer.refused(409, "ANSWER_PENDING", "POST", "/complaints/"+idIn(c)+"/settle", fields{"version": c["version"], "action": "ESCALATE"})
	reply := func(c fields) fields {
		return first.ok("POST", "/complaints/"+idIn(c)+"/respond", fields{"version": c["version"], "response": "It rained for two of the three weeks.", "proposal": "Ten percent off the final part"})
	}
	if s := settle("ACCEPT", reply(c))["state"]; s != "RESOLVED" {
		t.Fatalf("complaint %v", s)
	}
	wrong["kind"] = "SERVICE"
	c = settle("ESCALATE", reply(buyer.ok("POST", at+"/complaints", wrong)))
	p.rules("COMPLAINT", c, "DISMISSED", "complaint-1")
	object := fields{"reason": "NEW_EVIDENCE", "statement": "The weather station reports no rain."}
	stranger.refused(404, "COMPLAINT_NOT_FOUND", "POST", "/complaints/"+idIn(c)+"/appeal", object)
	appeal := buyer.ok("POST", "/complaints/"+idIn(c)+"/appeal", object)
	p.rules("CHALLENGE", appeal, "UPHELD", "appeal-1")
	buyer.refused(409, "NOTHING_TO_APPEAL", "POST", "/complaints/"+idIn(c)+"/appeal", object)
	if s := list(buyer.ok("GET", "/complaints", nil))[0].(fields)["state"]; s != "UPHELD" {
		t.Fatalf("after the appeal %v", s)
	}

	// The end of the work, its review, and who may hide it.
	stars := fields{"communication": 2, "timeliness": 1, "clarity": 3, "professionalism": 3, "quality": 3, "comment": "Nobody called me back.", "show_comment": true}
	stranger.refused(404, "MANDATE_NOT_FOUND", "POST", at+"/terminate", fields{"reason": "I choose another."})
	buyer.ok("POST", at+"/terminate", fields{"reason": "I choose another."})
	buyer.refused(409, "", "POST", at+"/terminate", fields{"reason": "I choose another."})
	stranger.refused(404, "MANDATE_NOT_FOUND", "POST", at+"/review", stars)
	review := buyer.ok("POST", at+"/review", stars)
	practice := first.ok("GET", at, nil)["workspace_id"].(string)
	public := func() int {
		return len(list((&member{p: p, base: "/api/v1/marketplace/professional-services"}).ok("GET", "/practices/"+practice+"/reviews", nil)))
	}
	unfair := first.ok("POST", "/reviews/"+idIn(review)+"/challenge", fields{"reason": "FACTUALLY_WRONG", "statement": "We called the client twice in May."})
	if public() != 1 {
		t.Fatal("a challenge hid the review")
	}
	p.rules("CHALLENGE", unfair, "UPHELD", "review-1")
	if public() != 0 {
		t.Fatal("a hidden review is public")
	}
	why := fields{"reason": "WRONG_DECISION", "statement": "The calls were about another matter."}
	stranger.refused(404, "", "POST", at+"/review/object", why)
	p.rules("CHALLENGE", buyer.ok("POST", at+"/review/object", why), "UPHELD", "review-2")
	if public() != 1 {
		t.Fatal("the review was not restored")
	}
	stranger.refused(404, "", "POST", at+"/review/withdraw", nil)
	buyer.ok("POST", at+"/review/withdraw", nil)
	if public() != 0 {
		t.Fatal("a withdrawn review is public")
	}

	// Another professional continues with exactly what the client chose.
	next := buyer.hires(second, other, service, "BUYER", fields{"property_ref": home})
	hand := fields{"to_mandate": next, "reason": "The new inspector continues", "evidence_ids": []string{paper}, "report_ids": []any{report["id"]}}
	second.refused(404, "REPORT_NOT_FOUND", "GET", "/mandates/"+next+"/prior-reports/"+idIn(report), nil)
	stranger.refused(404, "MANDATE_NOT_FOUND", "POST", at+"/handover", hand)
	buyer.ok("POST", at+"/handover", hand)
	second.ok("GET", "/mandates/"+next+"/prior-reports/"+idIn(report), nil)
	if n := len(list(second.ok("GET", "/mandates/"+next+"/evidence", nil))); n != 1 {
		t.Fatalf("%d documents were handed over", n)
	}

	// Finished work is shown in public only while the client permits it.
	second.ok("POST", "/mandates/"+next+"/end", fields{"outcome": "COMPLETED", "reason": "The work is finished."})
	shown := idIn(second.ok("POST", "/learning/portfolio", fields{"mandate_id": next, "title": "Inspection of a family house", "summary": "Structure and damp, with a repair list."}))
	second.refused(409, "CLIENT_PERMISSION_REQUIRED", "POST", "/learning/portfolio/"+shown+"/publish", fields{"show": true})
	stranger.refused(404, "PORTFOLIO_ITEM_NOT_FOUND", "POST", "/portfolio-requests/"+shown+"/answer", fields{"allow": true})
	buyer.ok("GET", "/portfolio-requests/"+shown, nil)
	buyer.ok("POST", "/portfolio-requests/"+shown+"/answer", fields{"allow": true})
	second.ok("POST", "/learning/portfolio/"+shown+"/publish", fields{"show": true})
	buyer.ok("POST", "/portfolio-requests/"+shown+"/answer", fields{"allow": false, "reason": "I sold the house."})

	// A bill of quantities is approved as it stands, by its client alone.
	costs := p.expert("costs@inspect.cross")
	costs.qualify("QUANTITY_SURVEYOR")
	priced := buyer.hires(costs, costs.publish("QUANTITY_SURVEYING"), "QUANTITY_SURVEYING", "BUYER", fields{"property_ref": home})
	costs.budgets(buyer, priced)
	stranger.refused(404, "MANDATE_NOT_FOUND", "GET", "/mandates/"+priced+"/approvals", nil)
	settled := list(buyer.ok("GET", "/mandates/"+priced+"/approvals", nil))[0].(fields)
	stranger.refused(404, "", "POST", "/approvals/"+idIn(settled)+"/decide", fields{"digest": settled["digest"], "approve": false})
	buyer.refused(409, "", "POST", "/approvals/"+idIn(settled)+"/decide", fields{"digest": settled["digest"], "approve": false})

	// A copy of one's own data, and nobody else's.
	for _, section := range []string{"REQUESTS", "MANDATES", "REPORTS", "DOCUMENTS", "CHARGES", "COMPLAINTS", "REVIEWS"} {
		own, foreign := buyer.ok("GET", "/my-data/"+section, nil), stranger.ok("GET", "/my-data/"+section, nil)
		if rows, _ := own["rows"].([]any); len(rows) == 0 && section != "DOCUMENTS" {
			raw, _ := json.Marshal(own)
			t.Fatalf("%s: %s", section, raw)
		}
		if rows, _ := foreign["rows"].([]any); len(rows) != 0 {
			t.Fatalf("a stranger read %d rows of %s", len(rows), section)
		}
	}
	buyer.refused(404, "SECTION_NOT_FOUND", "GET", "/my-data/SESSIONS", nil)
	p.delivered(t)
}

// TestProfessionalClientTenderRealProcess is a tender that a customer issues:
// amended, questioned, opened in two envelopes, scored and awarded once; and
// one that is cancelled and repeated.
func TestProfessionalClientTenderRealProcess(t *testing.T) {
	p := startCrossPlatform(t)
	p.professionalFees()
	one, two := p.expert("one@bids.cross"), p.expert("two@bids.cross")
	one.qualify("ARCHITECT")
	two.qualify("ARCHITECT")
	s := p.shopper("issuer@buyer.cross")
	issuer, stranger := s.client(), p.shopper("rival@buyer.cross").client()
	const service, price = "ARCHITECTURAL_DESIGN", 4000000
	terms := func(more fields) fields {
		m := fields{"title": "Design one house", "services": []string{service}, "jurisdiction": "NG-LA", "scope": "Concept and construction drawings.", "deliverables": []string{"Drawings"}, "confidentiality": "Keep the documents private.",
			"visibility": "PUBLIC", "party_role": "BUYER", "authority_reference": "My own plot", "currency": "NGN", "budget_minor": 9000000, "minimum_score": 50, "issuer_name": "Chidi Client", "closes_at": time.Now().UTC().Add(48 * time.Hour), "two_envelope": true,
			"criteria": []fields{{"code": "METHOD", "label": "Method", "weight_bps": 6000}, {"code": "PRICE", "label": "Price", "weight_bps": 4000, "price": true}}}
		for k, v := range more {
			m[k] = v
		}
		return m
	}
	issuer.refused(422, "INVALID_CRITERIA", "POST", "/tenders", terms(fields{"criteria": []fields{{"code": "PRICE", "label": "Price", "weight_bps": 10000, "price": true}}}))
	id := idIn(issuer.ok("POST", "/tenders", terms(nil)))
	at := "/tenders/" + id
	stranger.refused(404, "TENDER_NOT_FOUND", "POST", at+"/publish", nil)
	issuer.ok("POST", at+"/publish", nil)

	register := func(e *expert) fields {
		return e.ok("POST", at+"/register", fields{"service": service, "accept_confidentiality": true})
	}
	b1, b2 := register(one), register(two)
	q := one.ok("POST", at+"/questions", fields{"body": "How many rooms?"})
	stranger.refused(404, "TENDER_NOT_FOUND", "POST", at+"/reply", fields{"message_id": q["id"], "body": "Three rooms."})
	issuer.ok("POST", at+"/reply", fields{"message_id": q["id"], "body": "Four rooms."})
	if n := len(list(two.ok("GET", at+"/messages", nil))); n != 1 {
		t.Fatalf("%d answers reached the other bidder", n)
	}
	open := issuer.ok("GET", at, nil)
	change := terms(fields{"version": open["version"], "closes_at": open["closes_at"], "scope": "Concept and construction drawings with a model."})
	issuer.refused(422, "REASON_REQUIRED", "POST", at+"/terms", change)
	change["note"] = "A model is needed as well."
	stranger.refused(404, "TENDER_NOT_FOUND", "POST", at+"/terms", change)
	issuer.ok("POST", at+"/terms", change)

	bid := func(e *expert, b fields, amount int64) string {
		t.Helper()
		path := "/bids/" + idIn(b)
		b = e.ok("GET", at, nil)["bid"].(fields)
		b = e.ok("POST", path+"/content", fields{"version": b["version"], "lead_id": e.id, "service": service, "arrangement": "JOINT", "amount_minor": amount, "expense_minor": 0, "proposal": fields{"approach": "We measure first and draw after that.", "program_days": 40}})
		e.stepUp()
		e.ok("POST", path+"/submit", fields{"version": b["version"]})
		return path
	}
	best, last := bid(one, b1, price), bid(two, b2, price+1000000)
	issuer.refused(409, "STILL_OPEN", "POST", at+"/open", nil)
	db, err := pgx.Connect(t.Context(), p.dbs[platform.ProfessionalServicesService])
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(t.Context())
	if tag, err := db.Exec(t.Context(), `UPDATE tenders SET closes_at=now(),version=version+1 WHERE id=$1`, id); err != nil || tag.RowsAffected() != 1 { // only the clock is moved
		t.Fatal("deadline", err)
	}
	stranger.refused(404, "TENDER_NOT_FOUND", "POST", at+"/open", nil)
	issuer.ok("POST", at+"/open", nil)
	digests := fields{}
	for _, x := range list(issuer.ok("GET", at+"/bids", nil)) {
		if x := x.(fields); x["amount_minor"] != nil {
			t.Fatalf("the price envelope is open: %v", x)
		} else {
			digests["/bids/"+idIn(x)] = x["digest"]
		}
	}
	score := func(path string, n int) fields {
		return fields{"digest": digests[path], "statement": "I have no interest in any bidder.", "scores": []fields{{"code": "METHOD", "points": n, "rationale": "Clear steps"}}}
	}
	stranger.refused(404, "BID_NOT_FOUND", "POST", best+"/score", score(best, 90))
	issuer.refused(409, "SCORES_MISSING", "POST", at+"/prices", nil)
	issuer.ok("POST", best+"/score", score(best, 90))
	issuer.refused(409, "DUPLICATE", "POST", best+"/score", score(best, 95))
	issuer.ok("POST", last+"/score", score(last, 60))
	stranger.refused(404, "TENDER_NOT_FOUND", "POST", at+"/prices", nil)
	issuer.ok("POST", at+"/prices", nil)
	won := fields{"bid_id": strings.TrimPrefix(best, "/bids/"), "digest": digests[best], "reason": "Best overall value"}
	s.signedInLongAgo()
	issuer.refused(403, "STEP_UP_REQUIRED", "POST", at+"/award", won)
	s.stepUp()
	if s := issuer.ok("POST", at+"/award", won)["state"]; s != "AWARDED" {
		t.Fatalf("tender %v", s)
	}
	issuer.ok("POST", at+"/award", won) // sent again
	requests := 0
	for _, x := range list(issuer.ok("GET", "/requests", nil)) {
		if x.(fields)["origin_type"] == "TENDER_AWARD" {
			requests++
		}
	}
	if requests != 1 {
		t.Fatalf("one award made %d requests", requests)
	}
	issuer.refused(409, "TENDER_NOT_ENDED", "POST", at+"/repeat", nil)

	// A cancelled tender can be tried again as a new draft.
	old := "/tenders/" + idIn(issuer.ok("POST", "/tenders", terms(nil)))
	issuer.ok("POST", old+"/publish", nil)
	stranger.refused(404, "TENDER_NOT_FOUND", "POST", old+"/cancel", fields{"reason": "No money"})
	issuer.ok("POST", old+"/cancel", fields{"reason": "The plot is not free yet."})
	stranger.refused(404, "TENDER_NOT_FOUND", "POST", old+"/repeat", nil)
	again := issuer.ok("POST", old+"/repeat", nil)
	if again["state"] != "DRAFT" || again["previous_id"] != strings.TrimPrefix(old, "/tenders/") || again["title"] != "Design one house" {
		t.Fatalf("repeated tender %v", again)
	}
	p.delivered(t)
}
