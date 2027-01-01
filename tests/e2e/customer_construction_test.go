package e2e

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// shopper is a customer who works through the public Marketplace API.
type shopper struct {
	*linker
	p       *crossEnv
	account ids.ID
	code    string
}

func (p *crossEnv) shopper(email string) *shopper {
	p.t.Helper()
	l := p.linker(platform.DomainMarketplace, email)
	me := p.checked(p.as(l.token, "GET", "/api/v1/marketplace/me", nil), 200)
	return &shopper{linker: l, p: p, account: ids.MustParse(me["id"].(string)), code: p.capturedCode(email)}
}

func (s *shopper) call(want int, method, path string, body any) fields {
	s.p.t.Helper()
	r := s.p.as(s.token, method, "/api/v1/marketplace"+path, body)
	if r.status != want {
		s.p.t.Fatalf("%s %s returned %d, want %d: %s", method, path, r.status, want, r.body)
	}
	return s.p.checked(r, want)
}

func (s *shopper) items(path string) []any {
	s.p.t.Helper()
	return list(s.call(200, "GET", path, nil))
}

// stepUp proves the customer again before a binding step.
func (s *shopper) list(path string) (out []fields) {
	s.p.t.Helper()
	for _, v := range s.items(path) {
		out = append(out, v.(fields))
	}
	return out
}

func (s *shopper) stepUp() {
	s.p.t.Helper()
	var sent fields
	// An address receives one code a minute.
	eventually(s.p.t, 75*time.Second, "another code", func() bool {
		r := s.p.as(s.token, "POST", "/api/v1/marketplace/auth/step-up/challenge", nil)
		if r.status == 429 {
			time.Sleep(3 * time.Second)
			return false
		}
		sent = s.p.checked(r, 202)
		return true
	})
	s.code = s.p.freshCode(s.email, s.code)
	s.p.t.Helper()
	r := s.p.as(s.token, "POST", "/api/v1/marketplace/auth/step-up", fields{"challenge_id": sent["challenge_id"], "code": s.code})
	if r.status >= 300 {
		s.p.t.Fatalf("step-up %d %s", r.status, r.body)
	}
}

// signedInLongAgo moves the sign-in back: a fresh one proves the customer for
// fifteen minutes, just as a step-up does.
func (s *shopper) signedInLongAgo() {
	t := s.p.t
	t.Helper()
	db, err := pgx.Connect(t.Context(), s.p.dbs[platform.MarketplaceService])
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(context.Background())
	if got, err := db.Exec(t.Context(), `UPDATE auth_sessions SET created_at=created_at-interval '1 hour',step_up_at=NULL WHERE account_id=$1`, s.account); err != nil || got.RowsAffected() == 0 {
		t.Fatalf("no sign-in to move back: %v", err)
	}
}

// decides is staff at Property Operations' own review endpoint.
func (p *crossEnv) decides(path string, body fields) fields {
	p.t.Helper()
	admin := serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: ids.New()}
	return p.checked(p.signedCall(platform.AdminService, platform.PropertyOperationsService, admin, "POST", "/internal/v1/property-operations/passports"+path, body, ids.New().String()), 200)
}

// licensed is a professional whose licence Verification has accepted.
func (p *crossEnv) licensed(email, role, licence string) (string, ids.ID) {
	t := p.t
	t.Helper()
	const base = "/api/v1/professional-services"
	token, id := p.domainUser(platform.DomainProfessionalServices, email)
	mustStatus(t, p.as(token, "PUT", base+"/profile", fields{"profession": role, "license_number": licence}), 200)
	file := p.upload(token, "VERIFICATION_DOCUMENT", "licence.pdf", "application/pdf", pdf(role+" licence"), fields{"document_type": "PROFESSIONAL_LICENSE"})
	mustStatus(t, p.as(token, "POST", base+"/profile/verification", fields{"media_id": file}), 202)
	eventually(t, 60*time.Second, "verified "+role, func() bool {
		r := p.as(token, "POST", base+"/profile/verification/refresh", nil)
		return r.status == 200 && strings.Contains(string(r.body), `"VERIFIED"`)
	})
	return token, id
}

// quoted publishes the installer's service for project quotations.
func (c solarCompany) quoted(policy string) string {
	c.t.Helper()
	license := c.workspaceDocument("project-qualification.pdf", "SERVICE_QUALIFICATION", "", "")
	root := providerPrefix + "/artisan/services"
	id := c.request(c.owner, "POST", root, fields{
		"workspace_id": c.workspace, "service_type_id": installerType, "schema_version": 1, "scope": "Fit solar panels on new buildings", "exclusions": "Roof repairs",
		"materials": "Labour only", "booking_conditions": "Clear roof access", "warranty_terms": "Workmanship for 30 days", "price_model": "QUOTE_ONLY", "rate_minor": 0, "currency": "NGN", "capacity": 1, "service_areas": []string{"NG-LA"}, "mode": "QUOTE",
		"attributes": fields{"property_type": []string{"RESIDENTIAL"}, "pricing_model": "QUOTE_ONLY", "duration_minutes": 120, "crew_size": 1, "materials_included": false, "emergency_available": false, "recurring_available": false, "warranty_days": 30, "qualification_refs": []string{license}},
	}, 201)["id"].(string)
	c.request(c.owner, "POST", root+"/"+id+"/submit", fields{"version": 1}, 200)
	c.decideCase(c.openCase("MODERATION", "artisan-service:"+id+":1:"+policy), "KEEP")
	c.request(c.owner, "POST", root+"/"+id+"/publish", fields{"version": 1}, 200)
	return id
}

