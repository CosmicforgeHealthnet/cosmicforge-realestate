package e2e

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// unified is one person who signs in to Property Operations only. Its
// embedded member carries the token of the selected workspace.
type unified struct {
	member
	who *bizUser
}

func (p *crossEnv) canonical(token, method, path string, body any, status int) fields {
	p.t.Helper()
	r := p.as(token, method, reviewPOPrefix+path, body)
	if r.status != status {
		p.t.Fatalf("%s %s: %d %s, want %d", method, path, r.status, r.body, status)
	}
	if strings.Contains(string(r.body), "refresh_token") && !strings.Contains(path, "/auth/") {
		p.t.Fatal("tokens outside sign-in")
	}
	var out fields
	_ = json.Unmarshal(dataRaw(r), &out)
	return out
}

// adopt imports a verified legal context and returns its workspace.
func (u *unified) adopt(origin, role string) string {
	u.p.t.Helper()
	ws := u.p.canonical(u.who.current(u.p), "POST", "/workspaces/import-origin", fields{"origin": origin}, 200)
	if ws["role"] != role {
		u.p.t.Fatalf("workspace role %v, want %s", ws["role"], role)
	}
	return ws["id"].(string)
}

// in selects a workspace; view is the API of its kind.
func (u *unified) in(workspace, view string) {
	u.p.t.Helper()
	u.token = u.p.canonical(u.who.current(u.p), "POST", "/workspaces/"+workspace+"/switch", nil, 200)["access_token"].(string)
	u.base = reviewPOPrefix + "/" + view
}

// confirms repeats the person's second factor, which serves every workspace.
func (u *unified) confirms() {
	u.p.t.Helper()
	if time.Since(u.who.mfaAt) < 4*time.Minute {
		return
	}
	u.p.canonical(u.token, "POST", "/auth/step-up", fields{"method": "TOTP", "code": u.who.code(u.p.t)}, 200)
	u.who.mfaAt = time.Now()
}

func (u *unified) professionals() *member {
	return &member{p: u.p, token: u.token, base: u.base + "/professional-services"}
}

