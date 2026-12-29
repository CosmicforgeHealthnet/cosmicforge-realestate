package e2e

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// practice opens a firm whose company papers the Verification Service
// decides, and works in it from then on.
func (e *expert) practice(name string) {
	t := e.p.t
	t.Helper()
	e.ok("POST", "/firms", fields{"kind": "CONSULTANCY", "legal_name": name, "registration_number": "RC-" + ids.New().String()[24:], "registration_country": "NG", "registered_address": "2 Marina Road"})
	e.enter(name)
	paper := func(kind string) ids.ID {
		return e.p.upload(e.token, "VERIFICATION_DOCUMENT", "company.pdf", "application/pdf", pdf(kind+" of "+name), fields{"document_type": kind, "access_classification": "DOMAIN_RESTRICTED"})
	}
	e.stepUp()
	e.ok("POST", "/firm/verification", fields{"registration_media_id": paper("CAC_CERTIFICATE"), "signatory_media_id": paper("NATIONAL_ID")})
	eventually(t, 60*time.Second, "company decided by Verification", func() bool { return e.ok("POST", "/firm/verification/refresh", nil)["state"] == "VERIFIED" })
}

func (e *expert) enter(name string) {
	e.p.t.Helper()
	for _, x := range list(e.ok("GET", "/workspaces", nil)) {
		if v := x.(fields); v["name"] == name {
			e.ok("POST", "/workspaces/"+idIn(v)+"/select", nil)
			return
		}
	}
	e.p.t.Fatalf("no workspace %s", name)
}

func (e *expert) publish(service string) string {
	e.p.t.Helper()
	id := e.draft(service)
	e.ok("POST", "/offerings/"+id+"/publish", nil)
	return id
}

// record adds one entry to a case, with evidence.
func (e *expert) record(k, path string, data fields, evidence ...string) fields {
	e.p.t.Helper()
	m := fields{"data": data}
	if len(evidence) > 0 {
		m["evidence_ids"] = evidence
	}
	return e.ok("POST", "/cases/"+k+"/"+path, m)
}

func (u *member) decide(mandate, subject string) {
	u.p.t.Helper()
	for _, x := range list(u.ok("GET", "/mandates/"+mandate+"/approvals", nil)) {
		if a := x.(fields); a["state"] == "PENDING" && a["subject_type"] == subject {
			if s := u.ok("POST", "/approvals/"+idIn(a)+"/decide", fields{"digest": a["digest"], "approve": true})["state"]; s != "APPROVED" {
				u.p.t.Fatalf("%s is %v", subject, s)
			}
			return
		}
	}
	u.p.t.Fatalf("no pending %s", subject)
}

// stepUp proves the owner again before a command that commits money.
func (u *member) stepUp() {
	u.p.t.Helper()
	u.p.checked(u.p.as(u.token, "POST", "/api/v1/owner/auth/step-up", fields{"method": "RECOVERY_CODE", "code": u.codes[0]}), 200)
	u.codes = u.codes[1:]
}

func onDay(n int) string { return time.Now().UTC().AddDate(0, 0, n).Format(time.DateOnly) }

// TestProfessionalRemoteOwnerRealProcess is PS-J48 without the purchase of
// materials, which needs a verified seller: the vendor journey continues
// with the same steps and buys them (see buildFromAbroad).
func TestProfessionalRemoteOwnerRealProcess(t *testing.T) {
	if !consolidatePropertyOperations() {
		t.Skip("requires the consolidated owner and company sources")
	}
	p := startCrossPlatform(t)
	p.partnerSystem(p.buildFromAbroad(t, nil))
	p.delivered(t)
}