// buys takes a plot from the customer's offer to a completed sale. The seller
// works in Property Operations, the customer only at Marketplace.
func (s *shopper) buys(m managedListing) (purchase string) {
	p, t := s.p, s.p.t
	t.Helper()
	const price = 9000000000
	var place, version any
	eventually(t, 60*time.Second, "the plot at Marketplace", func() bool {
		for _, x := range s.items("/properties/search?journey=LAND&limit=60") {
			id := idIn(x.(fields))
			if v := s.call(200, "GET", "/properties/"+id, nil)["property"].(fields); v["listing_id"] == m.listingID.String() {
				place, version = id, v["version"]
				return true
			}
		}
		return false
	})
	offer := s.call(201, "POST", "/purchase-offers", fields{"property_id": place, "property_version": version, "amount_minor": price, "currency": "NGN", "financing": "CASH", "note": "Cash is ready"})
	var sales []fields
	mustStatus(t, p.as(m.tok, "GET", "/api/v1/owner/transactions/sales?property_id="+m.propertyID.String(), nil), 200).data(t, &sales)
	if len(sales) != 1 {
		t.Fatalf("%d sales for the offer %v", len(sales), offer)
	}
	sale := "/transactions/sales/" + idIn(sales[0])
	detail := p.checked(p.as(m.tok, "GET", "/api/v1/owner"+sale, nil), 200)
	offers, _ := detail["offers"].([]any)
	if len(offers) != 1 {
		t.Fatalf("offers of the sale %v", detail)
	}
	advance := func(to string) { t.Helper(); p.ownerCommand(m.tok, sale+"/advance", fields{"to": to}) }
	p.ownerCommand(m.tok, sale+"/offers/"+idIn(offers[0].(fields))+"/decision", fields{"decision": "ACCEPT", "settlement": "OFF_PLATFORM"})
	for _, step := range []string{"DUE_DILIGENCE", "CONTRACTING", "CONDITIONS_PENDING"} {
		advance(step)
	}
	proof := p.platformEnv.upload(t, m.tok, "DOCUMENT", "application/pdf", "DEED_OF_ASSIGNMENT", pdf("closing papers"))
	for _, code := range []string{"SURVEY_CHARTING", "PURCHASE_AGREEMENT", "BALANCE_PAYMENT", "STATE_CONSENT", "POSSESSION_HANDOVER"} {
		p.ownerCommand(m.tok, sale+"/milestones", fields{"code": code, "action": "EVIDENCE", "evidence_media_ids": []ids.ID{proof}})
		if code == "BALANCE_PAYMENT" {
			eventually(t, 60*time.Second, "the customer's sale", func() bool {
				for _, x := range s.items("/transactions?family=PURCHASE") {
					v := x.(fields)
					r := p.as(s.token, "POST", "/api/v1/marketplace/transactions/"+idIn(v)+"/actions", fields{"action": "CONFIRM_MILESTONE", "code": code, "version": v["version"]})
					if r.status == 200 {
						return true
					}
					t.Logf("confirm: %d %s", r.status, r.body)
				}
				return false
			})
		}
	}
	advance("CLOSING")
	advance("COMPLETED")
	eventually(t, 60*time.Second, "the purchase", func() bool {
		found := s.items("/acquisitions")
		if len(found) == 1 {
			purchase = idIn(found[0].(fields))
		}
		return purchase != ""
	})
	return purchase
}

