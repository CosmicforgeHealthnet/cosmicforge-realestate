package e2e

import (
	"encoding/base32"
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
	email, password string
	origin          string
	totp            *bizUser
	session         string // the session token before a workspace is selected
	factorAt        map[string]time.Time
	other           *bizUser // the second factor of a linked identity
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

// signIn uses the password and authenticator app on the canonical form.
func (u *unified) signIn(create bool) {
	u.p.t.Helper()
	challenge := u.p.canonical("", "POST", "/auth/login", fields{"email": u.email, "password": u.password}, 200)
	if challenge["status"] != "MFA_REQUIRED" || challenge["origin"] != u.origin {
		u.p.t.Fatalf("sign-in of %s: %v %v", u.origin, challenge["status"], challenge["origin"])
	}
	in := u.p.canonical("", "POST", "/auth/mfa/verify", fields{"mfa_token": challenge["mfa_token"], "method": "TOTP", "code": u.totp.code(u.p.t), "create_account": create}, 200)
	if in["status"] != "AUTHENTICATED" {
		u.p.t.Fatalf("sign-in ended with %v", in["status"])
	}
	u.session = in["tokens"].(fields)["access_token"].(string)
	u.factorAt = map[string]time.Time{u.origin: time.Now()}
}

// adopt imports a verified legal context and returns its workspace.
func (u *unified) adopt(origin, role string) string {
	u.p.t.Helper()
	ws := u.p.canonical(u.session, "POST", "/workspaces/import-origin", fields{"origin": origin}, 200)
	if ws["role"] != role {
		u.p.t.Fatalf("workspace role %v, want %s", ws["role"], role)
	}
	return ws["id"].(string)
}

// in selects a workspace; view is the API of its kind.
func (u *unified) in(workspace, view string) {
	u.p.t.Helper()
	u.token = u.p.canonical(u.session, "POST", "/workspaces/"+workspace+"/switch", nil, 200)["access_token"].(string)
	u.base = reviewPOPrefix + "/" + view
}

// confirms repeats the second factor that the selected workspace asks for.
func (u *unified) confirms(origin string) {
	u.p.t.Helper()
	factor := u.totp
	if origin != u.origin {
		factor = u.other
	}
	if time.Since(u.factorAt[origin]) < 4*time.Minute {
		return
	}
	u.p.canonical(u.token, "POST", "/auth/step-up", fields{"method": "TOTP", "code": factor.code(u.p.t)}, 200)
	u.factorAt[origin] = time.Now()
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
	p := startCrossPlatform(t)
	p.professionalFees()
	law := p.expert("unified@law.cross")
	law.qualify("LAWYER")
	offering := law.draft("TITLE_SEARCH")
	law.ok("POST", "/offerings/"+offering+"/publish", nil)
	law.earns()
	const amount = 5000000

	// The person registers here, not at the earlier Owner API.
	ada := &unified{member: member{p: p}, email: "ada-" + ids.New().String()[24:] + "@unified.cross", password: "correct horse battery", origin: "OWNER"}
	joined := p.canonical("", "POST", "/auth/register", fields{"origin": "OWNER", "email": ada.email, "password": ada.password, "display_name": "Ada Unified"}, 200)
	if joined["status"] != "SETUP_REQUIRED" || joined["tokens"] != nil {
		t.Fatalf("an unverified person got a session: %v", joined["status"])
	}
	setup := joined["setup_token"]
	first := p.capturedCode(ada.email)
	var sent fields
	eventually(t, 90*time.Second, "a new verification code may be sent", func() bool {
		r := p.as("", "POST", reviewPOPrefix+"/auth/setup/email/send", fields{"setup_token": setup})
		_ = json.Unmarshal(dataRaw(r), &sent)
		return r.status < 300
	})
	code := first
	eventually(t, 30*time.Second, "the new verification code arrives", func() bool { code = p.capturedCode(ada.email); return code != first })
	p.canonical("", "POST", "/auth/setup/email/confirm", fields{"setup_token": setup, "challenge_id": sent["challenge_id"], "code": code}, 200)
	secret, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(p.canonical("", "POST", "/auth/setup/mfa/start", fields{"setup_token": setup}, 201)["secret"].(string))
	if err != nil {
		t.Fatal(err)
	}
	ada.totp = &bizUser{totpSecret: secret}
	p.canonical("", "POST", "/auth/setup/mfa/confirm", fields{"setup_token": setup, "code": ada.totp.code(t)}, 200)
	if s := p.canonical("", "POST", "/auth/setup/complete", fields{"setup_token": setup, "create_account": true}, 200)["status"]; s != "SIGN_IN_REQUIRED" {
		t.Fatalf("set-up without the second factor ended with %v", s)
	}
	mustStatus(t, p.as("", "POST", reviewPOPrefix+"/auth/login", fields{"email": ada.email, "password": "wrong horse battery"}), 401)
	ada.signIn(true)

	// The earlier API still accepts the same identity. It verifies who Ada is
	// and that the house is hers; no professional work below uses it.
	var legacy string
	{
		login := dataMap(t, p.as("", "POST", "/api/v1/owner/auth/login", fields{"email": ada.email, "password": ada.password}), 200)
		done := dataMap(t, p.as("", "POST", "/api/v1/owner/auth/mfa/verify", fields{"method": "TOTP", "mfa_token": login["mfa"].(fields)["mfa_token"], "code": ada.totp.code(t)}), 200)
		legacy = done["tokens"].(fields)["access_token"].(string)
		paper := p.platformEnv.upload(t, legacy, "VERIFICATION_DOCUMENT", "application/pdf", "NATIONAL_ID", pdf("identity"))
		mustStatus(t, p.as(legacy, "POST", "/api/v1/owner/verification", fields{"evidence": []fields{{"media_id": paper, "evidence_type": "ID_DOCUMENT_FRONT"}}}), 201)
		eventually(t, 45*time.Second, "verified identity", func() bool {
			r := p.as(legacy, "GET", "/api/v1/owner/verification", nil)
			return r.status == 200 && strings.Contains(string(r.body), `"status":"VERIFIED"`)
		})
	}
	deed := p.platformEnv.upload(t, legacy, "DOCUMENT", "application/pdf", "DEED_OF_ASSIGNMENT", pdf("deed"))
	houseSource, _ := p.primaryListing(legacy, "RESIDENTIAL", "APARTMENT", "RENT_LONG_TERM", fields{"furnishing": "SEMI_FURNISHED", "min_term_months": 12},
		fields{"currency": "NGN", "base_amount_minor": 360000000, "base_period": "YEAR", "payment_cycle": "ANNUAL", "deposit_amount_minor": 50000000}, 3, deed)

	// Her company was verified under its own identity.
	for _, env := range []map[string]string{p.apiEnv[platform.PropertyOperationsService], p.env[platform.PropertyOperationsService]} {
		env["PROPERTY_OPERATIONS_BUSINESS_VENDOR_ARTISAN_SERVICE_URL"] = p.internal[platform.ArtisanService]
	}
	p.startAPI(platform.BusinessOperationsService)
	p.restartWorker(platform.BusinessOperationsService)
	b := onboardBusinessAs(t, p, "Unified Suites", "RC4412309", "finance:read")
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

	// The company identity joins by its own password and second factor.
	ada.other = b.owner
	link := func(consent bool, status int) {
		t.Helper()
		x := p.canonical(ada.session, "POST", "/auth/identities/login", fields{"origin": "BUSINESS", "email": b.owner.email, "password": b.owner.password}, 200)
		p.canonical(ada.session, "POST", "/auth/identities/verify", fields{"mfa_token": x["mfa_token"], "method": "TOTP", "code": b.owner.code(t), "consent": consent}, status)
	}
	link(false, 400)
	ada.confirms("OWNER")
	link(true, 200)
	firm := ada.adopt("BUSINESS", "REPRESENTATIVE")
	ada.in(firm, "business")
	hotel := adopted(ada, firm, "BUSINESS", b.property)
	var organisation string
	for _, x := range list(p.canonical(ada.session, "GET", "/workspaces/origins", nil, 200)) {
		if o, _ := x.(fields)["organisation_id"].(string); o != "" {
			organisation = o
		}
	}

	// A colleague signs in with their own identity and permissions.
	ben := &unified{member: member{p: p}, email: b.approver.email, password: b.approver.password, origin: "BUSINESS", totp: b.approver}
	ben.signIn(true)
	if ws := ben.adopt("BUSINESS", "STAFF"); ws != firm {
		t.Fatal("colleagues got separate company workspaces")
	}
	ben.in(firm, "business")
	stranger := &unified{member: member{p: p}, email: "stranger-" + ids.New().String()[24:] + "@unified.cross", password: "correct horse battery"}
	{
		other := onboardBusinessAs(t, p, "Rival Suites", "RC4412310")
		stranger.email, stranger.totp, stranger.origin = other.owner.email, other.owner, "BUSINESS"
		stranger.signIn(true)
		stranger.in(stranger.adopt("BUSINESS", "REPRESENTATIVE"), "business")
	}

	approves := func(ask fields, sum int64) string {
		t.Helper()
		ada.confirms("BUSINESS")
		action := ask["approval_action"].(string)
		if !b.policies[action+":"] {
			ada.ok("POST", "/approval-policies", fields{"action": action, "risk": "HIGH", "scope_kind": "COMPANY", "levels": []fields{{"capability": "finance:approve", "count": 1, "require_mfa": true}}})
			b.policies[action+":"] = true
		}
		id := idIn(ada.ok("POST", "/approvals", fields{"action": action, "scope_kind": "COMPANY", "scope_id": organisation, "operation": ask["operation"], "reason": "Professional work for the hotel", "amount_minor": sum, "currency": "NGN"})["approval"].(fields))
		decision := fields{"version": 1, "level": 0, "outcome": "APPROVED", "reason": "Checked independently"}
		ada.refused(403, "", "POST", "/approvals/"+id+"/decision", decision) // not her own request
		ben.confirms("BUSINESS")
		ben.ok("POST", "/approvals/"+id+"/decision", decision)
		return id
	}

	// engage runs one contract from the request to the paid invoice.
	engage := func(property string, company bool) (mandate, report string) {
		t.Helper()
		client := ada.professionals()
		request := client.request(offering, "TITLE_SEARCH", "OWNER", fields{"property_ref": property})
		q := law.quote(request, amount)
		origin := "OWNER"
		if company {
			origin = "BUSINESS"
		}
		if ada.factorAt[origin].IsZero() {
			// Her personal factor and the link do not commit the company.
			client.refused(403, "", "POST", "/quotes/"+idIn(q)+"/accept", accepts(q))
		}
		ada.confirms(origin)
		client.refused(409, "", "POST", "/quotes/"+idIn(q)+"/accept", fields{"digest": strings.Repeat("0", 64), "name": "Ada Unified", "capacity": "Client"})
		stranger.professionals().refused(404, "", "POST", "/quotes/"+idIn(q)+"/accept", accepts(q))
		mandate = law.begins(client.ok("POST", "/quotes/"+idIn(q)+"/accept", accepts(q)))
		report = idIn(law.report(mandate, "TITLE_REPORT", "TITLE_SEARCH", fields{"case_id": law.title(mandate)}))
		client.ok("GET", "/reports/"+report, nil)
		invoice, charge := law.invoice(mandate, amount)
		answer := "/charges/" + idIn(charge) + "/answer"
		yes := fields{"digest": charge["digest"], "approve": true}
		if company {
			ada.confirms(origin)
			client.refused(403, "", "POST", answer, yes) // the company has not approved it
			yes["company_approval_id"] = approves(client.ok("GET", "/charges/"+idIn(charge)+"/company-approval", nil), amount)
			ada.confirms(origin)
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
		mustStatus(t, p.as(ada.session, "GET", personal.base+"/reports/"+houseReport, nil), 403)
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
		mustStatus(t, p.as("", "POST", reviewPOPrefix+"/auth/login", fields{"email": "unified@law.cross", "password": "correct horse battery"}), 401)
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
	ada.confirms("OWNER")
	visit := idIn(ada.ok("POST", "/professional-appointments", fields{"property_id": house, "purpose": "VALUATION", "scope": "Market valuation", "professional_ref": architectID, "professional_label": "Unified valuers"}))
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
	ada.confirms("BUSINESS")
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
	done := ben.ok("GET", "/professional-appointments/"+design, nil)["record"].(fields)
	ben.confirms("BUSINESS")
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

	ada.confirms("BUSINESS")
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
		ada.confirms("BUSINESS")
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
	ben.confirms("BUSINESS")
	ben.refused(403, "", "POST", project+"/payments/preview", fields{"charge_id": ids.New(), "reference_id": ids.New(), "phase": "FINAL", "mode": "FULL", "amount_minor": 1})
	stranger.refused(404, "", "GET", project+"/payments/payables", nil)
	ada.in(home, "personal")
	ada.refused(404, "", "GET", project, nil)

	for _, path := range []string{"/workspaces", "/workspaces/origins", "/account"} {
		body := string(mustStatus(t, p.as(ada.session, "GET", reviewPOPrefix+path, nil), 200).body)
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
			if s.Email == ben.email {
				b.must(b.owner, "PATCH", "/staff/"+s.ID, fields{"version": s.Version, "status": "SUSPENDED", "reason": "Left the project team"}, 200)
			}
		}
		company.refused(404, "", "GET", "/reports/"+hotelReport, nil)
		ben.refused(404, "", "GET", project, nil)
		mustStatus(t, p.as(ben.session, "POST", reviewPOPrefix+"/workspaces/"+firm+"/switch", nil), 404)

		// Signing out ends every workspace of the session at once.
		personal := ada.professionals()
		personal.ok("GET", "/reports/"+houseReport, nil)
		if r := p.as(ada.session, "POST", reviewPOPrefix+"/auth/logout", nil); r.status != http.StatusNoContent {
			t.Fatalf("sign-out %d", r.status)
		}
		personal.refused(401, "", "GET", "/reports/"+houseReport, nil)
		mustStatus(t, p.as(ada.session, "GET", reviewPOPrefix+"/workspaces", nil), 401)

		// Next time the company credentials open both contexts.
		again := &unified{member: member{p: p}, email: b.owner.email, password: b.owner.password, origin: "BUSINESS", totp: b.owner, other: ada.totp}
		again.signIn(false)
		again.in(home, "personal")
		again.professionals().ok("GET", "/reports/"+houseReport, nil)
		again.in(firm, "business")
		again.professionals().ok("GET", "/reports/"+hotelReport, nil)
	})
	p.t, b.t = t, t

	p.delivered(t)
}