// TestProfessionalUnifiedIdentityRealProcess is PS-J11: one Property
// Operations sign-in reaches the professional work of the person's own
// property and of their company. The professional keeps a sign-in of their
// own. Registration, second factors, KYB, title, workspaces, consents and
// approvals all come from public steps through the gateway.
func TestProfessionalUnifiedIdentityRealProcess(t *testing.T) {
	if !consolidatePropertyOperations() {
		t.Skip("requires the unified Property Operations sign-in")
	}
	// The final sign-in verifies both contacts. Capture email and SMS locally.
	p := startCrossPlatformWithDelivery(t, true, "", true)
	p.professionalFees()
	law := p.expert("unified@law.cross")
	law.qualify("LAWYER")
	offering := law.draft("TITLE_SEARCH")
	law.ok("POST", "/offerings/"+offering+"/publish", nil)
	law.earns()
	const amount = 5000000

	// The person registers here, not at the earlier Owner API.
	ada := &unified{member: member{p: p}, who: p.personAt("ada-"+ids.New().String()[24:]+"@unified.cross", "Ada Unified")}
	mustStatus(t, p.as("", "POST", reviewPOPrefix+"/auth/login", fields{"email": ada.who.email, "password": "correct horse battery"}), 400)

	// The earlier API works from the same sign-in. It verifies who Ada is and
	// that the house is hers; no professional work below uses it.
	legacy := ada.who.origin(p, ids.Nil)
	paper := p.platformEnv.upload(t, legacy, "VERIFICATION_DOCUMENT", "application/pdf", "NATIONAL_ID", pdf("identity"))
	mustStatus(t, p.as(legacy, "POST", "/api/v1/owner/verification", fields{"evidence": []fields{{"media_id": paper, "evidence_type": "ID_DOCUMENT_FRONT"}}}), 201)
	eventually(t, 45*time.Second, "verified identity", func() bool {
		r := p.as(legacy, "GET", "/api/v1/owner/verification", nil)
		return r.status == 200 && strings.Contains(string(r.body), `"status":"VERIFIED"`)
	})
	deed := p.platformEnv.upload(t, legacy, "DOCUMENT", "application/pdf", "DEED_OF_ASSIGNMENT", pdf("deed"))
	houseSource, _ := p.primaryListing(legacy, "RESIDENTIAL", "APARTMENT", "RENT_LONG_TERM", fields{"furnishing": "SEMI_FURNISHED", "min_term_months": 12},
		fields{"currency": "NGN", "base_amount_minor": 360000000, "base_period": "YEAR", "payment_cycle": "ANNUAL", "deposit_amount_minor": 50000000}, 3, deed)

	// She creates her company with the same sign-in: no second registration, no
	// other credentials. Its verification and records stay its own.
	for _, env := range []map[string]string{p.apiEnv[platform.PropertyOperationsService], p.env[platform.PropertyOperationsService]} {
		env["PROPERTY_OPERATIONS_BUSINESS_VENDOR_ARTISAN_SERVICE_URL"] = p.internal[platform.ArtisanService]
	}
	p.startAPI(platform.BusinessOperationsService)
	p.restartWorker(platform.BusinessOperationsService)
	b, _ := foundCompany(t, p, ada.who, "Unified Suites", "finance:read")
	b.verifyCompany("Unified Suites", "RC4412309")
	b.supplyBusiness()

	adopted := func(u *unified, workspace, origin string, source ids.ID) string {
		t.Helper()
		for _, x := range list(p.canonical(u.token, "GET", "/workspaces/"+workspace+"/properties/origins", nil, 200)) {
			if x.(fields)["source_property_id"] == source.String() {
				id := p.canonical(u.token, "POST", "/workspaces/"+workspace+"/properties/import-origin", fields{"origin": origin, "source_property_id": source}, 200)["id"].(string)
				if id == source.String() {
					t.Fatal("the source property ID became the canonical one")
				}
				return id
			}
		}
		t.Fatalf("%s property is not offered for import", origin)
		return ""
	}
	home := ada.adopt("OWNER", "OWNER")
	ada.in(home, "personal")
	house := adopted(ada, home, "OWNER", houseSource)

	firm := ada.adopt("BUSINESS", "REPRESENTATIVE")
	ada.in(firm, "business")
	hotel := adopted(ada, firm, "BUSINESS", b.property)
	var organisation string
	for _, x := range list(p.canonical(ada.who.current(p), "GET", "/workspaces/origins", nil, 200)) {
		if o, _ := x.(fields)["organisation_id"].(string); o != "" {
			organisation = o
		}
	}

	// A colleague signs in with their own identity and permissions.
	ben := &unified{member: member{p: p}, who: b.approver}
	if ws := ben.adopt("BUSINESS", "STAFF"); ws != firm {
		t.Fatal("colleagues got separate company workspaces")
	}
	ben.in(firm, "business")
	stranger := &unified{member: member{p: p}, who: onboardBusinessAs(t, p, "Rival Suites", "RC4412310").owner}
	stranger.in(stranger.adopt("BUSINESS", "REPRESENTATIVE"), "business")

	approves := func(ask fields, sum int64) string {
		t.Helper()
		ada.confirms()
		action := ask["approval_action"].(string)
		if !b.policies[action+":"] {
			ada.ok("POST", "/approval-policies", fields{"action": action, "risk": "HIGH", "scope_kind": "COMPANY", "levels": []fields{{"capability": "finance:approve", "count": 1, "require_mfa": true}}})
			b.policies[action+":"] = true
		}
		id := idIn(ada.ok("POST", "/approvals", fields{"action": action, "scope_kind": "COMPANY", "scope_id": organisation, "operation": ask["operation"], "reason": "Professional work for the hotel", "amount_minor": sum, "currency": "NGN"})["approval"].(fields))
		decision := fields{"version": 1, "level": 0, "outcome": "APPROVED", "reason": "Checked independently"}
		ada.refused(403, "", "POST", "/approvals/"+id+"/decision", decision) // not her own request
		ben.confirms()
		ben.ok("POST", "/approvals/"+id+"/decision", decision)
		return id
	}

	// engage runs one contract from the request to the paid invoice.
	engage := func(property string, company bool) (mandate, report string) {
		t.Helper()
		client := ada.professionals()
		request := client.request(offering, "TITLE_SEARCH", "OWNER", fields{"property_ref": property})
		q := law.quote(request, amount)
		ada.confirms()
		client.refused(409, "", "POST", "/quotes/"+idIn(q)+"/accept", fields{"digest": strings.Repeat("0", 64), "name": "Ada Unified", "capacity": "Client"})
		stranger.professionals().refused(404, "", "POST", "/quotes/"+idIn(q)+"/accept", accepts(q))
		mandate = law.begins(client.ok("POST", "/quotes/"+idIn(q)+"/accept", accepts(q)))
		report = idIn(law.report(mandate, "TITLE_REPORT", "TITLE_SEARCH", fields{"case_id": law.title(mandate)}))
		client.ok("GET", "/reports/"+report, nil)
		invoice, charge := law.invoice(mandate, amount)
		answer := "/charges/" + idIn(charge) + "/answer"
		yes := fields{"digest": charge["digest"], "approve": true}
		if company {
			ada.confirms()
			client.refused(403, "", "POST", answer, yes) // the company has not approved it
			yes["company_approval_id"] = approves(client.ok("GET", "/charges/"+idIn(charge)+"/company-approval", nil), amount)
			ada.confirms()
		}
		client.ok("POST", answer, yes)
		client.pays(law, invoice, charge, amount)
		return mandate, report
	}

	ada.in(home, "personal")
	client := ada.professionals()
	file := client.sendFile("survey.dwg", "image/vnd.dwg", append([]byte("AC1032"), []byte(strings.Repeat("survey line ", 1<<20))...))
	houseWork, houseReport := engage(house, false)
	ada.in(firm, "business")
	hotelWork, hotelReport := engage(hotel, true)

	t.Run("each workspace sees only its own work", func(t *testing.T) {
		defer func(outer *testing.T) { p.t = outer }(p.t)
		p.t = t
		company := ada.professionals()
		ada.in(home, "personal")
		personal := ada.professionals()
		personal.ok("GET", "/reports/"+houseReport, nil)
		company.ok("GET", "/reports/"+hotelReport, nil)
		for _, x := range []struct {
			who          *member
			path, method string
		}{
			{company, "/reports/" + houseReport, "GET"}, {company, "/mandates/" + houseWork, "GET"}, {company, "/files/" + file, "GET"},
			{personal, "/reports/" + hotelReport, "GET"}, {personal, "/mandates/" + hotelWork, "GET"},
			{stranger.professionals(), "/reports/" + hotelReport, "GET"}, {stranger.professionals(), "/reports/" + houseReport, "GET"},
		} {
			x.who.refused(404, "", x.method, x.path, nil)
		}
		// A property of the other context, or a source ID, opens nothing.
		ask := func(property any) fields {
			return fields{"offering_id": offering, "service": "TITLE_SEARCH", "property_ref": property}
		}
		for _, id := range []any{hotel, houseSource, b.property} {
			personal.refused(404, "", "POST", "/requests", ask(id))
		}
		company.refused(404, "", "POST", "/requests", ask(house))
		// The token of one workspace does not open the routes of the other.
		crossed := &member{p: p, token: company.token, base: personal.base}
		crossed.refused(404, "", "GET", "/reports/"+houseReport, nil)
		// A session without a selected workspace reaches neither.
		mustStatus(t, p.as(ada.who.current(p), "GET", personal.base+"/reports/"+houseReport, nil), 403)
		mustStatus(t, p.as("", "GET", personal.base+"/reports/"+houseReport, nil), 401)
	})
	p.t = t

	t.Run("professionals keep their own sign-in", func(t *testing.T) {
		defer func(outer *testing.T) { p.t = outer }(p.t)
		p.t = t
		for _, r := range []response{
			p.as(ada.token, "GET", law.base+"/mandates/"+houseWork, nil),
			p.as(law.token, "GET", reviewPOPrefix+"/personal/professional-services/mandates/"+houseWork, nil),
			p.as(law.token, "GET", reviewPOPrefix+"/account", nil),
		} {
			if r.status != 401 && r.status != 403 {
				t.Fatalf("one sign-in opened the other service: %d", r.status)
			}
		}
		mustStatus(t, p.as("", "POST", reviewPOPrefix+"/auth/login", fields{"email": "unified@law.cross"}), 202) // the answer is uniform
		law.ok("GET", "/mandates/"+houseWork, nil)
		// The earlier APIs answer about the same work as before.
		(&member{p: p, token: legacy, base: "/api/v1/owner/professional-services"}).ok("GET", "/reports/"+houseReport, nil)
		b.must(b.owner, "GET", "/professional-services/reports/"+hotelReport, nil, 200)
	})
	p.t = t

	// Earlier appointments of both origins and an approved building project.
	const own = "/api/v1/professional-services"
	verified := func(email, profession string) (string, ids.ID) {
		t.Helper()
		token, id := p.domainUser(platform.DomainProfessionalServices, email)
		mustStatus(t, p.as(token, "PUT", own+"/profile", fields{"profession": profession, "license_number": "LN-" + ids.New().String()[24:]}), 200)
		paper := p.upload(token, "VERIFICATION_DOCUMENT", "licence.pdf", "application/pdf", pdf(profession), fields{"document_type": "PROFESSIONAL_LICENSE"})
		mustStatus(t, p.as(token, "POST", own+"/profile/verification", fields{"media_id": paper}), 202)
		eventually(t, 60*time.Second, "verified "+profession, func() bool {
			r := p.as(token, "POST", own+"/profile/verification/refresh", nil)
			return r.status == 200 && strings.Contains(string(r.body), `"VERIFIED"`)
		})
		return token, id
	}
	architect, architectID := verified("unified-architect@projects.cross", "ARCHITECT")
	builder, builderID := verified("unified-builder@projects.cross", "PRINCIPAL_CONTRACTOR")
	inspector, inspectorID := verified("unified-inspector@projects.cross", "INSPECTOR")

	ada.in(home, "personal")
	ada.confirms()
	visit := idIn(ada.ok("POST", "/professional-appointments", fields{"property_id": house, "purpose": "VALUATION", "scope": "Market valuation", "professional_ref": architectID, "professional_label": "Unified valuers"}))
	queue := mustStatus(t, p.as(ada.token, "GET", ada.base+"/professional-appointments?status=REQUESTED&limit=20", nil), 200)
	if !strings.Contains(string(queue.body), visit) || !strings.Contains(string(queue.body), houseSource.String()) {
		t.Fatal("missing owner appointment or incorrect property")
	}
	var engagement string
	eventually(t, 60*time.Second, "the personal appointment reaches the professional", func() bool {
		e := firstItem(t, p.as(architect, "GET", own+"/owner-engagements", nil))
		if e == nil || e["owner_appointment_id"] != visit {
			return false
		}
		engagement = e["id"].(string)
		return true
	})
	mustStatus(t, p.as(architect, "POST", own+"/owner-engagements/"+engagement+"/updates", fields{"type": "QUOTE", "quote_amount_minor": 25000000, "quote_valid_until": time.Now().UTC().Add(72 * time.Hour)}), 201)
	var quoted fields
	eventually(t, 60*time.Second, "the quotation reaches the owner", func() bool {
		quoted = ada.ok("GET", "/professional-appointments/"+visit, nil)
		return quoted["status"] == "QUOTING"
	})
	mustStatus(t, p.ifMatch(ada.token, "PATCH", ada.base+"/professional-appointments/"+visit, int64(quoted["version"].(float64)), fields{"action": "APPOINT", "fee_collection": "OFF_PLATFORM"}), 200)
	stranger.refused(404, "", "GET", "/professional-appointments/"+visit, nil)

	ada.in(firm, "business")
	ada.confirms()
	ada.refused(404, "", "GET", "/professional-appointments/"+visit, nil)
	appointment := fields{"scope_id": house, "kind": "ARCHITECT", "title": "Garden wall design", "reason": "Repair of the wall", "counterparty_reference": "professional-services-service:account:" + architectID.String(), "attributes": fields{"purpose": "Design for the project"}}
	ada.refused(404, "", "POST", "/professional-appointments", appointment)
	appointment["scope_id"] = hotel
	design := idIn(ada.ok("POST", "/professional-appointments", appointment))
	var offered string
	eventually(t, 60*time.Second, "the company appointment reaches the professional", func() bool {
		var page struct {
			Items []struct {
				ID          string `json:"id"`
				Appointment string `json:"business_appointment_id"`
			}
		}
		p.as(architect, "GET", own+"/appointments", nil).data(t, &page)
		for _, x := range page.Items {
			if x.Appointment == design {
				offered = x.ID
			}
		}
		return offered != ""
	})
	for _, step := range []string{"accept", "start"} {
		mustStatus(t, p.as(architect, "POST", own+"/appointments/"+offered+"/"+step, fields{}), 200)
	}
	drawing := p.upload(architect, "DOCUMENT", "design.pdf", "application/pdf", pdf("Garden wall design"), fields{"document_type": "SURVEY_REPORT"})
	mustStatus(t, p.as(architect, "POST", own+"/appointments/"+offered+"/report", fields{"report_reference": drawing}), 200)
	checkCompanyAdvice(t, ada, ben, stranger, b, hotel, design, drawing)
	done := ben.ok("GET", "/professional-appointments/"+design, nil)["record"].(fields)
	ben.confirms()
	ben.ok("POST", "/professional-appointments/"+design+"/transitions", fields{"version": done["version"], "action": "COMPLETE", "reason": "Design accepted"})

	// The budget is company finance, outside this service; the project that
	// spends it, its approvals and its schedule use the unified sign-in.
	const cost = 30000000
	now := time.Now().UTC()
	centre := b.opsCreate(b.owner, "/cost-centres", fields{"property_id": b.property, "code": "WALL", "name": "Garden wall"})
	period := b.opsCreate(b.owner, "/fiscal-periods", fields{"code": "WALL", "starts_on": now.AddDate(0, 0, -1).Format(time.DateOnly), "ends_on": now.AddDate(0, 1, 0).Format(time.DateOnly)})
	budget := b.opsCreate(b.owner, "/budgets", fields{"cost_centre_id": centre.ID, "fiscal_period_id": period.ID, "currency": "NGN", "lines": []fields{{"line_no": 1, "category": "CAPEX", "amount_minor": cost, "approval_threshold_minor": 10000}}})
	sum := int64(cost)
	activation := b.approval("COMMERCIAL_BUDGET_ACTIVATION", "finance:approve", "", &sum, "NGN", fields{"budget_id": budget.ID, "budget_version": 1}, "COMPANY", b.owner.org)
	b.must(b.owner, "POST", "/budgets/"+budget.ID.String()+"/activate", fields{"version": budget.Version, "approval_id": activation, "reason": "Approved capital budget"}, 200)

	ada.confirms()
	proposal := fields{"property_id": house, "budget_id": budget.ID, "budget_line_no": 1, "contractor_account_id": builderID, "inspector_account_id": inspectorID, "scope": "Repair the garden wall", "currency": "NGN", "budget_minor": cost,
		"expires_at": now.Add(24 * time.Hour), "design_appointment_id": design, "design_report_id": drawing}
	ada.refused(404, "", "POST", "/project-authorizations", proposal)
	proposal["property_id"] = hotel
	var grant domainkit.ProjectGrant
	decode := func(r response, status int, out any) {
		t.Helper()
		mustStatus(t, r, status).data(t, out)
	}
	decode(ada.do("POST", "/project-authorizations", proposal), 201, &grant)
	project := "/project-authorizations/" + grant.ID.String()
	authorize := func(action, digest string, version int64) response {
		t.Helper()
		approval := approves(fields{"approval_action": "COMMERCIAL_EXPENSE_APPROVAL", "operation": fields{"project_authorization_id": grant.ID, "digest": digest, "budget_id": budget.ID, "budget_line_no": 1, "decision": action}}, cost)
		ada.confirms()
		return ada.do("POST", project+"/"+action, fields{"approval_id": approval, "version": version, "digest": digest, "reason": "Independent project review"})
	}
	ada.refused(403, "", "POST", project+"/approve", fields{"version": grant.Version, "digest": grant.Digest, "reason": "No approval"})
	decode(authorize("approve", grant.Digest, grant.Version), 200, &grant)
	stranger.refused(404, "", "GET", project, nil)
	pro := func(token, path string, body any, status int) {
		t.Helper()
		mustStatus(t, p.as(token, "POST", own+path, body), status)
	}
	pro(builder, "/project-contracts", fields{"source_domain": grant.Source, "grant_id": grant.ID, "digest": grant.Digest}, 201)
	contract := "/project-contracts/" + grant.Contract.String()
	plan := domainkit.ProjectSchedule{Grant: grant, Version: 1, Lines: []domainkit.ProjectLine{{ID: ids.New(), Kind: "MATERIAL", Type: ids.MustParse("0b274e69-abc0-55ce-bb9f-bb9fee0863bf"), Specification: "Sealed Portland cement bag", Unit: "BAG", Quantity: "30", Ceiling: 25500000, InvoiceRequired: true}}}
	plan.Digest = plan.ComputeDigest()
	pro(builder, contract+"/boq", fields{"version": 1, "lines": plan.Lines}, 200)
	pro(inspector, contract+"/review", fields{"version": 2, "decision": "APPROVED", "digest": plan.Digest, "reason": "Specification checked"}, 200)
	ada.ok("GET", project+"/schedule?digest="+plan.Digest, nil)
	decode(authorize("schedule", plan.Digest, plan.Version), 200, &plan)
	ada.ok("GET", project+"/payments/payables", nil)
	// Ben may read company finance and approve it, but not start a charge.
	ben.ok("GET", project+"/payments/payables", nil)
	ben.confirms()
	ben.refused(403, "", "POST", project+"/payments/preview", fields{"charge_id": ids.New(), "reference_id": ids.New(), "phase": "FINAL", "mode": "FULL", "amount_minor": 1})
	stranger.refused(404, "", "GET", project+"/payments/payables", nil)
	ada.in(home, "personal")
	ada.refused(404, "", "GET", project, nil)

	for _, path := range []string{"/workspaces", "/workspaces/origins", "/account"} {
		body := string(mustStatus(t, p.as(ada.who.current(p), "GET", reviewPOPrefix+path, nil), 200).body)
		if regexp.MustCompile(`(?i)po_owner|po_business|access_token|refresh_token`).MatchString(body) {
			t.Fatalf("%s names a private schema or a token", path)
		}
	}

	t.Run("ended authority", func(t *testing.T) {
		defer func(outer *testing.T) { p.t, b.t = outer, outer }(p.t)
		p.t, b.t = t, t
		company := ben.professionals()
		company.ok("GET", "/reports/"+hotelReport, nil)
		// The company suspends the colleague; their open token stops working.
		var staff struct {
			Items []struct {
				ID      string `json:"staff_id"`
				Email   string
				Version int64
			}
		}
		b.must(b.owner, "GET", "/staff", nil, 200).data(t, &staff)
		for _, s := range staff.Items {
			if s.Email == ben.who.email {
				b.must(b.owner, "PATCH", "/staff/"+s.ID, fields{"version": s.Version, "status": "SUSPENDED", "reason": "Left the project team"}, 200)
			}
		}
		company.refused(404, "", "GET", "/reports/"+hotelReport, nil)
		ben.refused(404, "", "GET", project, nil)
		mustStatus(t, p.as(ben.who.current(p), "POST", reviewPOPrefix+"/workspaces/"+firm+"/switch", nil), 404)

		// Signing out ends every workspace of the session at once.
		personal := ada.professionals()
		personal.ok("GET", "/reports/"+houseReport, nil)
		if r := p.as(ada.who.current(p), "POST", reviewPOPrefix+"/auth/logout", nil); r.status != http.StatusNoContent {
			t.Fatalf("sign-out %d", r.status)
		}
		personal.refused(401, "", "GET", "/reports/"+houseReport, nil)
		mustStatus(t, p.as(ada.who.current(p), "GET", reviewPOPrefix+"/workspaces", nil), 401)

		// Next time the phone number opens the same person and both contexts.
		old := p.lastCode(testPhone(ada.who.email))
		ada.who.signIn(p, fields{"email": ada.who.email})
		sent := p.canonical(ada.who.session, "POST", "/auth/phone/start", fields{"phone": testPhone(ada.who.email)}, 202)
		p.canonical(ada.who.session, "POST", "/auth/phone/confirm", fields{"challenge_id": sent["challenge_id"], "code": p.freshCode(testPhone(ada.who.email), old)}, 200)
		again := &unified{member: member{p: p}, who: ada.who}
		again.who.signIn(p, fields{"phone": testPhone(ada.who.email)})
		again.in(home, "personal")
		again.professionals().ok("GET", "/reports/"+houseReport, nil)
		again.in(firm, "business")
		again.professionals().ok("GET", "/reports/"+hotelReport, nil)
	})
	p.t, b.t = t, t

	p.delivered(t)
}