// TestCustomerConstructionRealProcess is a customer without any landlord
// account: they buy land, hire people, buy materials, build a house with six
// flats, inspect, send work back, pay for one accepted piece of work and
// accept the building. Later their linked Property Operations account finds
// exactly this parcel with its six flats and its papers.
func TestCustomerConstructionRealProcess(t *testing.T) {
	if !consolidatePropertyOperations() {
		t.Skip("projects belong to the consolidated Property Operations service")
	}
	// Every database is on one server here, and this journey ends with many
	// customers at once: stay below the 100 connections PostgreSQL allows.
	t.Setenv("CF_E2E_DB_MAX_CONNS", "3")
	j := startProviderTest(t, []string{"VENDOR", "ARTISAN"}, "VENDOR_GOODS", "ARTISAN_TRADE", "PROFESSIONAL_SERVICE")
	p := j.crossEnv
	for _, env := range []map[string]string{p.apiEnv[platform.ProfessionalServicesService], p.env[platform.ProfessionalServicesService], p.apiEnv[platform.PropertyOperationsService], p.env[platform.PropertyOperationsService]} {
		env["VENDOR_ARTISAN_SERVICE_URL"] = p.internal[platform.ArtisanService]
	}
	for _, env := range []map[string]string{p.apiEnv[platform.ArtisanService], p.env[platform.ArtisanService]} {
		env["PROFESSIONAL_SERVICES_SERVICE_URL"] = p.internal[platform.ProfessionalServicesService]
	}
	p.startAPI(platform.ProfessionalServicesService)
	p.startAPI(platform.PropertyOperationsService)
	p.startAPI(platform.ArtisanService)
	p.restartWorker(platform.ArtisanService)
	for _, env := range []map[string]string{p.apiEnv[platform.PaymentService], p.env[platform.PaymentService]} {
		env["PAYMENT_PROVIDER_CONFIG"] = originalInstrumentRefundConfig(p.paystack, env["PAYMENT_PROVIDER_CONFIG"], "test-only-projects")
	}
	p.startAPI(platform.PaymentService)
	p.restartWorker(platform.PaymentService)
	trades := j.solarRules("ARTISAN")
	company := j.solarCompany("SITE", j.solarRules("VENDOR"), trades)
	fitting := company.quoted(trades)
	providerTestPolicy(t, p, "ARTISAN_TRADE", domainkit.TradeMilestone, "SERVICE", "MILESTONE")

	ada, eve := p.shopper("ada.builds@site.cross"), p.shopper("eve.looks@site.cross")
	plot := p.managedListingOf(t, "site", "SALE", []string{"property.view"}, 0)
	purchase := ada.buys(plot)
	if n := len(eve.items("/acquisitions")); n != 0 {
		t.Fatalf("a stranger reads %d purchases", n)
	}

	// Buying is not yet a right to build. Staff read the papers.
	const budget = 40_000_000_00
	plan := fields{"acquisition_id": purchase, "title": "Six flats", "kind": "NEW_BUILD", "budget_minor": budget, "starts_on": onDay(0), "ends_on": onDay(300), "brief": fields{"purpose": "Homes to live in and to let", "storeys": 3}}
	eve.call(404, "POST", "/projects", plan)
	project := ada.call(201, "POST", "/projects", plan)
	path := "/projects/" + idIn(project)
	read := func() fields { t.Helper(); return ada.call(200, "GET", path, nil) }
	act := func(want int, step string, body fields) fields {
		t.Helper()
		return ada.call(want, "POST", path+step, body)
	}
	act(409, "/start", fields{"version": project["version"]})
	ada.call(200, "POST", "/acquisitions/"+purchase+"/sharing-consents", fields{"documents": true, "consent_text_version": "2026-12-purchase-sharing"})
	deed := p.upload(ada.token, "DOCUMENT", "deed.pdf", "application/pdf", pdf("registered deed"), fields{"document_type": "DEED_OF_ASSIGNMENT"})
	bought := ada.call(200, "GET", "/acquisitions/"+purchase, nil)
	bought = ada.call(200, "POST", "/acquisitions/"+purchase+"/reviews", fields{"version": bought["version"], "evidence": []ids.ID{deed}, "ask_to_build": true})
	var checks []fields
	for _, code := range []string{"HOLDER_IDENTITY", "AUTHORITY_TO_OFFER", "TITLE_DOCUMENT", "DUPLICATES_AND_CONFLICTS"} {
		checks = append(checks, fields{"code": code, "outcome": "SATISFIED", "method": "DOCUMENT_REVIEW", "note": "Read the papers and compared the records."})
	}
	p.decides("/purchases/"+purchase+"/decision", fields{"version": bought["version"], "decision": "CLEAR", "reason": "Deed and survey agree with the sale", "checks": checks, "build": "CONFIRM", "build_until": time.Now().AddDate(1, 0, 0)})
	units := []fields{{"kind": "BUILDING", "code": "A", "name": "Block A"}}
	for _, n := range []string{"1", "2", "3", "4", "5", "6"} {
		units = append(units, fields{"kind": "UNIT", "code": "A" + n, "in": "A", "name": "Flat " + n, "floor": 1, "bedrooms": 3, "bathrooms": 2, "area_sqm": 120})
	}
	v := act(200, "/units", fields{"version": read()["version"], "units": units})
	act(200, "/start", fields{"version": v["version"]})

	// The contractor and the inspector are independent of each other.
	builder, builderID := p.licensed("build@site.cross", "PRINCIPAL_CONTRACTOR", "PC-NG-8391")
	inspector, inspectorID := p.licensed("inspect@site.cross", "INSPECTOR", "IN-NG-5721")
	const materials, labour = 200000, 150000
	v = act(200, "/works", fields{"contractor_account_id": builderID, "inspector_account_id": inspectorID, "scope": "Build six flats and fit their solar system", "budget_minor": materials + labour, "expires_at": time.Now().UTC().AddDate(0, 6, 0).Truncate(time.Second)})
	works := v["works"].([]any)[0].(fields)
	worksPath := "/works/" + idIn(works)
	sealed := fields{"version": works["version"], "digest": works["digest"]}
	ada.signedInLongAgo()
	act(403, worksPath+"/approve", sealed)
	ada.stepUp()
	v = act(200, worksPath+"/approve", sealed)
	works = v["works"].([]any)[0].(fields)

	pro := func(token, method, to string, body any, want int) response {
		t.Helper()
		return mustStatus(t, p.as(token, method, "/api/v1/professional-services"+to, body), want)
	}
	// Approval seals another version: what was only proposed binds nobody.
	pro(builder, "POST", "/project-contracts", fields{"source_domain": platform.DomainMarketplace, "grant_id": works["id"], "digest": sealed["digest"]}, 403)
	pro(builder, "POST", "/project-contracts", fields{"source_domain": platform.DomainMarketplace, "grant_id": works["id"], "digest": works["digest"]}, 201)
	contract := "/project-contracts/" + works["contract_id"].(string)
	lines := []domainkit.ProjectLine{
		{ID: ids.New(), Kind: domainkit.ProjectMaterial, Type: ids.MustParse(kitType), Specification: "Solar starter kit", Unit: "PIECE", Quantity: "2", Ceiling: materials, InvoiceRequired: true},
		{ID: ids.New(), Kind: domainkit.ProjectTrade, Type: ids.MustParse(installerType), Specification: "Fit the solar system", Unit: "HOUR", Quantity: "2", Ceiling: labour}}
	pro(builder, "POST", contract+"/boq", fields{"version": 1, "lines": lines}, 200)
	// The customer sees quantities only after the independent review.
	ada.call(403, "GET", path+worksPath+"/quantities", nil)
	proposed := list(p.checked(pro(inspector, "GET", "/project-contracts", nil, 200), 200))[0].(fields)["schedule"].(fields)
	review := fields{"version": 2, "decision": "APPROVED", "digest": proposed["digest"], "reason": "The quantities fit the drawings"}
	pro(builder, "POST", contract+"/review", review, 403)
	pro(inspector, "POST", contract+"/review", review, 200)
	shown := ada.call(200, "GET", path+worksPath+"/quantities", nil)
	act(200, worksPath+"/quantities", fields{"version": shown["boq_version"], "digest": shown["digest"]})
	schedule := dataOf[domainkit.ProjectSchedule](t, p.signedCall(platform.PropertyOperationsService, platform.ProfessionalServicesService, serviceauth.Delegation{}, "GET", "/internal/v1/professionals"+contract+"/schedule?digest="+shown["digest"].(string), nil, ""))

	// Site work: reported by the builder, sent back once, inspected and only
	// then accepted by the customer.
	v = act2(ada, "PUT", path+"/milestones", fields{"version": read()["version"], "milestones": []fields{{"works_id": works["id"], "name": "Structure", "needs": []string{"PHOTO"}, "starts_on": onDay(0), "ends_on": onDay(60), "cost_minor": materials + labour}}})
	stage := v["milestones"].([]any)[0].(fields)
	site := func(token, action string, version, want int, files ...fields) {
		t.Helper()
		body := fields{"action": action, "milestone_id": stage["id"], "version": version, "text": "Looked at it on site"}
		if len(files) > 0 {
			body["files"] = files
		}
		pro(token, "POST", contract+"/site", body, want)
	}
	decide := func(want int, version int, action string) {
		t.Helper()
		act(want, "/milestones/"+idIn(stage)+"/decision", fields{"version": version, "action": action, "note": "Seen on site"})
	}
	site(builder, "START", 1, 200)
	picture := p.upload(builder, "DOCUMENT", "structure.pdf", "application/pdf", pdf("Site photograph"), fields{"document_type": "SURVEY_REPORT"})
	site(builder, "REPORT", 2, 200, fields{"kind": "PHOTO", "title": "Structure", "media_id": picture})
	decide(409, 3, "ACCEPT")
	site(inspector, "FAIL", 3, 200)
	decide(200, 4, "REWORK")
	site(builder, "START", 5, 200)
	site(builder, "REPORT", 6, 200)
	site(inspector, "PASS", 7, 200)
	decide(200, 8, "ACCEPT")
	var picked string
	for _, x := range read()["files"].([]any) {
		picked = idIn(x.(fields))
	}
	if link := ada.call(200, "GET", path+"/files/"+picked+"/link", nil); link["url"] == nil {
		t.Fatalf("the customer cannot open the photograph: %v", link)
	}

	// Materials from the shop, and the artisan of the same company.
	company.supplies(builder, inspector, schedule)
	taken := exerciseProjectTrade(t, p, schedule, fitting, j.owner, builder, inspector, func(name, purpose, booking string) ids.ID {
		return ids.MustParse(j.workspaceUpload(name, purpose, "", "", booking))
	})
	current := dataOf[struct {
		Version int64                    `json:"version"`
		Outcome domainkit.ProjectOutcome `json:"outcome"`
	}](t, pro(builder, "GET", contract+"/handover", nil, 200))
	if !current.Outcome.Valid(schedule, time.Now().UTC()) || current.Outcome.Total != materials+labour {
		t.Fatalf("unreconciled project %+v", current.Outcome)
	}
	submitted := dataOf[domainkit.ProjectHandover](t, pro(builder, "POST", contract+"/handover", fields{"version": current.Version, "digest": current.Outcome.Digest, "reason": "All six flats are finished"}, 200))
	finding := fields{"version": submitted.Version, "digest": submitted.Digest, "decision": "APPROVED", "reason": "The works follow the drawings"}
	pro(builder, "POST", contract+"/handover/review", finding, 403)
	approved := dataOf[domainkit.ProjectHandover](t, pro(inspector, "POST", contract+"/handover/review", finding, 200))

	// The contractor asks for more time; only the customer agrees to it.
	pro(builder, "POST", contract+"/site", fields{"action": "ASK_CHANGE", "change": fields{"kind": "TIME", "reason": "The rain cost us two weeks", "ends_on": onDay(310)}}, 200)
	change := ada.list(path + "/changes")[0]
	if change["state"] != "PROPOSED" {
		t.Fatalf("the change that was asked for %v", change)
	}
	act(200, "/changes/"+idIn(change)+"/answer", fields{"version": change["version"], "accept": true, "note": "Agreed"})
	act(200, "/changes", fields{"kind": "COST", "amount_minor": 1_000_000_00, "reason": "A better roof"})
	if b := ada.call(200, "GET", path+"/budget", nil); b["original_budget_minor"] != float64(budget) || b["budget_minor"] != float64(budget+1_000_000_00) {
		t.Fatalf("budget after the change %v", b)
	}
	for _, part := range []string{"/works", "/milestones", "/files", "/changes", "/inspections"} {
		if len(ada.list(path+part)) == 0 {
			t.Fatalf("%s of the project is empty", part)
		}
	}
	// A second contract is ended before it began: its people see nothing.
	act(200, "/works", fields{"contractor_account_id": builderID, "inspector_account_id": inspectorID, "scope": "Build a wall", "budget_minor": 100000, "expires_at": time.Now().UTC().AddDate(0, 1, 0).Truncate(time.Second)})
	for _, w := range ada.list(path + "/works") {
		if w["id"] != works["id"] {
			act(200, "/works/"+idIn(w)+"/revoke", fields{"version": w["version"], "digest": w["digest"], "reason": "No wall is needed"})
		}
	}

	returned := ada.pays(path, works, company, 20000, eve)
	ada.pays(path, works, company, 50000, nil)
	eve.call(404, "GET", returned, nil)
	if n := len(ada.list(path + "/charges?works_id=" + idIn(works))); n != 2 {
		t.Fatalf("%d payments of the contract", n)
	}
	act(200, "/handover", fields{"works_id": works["id"], "version": approved.Version, "digest": approved.Digest})

	// After the handover the builder must repair what is wrong.
	receipt := ada.call(200, "GET", path+"/handover?works_id="+idIn(works), nil)
	acceptance, _ := receipt["acceptance_id"].(string)
	if acceptance == "" {
		t.Fatalf("the accepted handover has no reference: %v", receipt)
	}
	photo := fields{"works_id": works["id"], "request_id": taken.Request, "booking_id": taken.Booking, "report_digest": taken.Digest, "phase": taken.Phase}
	if link := ada.call(200, "POST", path+"/handover/photo", photo); link["url"] == nil {
		t.Fatalf("the picture of the finished works opens as %v", link)
	}
	eve.call(404, "POST", path+"/handover/photo", photo)
	defect := fields{"works_id": works["id"], "reference": ids.New(), "acceptance_id": acceptance, "handover_digest": approved.Digest, "issue": "One panel is loose"}
	for range 2 { // a repeated report is one report
		ada.call(201, "POST", path+"/defects", defect)
	}
	if n := len(ada.items(path + "/defects?works_id=" + idIn(works))); n != 1 {
		t.Fatalf("%d defects", n)
	}

	var built []fields
	for _, x := range read()["units"].([]any) {
		built = append(built, fields{"id": x.(fields)["id"], "built": true})
	}
	manual := p.upload(ada.token, "DOCUMENT", "manual.pdf", "application/pdf", pdf("solar manual"), fields{"document_type": "MANUAL"})
	act(200, "/files", fields{"kind": "MANUAL", "title": "Manual of the solar system", "media_id": manual})
	done := act(200, "/complete", fields{"version": read()["version"], "units": built})
	if done["state"] != "COMPLETED" {
		t.Fatalf("project %v", done["state"])
	}
	act(200, "/aftercare", fields{"kind": "SERVICING", "title": "Service the solar system", "due_on": onDay(90), "every_days": 90})
	care := ada.list(path + "/aftercare")[0]
	act(200, "/aftercare/"+idIn(care)+"/done", fields{"version": care["version"], "reason": "Cleaned the panels"})
	if n := len(ada.list(path + "/aftercare")); n != 2 {
		t.Fatalf("%d services: a repeated one has its next date", n)
	}
	ada.claims(plot, path)
	ada.readsEverything()
	ada.underLoad([]string{"/properties/search?journey=LAND&limit=20", "/saved-searches", "/catalogue/products?limit=20", "/home", "/me", "/alerts", "/account-links", "/transactions", "/payments/statement"},
		[]string{path, path + "/budget", path + "/charges?works_id=" + idIn(works), path + "/orders?works_id=" + idIn(works), returned, "/acquisitions/" + purchase, "/acquisitions/" + purchase + "/history"})
}