// buildFromAbroad is one property from the first enquiry to its upkeep:
// somebody abroad has the title, boundary and price of a plot checked, buys
// it, has a house designed, permitted, budgeted and tendered, buys materials
// (when a seller is given), sees it built and independently certified, pays
// one approved charge, accepts the handover with record drawings and
// warranties, appoints a manager and has a repair done. Every decision of a
// client or professional goes through the gateway. It returns the architect.
func (p *crossEnv) buildFromAbroad(t *testing.T, goods *supplier) *expert {
	t.Helper()
	previous := p.t
	p.t = t
	defer func() { p.t = previous }()
	p.professionalFees()
	hire := func(email, profession string) *expert {
		e := p.expert(email)
		e.qualify(profession)
		return e
	}
	const amount = 5000000
	seller := p.managedListingOf(t, "ps48", "SALE", []string{"property.view"}, 0)
	remoteTok, remoteID := p.activeOwner(t)
	remote := &member{p: p, token: remoteTok, base: "/api/v1/owner/professional-services", codes: p.ownerCodes(remoteTok)}
	engage := func(e *expert, service, role string, more fields) string {
		t.Helper()
		q := e.quote(remote.request(e.publish(service), service, role, more), amount)
		return e.begins(remote.ok("POST", "/quotes/"+idIn(q)+"/accept", accepts(q)))
	}

	// Remote due diligence, before the buyer has any right to the property.
	law := hire("law@remote.cross", "LAWYER")
	search := engage(law, "TITLE_SEARCH", "BUYER", fields{"property_label": "House at LA/12/345"})
	report := law.report(search, "TITLE_REPORT", "TITLE_SEARCH", fields{"case_id": law.title(search)})
	remote.ok("GET", "/reports/"+idIn(report), nil)
	(&member{p: p, token: seller.tok, base: remote.base}).refused(404, "", "GET", "/reports/"+idIn(report), nil)

	plot := fields{"property_label": "House at LA/12/345"}
	land, price := hire("land@remote.cross", "SURVEYOR"), hire("price@remote.cross", "VALUER")
	boundary := engage(land, "LAND_SURVEY", "BUYER", plot)
	if o := land.report(boundary, "SURVEY_REPORT", "LAND_SURVEY", fields{"case_id": land.surveys(boundary)})["outcome"]; o != "BOUNDARY_CONFIRMED" {
		t.Fatalf("survey %v", o)
	}
	worth := engage(price, "VALUATION", "BUYER", plot)
	// The mean of the three sales is 14,766,666.67 a square metre.
	if o := price.report(worth, "VALUATION_REPORT", "VALUATION", fields{"case_id": price.values(worth)})["outcome"]; o != "NGN 9007700000" {
		t.Fatalf("valuation %v", o)
	}

	builder := hire("build@remote.cross", "PRINCIPAL_CONTRACTOR")
	works := builder.publish("CONSTRUCTION_MANAGEMENT")
	early := fields{"offering_id": works, "service": "CONSTRUCTION_MANAGEMENT", "jurisdiction": "NG-LA", "purpose": "Extend the house", "scope": "Everything needed for an informed decision.", "currency": "NGN", "party_role": "OWNER", "requester_name": "Chidi Client", "origin_type": "PROPERTY_ENQUIRY", "origin_id": ids.New(), "property_ref": seller.propertyID}
	if r := remote.do("POST", "/requests", early); r.status < 400 {
		t.Fatal("a buyer commissioned work on a property of somebody else")
	}
	p.sells(seller, remoteTok)
	buyer := titledOwner(t, p, remoteTok, remoteID, seller.propertyID)
	owned := fields{"property_ref": seller.propertyID}

	// Design by a practice of two.
	lead, mate := hire("design@remote.cross", "ARCHITECT"), hire("frame@remote.cross", "STRUCTURAL_ENGINEER")
	lead.practice("Remote Designs Ltd")
	mateEmail := "frame@remote.cross"
	invited := lead.ok("POST", "/firm/invitations", fields{"email": mateEmail, "roles": []string{"PRACTITIONER"}})
	mate.ok("POST", "/invitations/"+idIn(invited)+"/accept", nil)
	mate.enter("Remote Designs Ltd")
	design := engage(lead, "ARCHITECTURAL_DESIGN", "OWNER", owned)
	request := lead.ok("GET", "/mandates/"+design, nil)["request_id"].(string)
	mate.ok("POST", "/requests/"+request+"/conflicts", fields{"statement": "I searched my records and asked my colleagues about this matter."})
	lead.ok("POST", "/mandates/"+design+"/members", fields{"account_id": mate.id, "role": "REVIEWER", "discipline": "STRUCTURAL_ENGINEERING"})
	drawings := idIn(lead.ok("POST", "/mandates/"+design+"/cases/design", fields{"title": "Extension", "service": "ARCHITECTURAL_DESIGN", "data": fields{"brief": "One more bedroom.", "deliverables": []string{"Plans"}}}))
	drawing := func(number, release string) string {
		d := lead.record(drawings, "drawings", fields{"number": number, "revision": "A", "title": release, "discipline": "ARCHITECTURE", "kind": "DRAWING", "format": "PDF", "release": release}, lead.attach(design, "DRAWING", release))
		mate.ok("POST", "/cases/"+drawings+"/records/"+idIn(d)+"/approve", fields{"version": 1, "notes": "Checked against the site"})
		return idIn(d)
	}
	drawing("A-1", "ISSUED_FOR_CONSTRUCTION")

	// The designer may also apply for the permit, once the owner knows and
	// agrees that they judge the property they designed.
	application := remote.request(lead.publish("PLANNING_PERMITS"), "PLANNING_PERMITS", "OWNER", owned)
	disclosure := fields{"statement": "I searched my records and asked my colleagues about this matter."}
	if o := lead.ok("POST", "/requests/"+application+"/conflicts", disclosure)["outcome"]; o != "BLOCKED" {
		t.Fatalf("undisclosed design work: %v", o)
	}
	disclosure["interests"] = []fields{{"code": "DESIGNER_ON_PROJECT", "detail": "My firm designed this house."}}
	settled := lead.ok("POST", "/requests/"+application+"/conflicts", disclosure)
	if settled["outcome"] != "WAIVER_REQUIRED" {
		t.Fatalf("disclosed design work: %v", settled["outcome"])
	}
	if o := remote.ok("POST", "/requests/"+application+"/conflict/waive", fields{"digest": settled["digest"], "name": "Chidi Client"})["outcome"]; o != "WAIVED" {
		t.Fatalf("consent: %v", o)
	}
	offered := lead.offer(application, amount)
	permit := lead.begins(remote.ok("POST", "/quotes/"+idIn(offered)+"/accept", accepts(offered)))
	if o := lead.report(permit, "PLANNING_REPORT", "PLANNING_PERMITS", fields{"case_id": lead.permits(permit)})["outcome"]; o != "PERMITTED" {
		t.Fatalf("permit %v", o)
	}
	costs := hire("costs@remote.cross", "QUANTITY_SURVEYOR")
	costs.budgets(remote, engage(costs, "QUANTITY_SURVEYING", "OWNER", owned))

	// Construction by the winner of a tender, to the programme the owner
	// approved from abroad.
	agreed := builder.quote(remote.tenders(seller.propertyID, builder, hire("rival@remote.cross", "PRINCIPAL_CONTRACTOR"), amount), amount)
	build := builder.begins(remote.ok("POST", "/quotes/"+idIn(agreed)+"/accept", accepts(agreed)))
	site := idIn(builder.ok("POST", "/mandates/"+build+"/cases/project", fields{"title": "Extension", "service": "CONSTRUCTION_MANAGEMENT", "data": fields{"currency": "NGN", "budget_minor": 1000000, "starts_on": onDay(-10), "ends_on": onDay(30)}}))
	photo := builder.attach(build, "PHOTO", "Site photograph")
	builder.record(site, "activities", fields{"code": "A", "name": "Build the room", "level": "TASK", "duration_days": 10, "budget_minor": 900000, "after": []fields{}})
	builder.record(site, "activities", fields{"code": "DONE", "name": "Finished", "level": "MILESTONE", "duration_days": 0, "budget_minor": 0, "after": []fields{{"code": "A", "lag_days": 0}}})
	builder.ok("POST", "/cases/"+site+"/project/baseline", nil)
	remote.decide(build, "PROJECT_BASELINE")
	if goods != nil {
		// The owner buys for this property, accepts each delivery and pays the
		// one invoice that matches them. The site records what it received.
		remote.stepUp()
		order := goods.sells(t, p, buyer, nil)
		if len(order.Provider.Deliveries) != 2 || order.Payment == nil || !order.Payment.Funded || order.Payment.Refunded != 0 {
			t.Fatal("the materials are not delivered and paid")
		}
		builder.record(site, "supplies", fields{"item": "Cement", "unit": "bag", "activity_code": "A", "planned": "2", "ordered": "2", "received": "2", "used": "2", "required_by": onDay(1), "lead_days": 0, "committed_minor": order.Terms.Amount, "vendor_reference": order.ID.String()}, photo)
	}
	for _, code := range []string{"A", "DONE"} {
		builder.record(site, "progress", fields{"code": code, "on_date": onDay(0), "started_on": onDay(-10), "complete_bps": 10000, "spent_minor": 0, "spent_source": "Payment statement"}, photo)
	}
	builder.refused(409, "NOT_READY", "POST", "/cases/"+site+"/project/handover", nil)
	if goods == nil {
		// A disaster in the middle of the build: everybody continues from the
		// backups, signed in as they were.
		p.loseEveryDatabase(t)
		builder.refused(409, "NOT_READY", "POST", "/cases/"+site+"/project/handover", nil)
		remote.ok("GET", "/reports/"+idIn(report), nil)
	}

	// Certification by somebody who neither designed nor built it.
	monitor := hire("certify@remote.cross", "DEVELOPMENT_MONITOR")
	watch := engage(monitor, "DEVELOPMENT_MONITORING", "OWNER", owned)
	stage := idIn(monitor.ok("POST", "/mandates/"+watch+"/cases/monitoring", fields{"title": "Extension", "service": "DEVELOPMENT_MONITORING", "data": fields{"currency": "NGN", "budget_minor": 1000000, "starts_on": onDay(-10), "ends_on": onDay(30), "stage_ref": ids.New(), "stage_version": 1}}))
	seen := monitor.attach(watch, "PHOTO", "Inspection photograph")
	st := monitor.record(stage, "stages", fields{"name": "Whole", "starts_on": onDay(-10), "ends_on": onDay(1), "budget_minor": 1000000}, seen)
	monitor.record(stage, "observations", fields{"stage_id": idIn(st), "observed_on": onDay(0), "complete_bps": 10000, "spent_minor": 900000, "spent_source": "Payment statement", "quality": "ACCEPTABLE"}, seen)
	certificate := monitor.report(watch, "STAGE_CERTIFICATE", "DEVELOPMENT_MONITORING", fields{"case_id": stage})
	builder.record(site, "acceptances", fields{"activity_code": "DONE", "report_id": idIn(certificate)})
	if n := len(list(remote.ok("GET", "/mandates/"+build+"/invoices", nil))); n != 0 {
		t.Fatalf("%d invoices appeared from a certificate", n)
	}

	// Paying is a separate, voluntary step.
	builder.earns()
	invoice, charge := builder.invoice(build, amount)
	path := "/charges/" + idIn(charge)
	if r := remote.do("POST", path+"/pay", nil); r.status < 400 {
		t.Fatal("an unapproved charge was collected")
	}
	remote.ok("POST", path+"/answer", fields{"digest": charge["digest"], "approve": true})
	remote.pays(builder, invoice, charge, amount)

	// Handover with record drawings and a warranty.
	drawing("A-2", "AS_BUILT")
	builder.record(site, "warranties", fields{"item": "Roof", "provider": "Roof Makers", "starts_on": onDay(0), "ends_on": onDay(365)})
	builder.ok("POST", "/cases/"+site+"/project/handover", nil)
	remote.decide(build, "PROJECT_HANDOVER")

	// The new owner's manager may ask for professional work on this property;
	// the seller's manager may not, and neither reads the private legal work.
	email := "after-" + ids.New().String()[24:] + "@pm.e2e"
	managerTok, managerID := p.domainAccount(platform.DomainPropertyManager, email)
	mine := p.acceptOwnerAssignment(t, managedListing{tok: remoteTok, mgrTok: managerTok, mgrEmail: email, propertyID: seller.propertyID}, managerID, []string{"property.view", "professionals.appoint", "maintenance.request", "maintenance.approve"}, 5000000)
	manager := &member{p: p, token: managerTok, base: "/api/v1/property-manager/professional-services/OWNER/" + mine.mandateID}
	inspector := hire("inspect@remote.cross", "INSPECTOR")
	visit := manager.request(inspector.publish("BUILDING_INSPECTION"), "BUILDING_INSPECTION", "OWNER", nil)
	manager.ok("GET", "/requests/"+visit, nil)
	manager.refused(404, "", "GET", "/reports/"+idIn(report), nil)
	old := &member{p: p, token: seller.mgrTok, base: "/api/v1/property-manager/professional-services/OWNER/" + seller.mandateID}
	old.refused(403, "", "GET", "/requests/"+visit, nil)
	var artisan string
	if goods != nil {
		artisan = goods.mason
	} else {
		artisan, _ = p.domainAccount(platform.DomainArtisan, "mason@remote.cross")
	}
	p.repairs(mine, artisan)
	return lead
}