// checkCompanyAdvice keeps professional decisions, access and condition
// resolution separate even when they concern the same property and report.
func checkCompanyAdvice(t *testing.T, ada, ben, outsider *unified, b *bizEnv, property, visit string, drawing ids.ID) {
	t.Helper()
	root := "/professional-appointments/" + visit
	verify := func(path, id string) fields {
		t.Helper()
		page := mustStatus(t, ada.p.as(ada.token, "GET", ada.base+path+"?scope_id="+property+"&limit=20&offset=0", nil), 200)
		if page.header.Get("X-Canonical-Property-ID") != property || !strings.Contains(string(page.body), id) {
			t.Fatalf("missing list binding for %s", path)
		}
		detail := mustStatus(t, ada.p.as(ada.token, "GET", ada.base+path+"/"+id, nil), 200)
		record := dataOf[fields](t, detail)["record"].(fields)
		if detail.header.Get("X-Canonical-Property-ID") != property || record["scope_id"] != b.property.String() || record["id"] != id {
			t.Fatalf("missing record binding for %s", path)
		}
		outsider.refused(404, "", "GET", path+"/"+id, nil)
		return record
	}
	verify("/professional-appointments", visit)
	room := ada.ok("POST", "/data-rooms", fields{"scope_id": property, "kind": "DEVELOPMENT", "title": "Design documents", "reason": "Review design evidence"})
	roomID := idIn(room)
	verify("/data-rooms", roomID)
	end := time.Now().UTC().Truncate(time.Second).Add(24 * time.Hour)
	kind := "VIEW_ONLY"
	operation := fields{"domain": "data_room_grant", "action": "CREATE", "scope_id": b.property, "parent_id": visit, "subject_id": roomID, "ends_at": end, "kind": kind}
	const permission = "PROFESSIONAL_DATA_ROOM_GRANT"
	ada.confirms()
	ada.ok("POST", "/approval-policies", fields{"action": permission, "risk": "HIGH", "scope_kind": "COMPANY", "levels": []fields{{"capability": "approvals:decide", "count": 1, "require_mfa": true}}})
	request := fields{"action": permission, "risk": "HIGH", "scope_kind": "PROPERTY", "scope_id": property, "operation": operation, "reason": "Independent design review"}
	evaluation := ada.ok("POST", "/approval-policies/evaluate", request)
	receipt := ada.ok("POST", "/approvals", request)
	if evaluation["required"] != true || evaluation["operation_digest"] == nil || receipt["operation_digest"] != evaluation["operation_digest"] || evaluation["scope"].(fields)["id"] != b.property.String() || receipt["approval"].(fields)["state"] != "PENDING" {
		t.Fatal("data room request missing approval or property binding")
	}
	approval := idIn(receipt["approval"].(fields))
	decision := fields{"version": 1, "level": 0, "outcome": "APPROVED", "reason": "Independent scope and expiry check"}
	ada.refused(403, "", "POST", "/approvals/"+approval+"/decision", decision)
	ben.confirms()
	ben.ok("POST", "/approvals/"+approval+"/decision", decision)
	ada.confirms()
	grants := root + "/data-room-grants"
	access := ada.ok("POST", grants, fields{"subject_id": roomID, "kind": kind, "title": "Review access", "ends_at": end, "approval_id": approval, "attributes": fields{"purpose": "Review design documents"}, "reason": "Independent approval"})
	grant := verify(grants, idIn(access))
	ada.ok("POST", grants+"/"+idIn(access)+"/transitions", fields{"version": grant["version"], "action": "REVOKE", "reason": "Review ended"})
	ada.ok("POST", "/data-rooms/"+roomID+"/transitions", fields{"version": room["version"], "action": "LOCK", "reason": "Close access after review"})
	sale := b.opsCreate(b.owner, "/sales", fields{"scope_id": b.property, "kind": "BULK_DISPOSAL", "title": "Future disposal"})
	condition := ada.ok("POST", "/due-diligence", fields{"scope_id": property, "kind": "TECHNICAL", "subject_id": sale.ID, "title": "Design check", "reason": "Check before transfer"})
	check := verify("/due-diligence", idIn(condition))
	ada.ok("POST", "/due-diligence/"+idIn(condition)+"/transitions", fields{"version": check["version"], "action": "START_REVIEW", "external_reference": visit, "reason": "Review with architect"})
	findings := root + "/findings"
	item := ada.ok("POST", findings, fields{"kind": "OBSERVATION", "title": "Check design dimensions", "evidence_refs": []ids.ID{drawing}, "reason": "Review signed evidence"})
	finding := verify(findings, idIn(item))
	action := fields{"action": "ACCEPT", "version": finding["version"], "reason": "Reviewed against original design"}
	ada.refused(403, "", "POST", findings+"/"+idIn(item)+"/transitions", action)
	accepted := ben.ok("POST", findings+"/"+idIn(item)+"/transitions", action)
	ada.ok("POST", findings+"/"+idIn(item)+"/transitions", fields{"version": accepted["version"], "action": "LINK_CONDITION", "external_reference": idIn(condition), "reason": "Track review before disposal"})
}