// act2 is a call with another method than POST.
func act2(s *shopper, method, path string, body fields) fields {
	s.p.t.Helper()
	return s.call(200, method, path, body)
}

// supplies takes the material line from the request to the matched invoice.
func (c solarCompany) supplies(builder, inspector string, plan domainkit.ProjectSchedule) {
	t := c.t
	t.Helper()
	const base = "/api/v1/professional-services/project-supply"
	line, now := plan.Lines[0], time.Now().UTC()
	pro := func(token, path string, body any, want int) response {
		t.Helper()
		return mustStatus(t, c.as(token, "POST", base+path, body), want)
	}
	ask := domainkit.ProjectRequest{Line: line.ID, Contract: plan.Grant.Contract, Digest: plan.Digest, Listings: []ids.ID{ids.MustParse(c.product)}, Deadline: now.Add(12 * time.Minute)}
	pro(inspector, "/requests", ask, 403)
	id := idIn(c.checked(pro(builder, "/requests", ask, 201), 201))
	seller := providerPrefix + "/vendor/project-supply/" + id
	bid := c.request(c.owner, "POST", seller+"/bids", fields{"listing_id": c.product, "listing_version": 1, "variant_id": c.sku, "lot_id": c.lot, "quantity": line.Quantity, "amount_minor": line.Ceiling, "expires_at": now.Add(10 * time.Minute), "terms": "Same day delivery"}, 201)
	award := c.checked(pro(builder, "/"+id+"/awards", fields{"version": 1, "offer_id": bid["id"], "amount_minor": line.Ceiling}, 201), 201)
	c.request(c.owner, "POST", seller+"/dispatch", fields{"version": 1, "order_id": award["id"]}, 200)
	invoice := dataOf[domainkit.ProjectMatchInput](t, mustStatus(t, c.as(c.owner, "POST", seller+"/invoices", fields{"order_id": award["id"], "version": 2, "reference": ids.New(), "quantity": line.Quantity, "amount_minor": line.Ceiling}), 201))
	for i, step := range []string{"receipts", "usage"} {
		pro(builder, "/"+id+"/"+step, fields{"order_id": award["id"], "version": i + 3, "reference": ids.New(), "action": []string{"RECEIVE", "CONSUME"}[i], "quantity": line.Quantity, "reason": line.Specification}, 200)
	}
	invoice.Order, invoice.Version = ids.MustParse(award["id"].(string)), 5
	pro(inspector, "/"+id+"/match-invoice", invoice, 404)
	pro(builder, "/"+id+"/match-invoice", invoice, 200)
}