// partnerSystem is PS-J52 through the gateway: a verified firm that Admin
// admitted as an institution lets its own system send work, within one
// portfolio, until the credential is revoked.
func (p *crossEnv) partnerSystem(head *expert) {
	t := p.t
	t.Helper()
	head.stepUp()
	a := head.ok("POST", "/institution", fields{"kind": "DEVELOPER", "purpose": "Inspections of the homes we design"})
	open := fields{"name": "Homes", "currency": "NGN", "budget_minor": 100000000, "sla_days": 30}
	head.refused(403, "INSTITUTION_NOT_APPROVED", "POST", "/portfolios", open)
	mustStatus(t, p.signedCall(platform.AdminService, platform.ProfessionalServicesService, serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: ids.New()}, "POST", "/internal/v1/professionals/institutions/"+idIn(a)+"/decision",
		fields{"version": a["version"], "outcome": "APPROVED", "reason": "Company and purpose were checked", "decision_reference": "ADM-1"}, ids.New().String()), 200)
	folder := idIn(head.ok("POST", "/portfolios", open))
	client := head.ok("POST", "/institution/api-clients", fields{"name": "Site office", "portfolio_ids": []string{folder}, "scopes": []string{"batch.submit", "portfolio.read"}, "per_minute": 30, "per_day": 1000, "days": 9})
	send := func(key string) response {
		raw, _ := json.Marshal(fields{"batch_key": "SITE-1", "name": "Site", "rows": []fields{{"row_key": "A", "service": "BUILDING_INSPECTION", "jurisdiction": "NG-LA", "property_label": "House A", "purpose": "Handover check", "scope": "Structure and visible defects.", "party_role": "DEVELOPER", "authority_reference": "Site 12"}}})
		req, _ := http.NewRequest("POST", p.gateway+"/api/v1/professional-services/partner/v1/portfolios/"+folder+"/batches", bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", ids.New().String())
		req.Header.Set("X-Institution-Key", key)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		return response{status: res.StatusCode, body: body}
	}
	key, _ := client["key"].(string)
	mustStatus(t, send(""), 401)
	mustStatus(t, send(key+"x"), 401)
	first, again := p.checked(send(key), 200), p.checked(send(key), 200)
	if first["batch_id"] == nil || again["batch_id"] != first["batch_id"] || again["existing"] != true {
		t.Fatalf("one batch became %v and %v", first, again)
	}
	head.stepUp()
	head.ok("POST", "/institution/api-clients/"+idIn(client)+"/revoke", fields{"reason": "The system was replaced"})
	mustStatus(t, send(key), 401)
}