// pays approves one exact payment for the accepted visit, lets the test rail
// collect it and sets it aside for the artisan. Then it is released, or, with
// a stranger to try first, half of it goes back to the customer; the result is
// the path of that refund.
func (s *shopper) pays(path string, works fields, company solarCompany, amount int64, stranger *shopper) string {
	p, t := s.p, s.p.t
	t.Helper()
	query := "?works_id=" + url.QueryEscape(idIn(works))
	var visit fields
	for _, x := range s.items(path + "/orders" + query) {
		if v := x.(fields); v["kind"] == domainkit.ProjectTrade {
			visit = v
		}
	}
	if visit == nil {
		t.Fatal("the accepted visit is not payable")
	}
	terms := s.call(200, "POST", path+"/charges/terms", fields{"works_id": works["id"], "reference_id": visit["reference_id"], "phase": "MILESTONE", "amount_minor": amount})
	charge := s.call(201, "POST", path+"/charges", terms)
	if charge["state"] != "APPROVED" {
		t.Fatalf("charge %v", charge)
	}
	at := path + "/charges/" + charge["charge_id"].(string)
	named := fields{"works_id": works["id"]}
	// Payment keeps the money of a project only for a person who was checked.
	if stranger != nil {
		s.call(409, "POST", at+"/checkout", named)
		s.proves()
	}
	// Nor before the artisan has agreed to receive exactly this payment.
	if r := p.as(s.token, "POST", "/api/v1/marketplace"+at+"/checkout", named); r.status != 409 || !strings.Contains(string(r.body), "SELLER_NOT_READY") {
		t.Fatalf("unconfirmed payment %d %s", r.status, r.body)
	}
	company.stepUp()
	money := providerPrefix + "/project-supply/" + visit["reference_id"].(string)
	waiting := func() fields {
		t.Helper()
		found := list(company.request(company.owner, "GET", money+"/payments", nil, 200))
		for _, x := range found {
			if x.(fields)["charge_id"] == charge["charge_id"] {
				return x.(fields)
			}
		}
		t.Fatalf("payments shown to the artisan %v", found)
		return nil
	}
	asked := waiting()
	if asked["state"] != "AWAITING_YOU" || asked["amount_minor"] != charge["amount_minor"] {
		t.Fatalf("payment shown to the artisan %v", asked)
	}
	confirm := fields{}
	for _, k := range []string{"source_domain", "sponsor_id", "grant_id", "charge_id", "digest"} {
		confirm[k] = asked[k]
	}
	if x := company.request(company.owner, "POST", money+"/earnings", confirm, 200); x["earnings_ready"] != true || waiting()["state"] != "CONFIRMED" {
		t.Fatalf("the artisan cannot be paid: %v", x)
	}
	open := s.call(200, "POST", at+"/checkout", named)
	link, _ := open["checkout"].(fields)
	ref := strings.TrimPrefix(link["checkout_url"].(string), "https://checkout.paystack.test/")
	read := func() fields { t.Helper(); return s.call(200, "GET", at+query, nil) }
	if !p.paystack.pay(ref, "success") {
		t.Fatalf("checkout %v", open)
	}
	// The customer comes back from the payment page, or goes offline. Neither
	// proves a payment; only the provider's own answer does.
	if x, _ := read()["payment"].(fields); x["funding_confirmed"] == true {
		t.Fatal("funded without evidence")
	}
	if r := p.paystack.webhook(t, p.gateway, p.providerAccount, "charge.success", ref); r.status >= 300 {
		t.Fatal(r.status, string(r.body))
	}
	paid := func(what string, ok func(fields) bool) {
		t.Helper()
		eventually(t, 90*time.Second, what, func() bool {
			x, _ := read()["payment"].(fields)
			return x != nil && ok(x)
		})
	}
	paid("the collection", func(x fields) bool { return x["collection_state"] == "VERIFIED_SUCCESS" })
	p.checked(p.signedCall(platform.AdminService, platform.PaymentService, serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: ids.New()}, "POST", "/internal/v1/transaction-funding", fields{
		"intent_id": link["intent_id"], "settlement_ref": p.paystack.settle(ref), "cash_evidence_ref": "test-bank-" + link["intent_id"].(string), "approvers": []string{"finance-a", "finance-b"},
	}, ids.New().String()), 200)
	paid("the funding", func(x fields) bool { return x["funding_confirmed"] == true })
	s.call(200, "POST", at+"/set-aside", named)
	paid("money set aside for the artisan", func(x fields) bool { return x["set_aside"] == true })
	if stranger != nil {
		return s.takesBack(at, query, ref, amount, stranger)
	}
	// What came back of an earlier payment is not counted as paid.
	before := s.call(200, "GET", path+"/budget", nil)
	s.call(200, "POST", at+"/release", named)
	if b := s.call(200, "GET", path+"/budget", nil); b["paid_minor"] != float64(10000+amount) {
		t.Fatalf("budget %v before and %v after %v", before, b, terms)
	}
	return ""
}

// takesBack returns half of a payment that waits for the artisan. People
// decide it in Payment; the customer follows it and nobody else does. A refund
// the bank did not take is never shown as money that came back.
func (s *shopper) takesBack(at, query, ref string, amount int64, stranger *shopper) string {
	p, t := s.p, s.p.t
	t.Helper()
	var business, line string
	if err := p.paymentDB.Pool.QueryRow(t.Context(), `SELECT q.business_ref,l.line_id::text FROM payment_intents i JOIN locked_quotes q ON q.quote_id=i.locked_quote_id
 JOIN allocation_snapshots a ON a.intent_id=i.intent_id JOIN allocation_lines l ON l.allocation_id=a.allocation_id WHERE i.intent_id=$1`, ref[len("cf-"):]).Scan(&business, &line); err != nil {
		t.Fatal(err)
	}
	finance := serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: ids.New()}
	ask := func(path string, body any) response {
		return p.signedCall(platform.AdminService, platform.PaymentService, finance, "POST", "/internal/v1/"+path, body, ids.New().String())
	}
	admin := func(path string, body any) fields { t.Helper(); return p.checked(ask(path, body), 200) }
	admin("remedy-policies", fields{"policy_id": p.policyOf(ref), "approval_ref": "test-project-review", "claim_seconds": 3600, "challenge_seconds": 3600, "review_seconds": 3600, "refund_seconds": 3600, "escalation_seconds": 3600,
		"reserve_extension_seconds": 3600, "notice_seconds": 3600, "cooling_seconds": 60, "dual_above_minor": 1, "allow_uncontested": true, "refund_strategies": []string{"ORIGINAL_INSTRUMENT"}, "evidence_services": []string{string(platform.MarketplaceService)}})
	// decided is a closed case about a part of the payment and the order to
	// return it; the refund is only reserved after it.
	decided := func(part int64) fields {
		t.Helper()
		evidence, matter := ids.New(), ids.New()
		p.checked(p.signedCall(platform.MarketplaceService, platform.PaymentService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: s.account}, "POST", "/internal/v1/remedy-evidence", fields{"evidence_id": evidence, "business_ref": business, "reference": "returned:" + matter.String(), "version": "1",
			"actor_ref": "marketplace:" + s.account.String(), "hash_ref": fmt.Sprintf("%x", sha256.Sum256([]byte(business+":"+matter.String()))), "observed_at": time.Now().Add(-time.Second), "expires_at": time.Now().Add(time.Hour)}, ids.New().String()), 200)
		authority := "project-refund:" + matter.String()
		admin("financial-cases", fields{"case_id": matter, "line_id": line, "kind": "REFUND_REVIEW", "contested_minor": part, "claimant_ref": "marketplace:" + s.account.String(), "respondent_ref": "artisan", "authority_ref": authority, "reason_ref": "returned-to-customer", "evidence_ids": []ids.ID{evidence}})
		admin("financial-case-facts", fields{"case_id": matter, "fact_id": ids.New(), "kind": "REVIEW", "actor_ref": "reviewer", "authority_ref": authority, "reason_ref": "checked", "evidence_ids": []ids.ID{evidence}})
		admin("financial-case-decisions", fields{"case_id": matter, "fact_id": ids.New(), "kind": "DECISION", "actor_ref": "decision-maker", "authority_ref": authority, "reason_ref": "return-payer", "evidence_ids": []ids.ID{evidence},
			"outcome": "RETURN_TO_PAYER", "reviewer_ref": "reviewer", "executor_ref": "executor", "approvers": []string{"approver-a", "approver-b"}})
		order := fields{"case_id": matter, "line_id": line, "amount_minor": part + 1, "destination_strategy": "ORIGINAL_INSTRUMENT", "authority_ref": authority, "approvers": []string{"approver-a", "approver-b"}, "evidence_ids": []ids.ID{evidence}}
		if r := ask("refunds", order); r.status < 400 || r.status >= 500 {
			t.Fatalf("more than was decided went back: %d %s", r.status, r.body)
		}
		order["amount_minor"] = part
		return admin("refunds", order)
	}
	read := func(path string) fields { t.Helper(); return s.call(200, "GET", path+query, nil) }
	receipt := func(v fields) fields { return v["receipt"].(fields) }

	first := decided(amount / 2)
	id := first["refund_id"].(string)
	path := at + "/refunds/" + id
	stranger.call(404, "GET", path+query, nil)
	s.call(404, "GET", at+"/refunds/"+ids.New().String()+query, nil)
	if v := read(path); v["state"] != "RESERVED" || v["amount_minor"] != float64(amount/2) || v["currency"] != "NGN" || receipt(v)["refunded_minor"] != 0.0 || receipt(v)["refund_pending_minor"] != float64(amount/2) {
		t.Fatalf("a refund that waits %v", v)
	}
	admin("refunds/"+id+"/submit", nil)
	if v := read(path); v["state"] == "CONFIRMED_REFUNDED" || receipt(v)["refunded_minor"] != 0.0 {
		t.Fatalf("sending a refund is not its arrival: %v", v)
	}
	// The provider may tell it again and again; the money came back once.
	for range 2 {
		admin("refunds/"+id+"/resolve", nil)
		if v := read(path); v["state"] != "CONFIRMED_REFUNDED" || receipt(v)["refunded_minor"] != float64(amount/2) || receipt(v)["refund_pending_minor"] != 0.0 {
			t.Fatalf("the refund that arrived %v", v)
		}
	}
	for _, secret := range []string{"approver-a", "payer_wallet", "provider_reference", line} {
		if strings.Contains(asText(read(path)), secret) {
			t.Fatalf("the customer reads %s", secret)
		}
	}

	// The bank refuses the next part.
	second := decided(amount / 10)["refund_id"].(string)
	admin("refunds/"+second+"/submit", nil)
	p.paystack.mu.Lock()
	for k, x := range p.paystack.refunds {
		if !x.Confirmed && x.Charge == ref {
			x.Refused = true
			p.paystack.refunds[k] = x
		}
	}
	p.paystack.mu.Unlock()
	_ = ask("refunds/"+second+"/resolve", nil)
	if v := read(at + "/refunds/" + second); v["state"] == "CONFIRMED_REFUNDED" || receipt(v)["refunded_minor"] != float64(amount/2) {
		t.Fatalf("a refused refund %v", v)
	}
	return path + query
}