// titlePasses moves a property to its new owner through the source's own
// guarded transfer: an accepted invitation, a deed and an Admin decision.
func (p *crossEnv) titlePasses(m managedListing, to string, open func(email any) response) {
	t := p.t
	t.Helper()
	const base = "/api/v1/owner"
	doc := p.upload(to, "VERIFICATION_DOCUMENT", "identity.pdf", "application/pdf", pdf("recipient identity"), fields{"document_type": "NATIONAL_ID", "access_classification": "DOMAIN_RESTRICTED"})
	p.checked(p.as(to, "POST", base+"/verification", fields{"evidence": []fields{{"media_id": doc, "evidence_type": "ID_DOCUMENT_FRONT"}}}), 201)
	eventually(t, 60*time.Second, "recipient identity verified", func() bool {
		r := p.as(to, "GET", base+"/verification", nil)
		return r.status == 200 && strings.Contains(string(r.body), `"status":"VERIFIED"`)
	})
	email := p.checked(p.as(to, "GET", base+"/me", nil), 200)["email"]
	property := "/properties/" + m.propertyID.String()
	c := p.checked(open(email), 201)
	transfer := "/ownership-transfers/" + idIn(c)
	p.checked(p.as(to, "POST", base+transfer+"/accept", nil), 200)
	deed := p.upload(m.tok, "DOCUMENT", "deed.pdf", "application/pdf", pdf("new deed"), fields{"document_type": "DEED_OF_ASSIGNMENT", "access_classification": "DOMAIN_RESTRICTED"})
	p.checked(p.as(m.tok, "POST", base+property+"/ownership-transfer/submit", fields{"documents": []fields{{"media_id": deed, "document_type": "DEED_OF_ASSIGNMENT"}}}), 200)
	admin := serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: ids.New()}
	if s := p.checked(p.actor(platform.AdminService, admin, "POST", transfer+"/decision", fields{"decision": "APPROVE", "note": "Deed and identity reviewed"}), 200)["status"]; s != "COMPLETED" {
		t.Fatalf("transfer %v", s)
	}
}