// buyerSpace is a buyer's own place in Property Operations: another address,
// a verified identity, a personal workspace and a link by Ownesto ID.
type buyerSpace struct {
	home             *linker
	own, space, open string
}

func (s *shopper) opensSpace(home *linker) buyerSpace {
	p, t := s.p, s.p.t
	t.Helper()
	b := buyerSpace{home: home, own: home.user.origin(p, ids.Nil)}
	doc := p.upload(b.own, "VERIFICATION_DOCUMENT", "identity.pdf", "application/pdf", pdf("buyer identity"), fields{"document_type": "NATIONAL_ID", "access_classification": "DOMAIN_RESTRICTED"})
	p.checked(p.as(b.own, "POST", "/api/v1/owner/verification", fields{"evidence": []fields{{"media_id": doc, "evidence_type": "ID_DOCUMENT_FRONT"}}}), 201)
	eventually(t, 60*time.Second, "the buyer's identity verified", func() bool {
		return strings.Contains(string(p.as(b.own, "GET", "/api/v1/owner/verification", nil).body), `"status":"VERIFIED"`)
	})
	b.space = p.link(home, "POST", "/workspaces/import-origin", fields{"origin": "OWNER"}, 200)["id"].(string)
	b.open = p.link(home, "POST", "/workspaces/"+b.space+"/switch", nil, 200)["access_token"].(string)
	if n := len(b.candidates(p)); n != 0 {
		t.Fatalf("%d purchases without a link", n)
	}
	p.link(home, "POST", "/link-requests", fields{"target_product": platform.DomainMarketplace, "ownesto_id": s.id, "purpose": "Manage what I bought", "scopes": []string{"identity.status", "profile.basic", "acquisitions.read"}}, 202)
	p.approveLink(s.linker, home.id)
	return b
}

func (b buyerSpace) candidates(p *crossEnv) []any {
	p.t.Helper()
	return list(p.link(b.home, "GET", "/property-claims/candidates", nil, 200))
}

// start names the one purchase that waits and asks for it in a workspace.
func (b buyerSpace) start(p *crossEnv, space string) response {
	p.t.Helper()
	found := b.candidates(p)
	if len(found) != 1 {
		p.t.Fatalf("purchases of the linked account: %v", found)
	}
	c := found[0].(fields)
	return p.linkCall(b.home, "POST", "/property-claims", fields{"candidate_ref": c["candidate_ref"], "consent_ref": c["consent_ref"], "expected_version": c["expected_version"], "workspace_id": space}, "e2e-"+ids.New().String())
}

func (b buyerSpace) receives(p *crossEnv, space string) {
	p.t.Helper()
	claim := p.checked(b.start(p, space), 201)
	claim = p.link(b.home, "POST", "/property-claims/"+idIn(claim)+"/confirm", fields{"version": claim["version"]}, 200)
	decided := p.decides("/claims/"+idIn(claim)+"/decision", fields{"version": claim["version"], "decision": "APPROVE", "reason_code": "PURCHASE_PROVEN", "reason": "The purchase, the buyer and the papers agree"})
	if decided["state"] != "ATTACHED" {
		p.t.Fatalf("claim %v", decided)
	}
}

// claims opens Property Operations with another email address, links it by
// Ownesto ID and receives exactly what was bought and built.
func (s *shopper) claims(m managedListing, project string) {
	p, t := s.p, s.p.t
	t.Helper()
	b := s.opensSpace(p.linker(platform.DomainPropertyOperations, "ada.home@site.cross"))
	own, space, open := b.own, b.space, b.open
	units := func(token string) response {
		return p.as(token, "GET", "/api/v1/owner/properties/"+m.propertyID.String()+"/units", nil)
	}
	mustStatus(t, units(own), 404)
	b.receives(p, space)
	// The same parcel, with the flats that stand on it. Nothing was made twice.
	var page []fields
	mustStatus(t, units(own), 200).data(t, &page)
	names := map[any]bool{}
	for _, u := range page {
		if u["unit_type"] == "UNIT" {
			names[u["label"]] = true
		}
	}
	if len(names) != 6 {
		t.Fatalf("flats %v", page)
	}
	if n := len(s.call(200, "POST", project+"/units/record", nil)["units"].([]any)); n != 7 {
		t.Fatalf("%d buildings and flats in the project", n)
	}
	var again []fields
	if mustStatus(t, units(own), 200).data(t, &again); len(again) != len(page) {
		t.Fatalf("a repeated record made %d of %d", len(again), len(page))
	}
	var parcels []fields
	mustStatus(t, p.as(own, "GET", "/api/v1/owner/properties", nil), 200).data(t, &parcels)
	if len(parcels) != 1 || parcels[0]["id"] != m.propertyID.String() {
		t.Fatalf("the new owner has %v", parcels)
	}
	papers := mustStatus(t, p.as(own, "GET", "/api/v1/owner/properties/"+m.propertyID.String()+"/passport", nil), 200)
	var passport struct {
		Sections struct {
			Construction []fields `json:"construction"`
			Purchases    []fields `json:"purchases"`
		} `json:"sections"`
	}
	papers.data(t, &passport)
	if len(passport.Sections.Construction) != 1 {
		t.Fatalf("construction records %s", papers.body)
	}
	built := passport.Sections.Construction[0]
	if len(built["units"].([]any)) != 7 {
		t.Fatalf("the passport names %v", built["units"])
	}
	manual := ""
	for _, x := range built["papers"].([]any) {
		if x.(fields)["kind"] == "MANUAL" {
			manual = idIn(x.(fields))
		}
	}
	file := "/api/v1/property-operations/workspaces/" + space + "/construction-files/" + manual
	if link := mustStatus(t, p.as(open, "GET", file, nil), 200); !strings.Contains(string(link.body), "url") {
		t.Fatalf("the manual opens as %s", link.body)
	}
	// The new owner lets a manager in through Property Operations, and out
	// again. Marketplace gives the manager nothing.
	mgrTok, mgr := p.domainAccount(platform.DomainPropertyManager, "keeper@site.cross")
	kept := p.ownerOffer(t, managedListing{tok: own, mgrTok: mgrTok, mgrEmail: "keeper@site.cross", propertyID: m.propertyID}, mgr, []string{"property.view", "maintenance.request"}, 0, true)
	acting := serviceauth.Delegation{ActorDomain: platform.DomainPropertyManager, ActorID: mgr}
	managed := func(want int) {
		t.Helper()
		if r := p.actor(platform.PropertyManagerService, acting, "GET", "/managed/properties/"+m.propertyID.String(), nil); r.status != want {
			t.Fatalf("the manager reads %d, want %d: %s", r.status, want, r.body)
		}
	}
	managed(200)
	if r := p.as(mgrTok, "GET", "/api/v1/owner/properties/"+m.propertyID.String()+"/passport", nil); r.status < 400 {
		t.Fatalf("a manager opened the owner's papers: %d", r.status)
	}
	p.ownerCommand(own, "/manager-assignments/"+kept.assignmentID+"/revoke", fields{"reason_code": "OWNER_DECISION"})
	managed(404)
	// The seller lost the plot at the same moment.
	if r := units(m.tok); strings.Contains(string(r.body), "Flat 1") || strings.Contains(string(r.body), "Block A") {
		t.Fatalf("the seller reads what was built after the sale: %s", r.body)
	}
	if r := p.as(m.tok, "POST", "/api/v1/owner/properties/"+m.propertyID.String()+"/units", fields{"label": "Mine again", "unit_type": "UNIT"}); r.status < 400 {
		t.Fatalf("the seller still changes the plot: %d", r.status)
	}
}
