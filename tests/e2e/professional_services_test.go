package e2e

import (
	"bytes"
	"crypto/sha256"
	"encoding/base32"
	"encoding/hex"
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

// These journeys run every owning service as its own process behind the real
// gateway, with its own PostgreSQL database, one JetStream broker and Redis.
// Accounts, credentials, consents and approvals all come from public steps;
// nothing is written into a database. Only the payment provider, the identity
// sandbox, object storage and mail delivery are local doubles.

type fields = map[string]any

// member is a signed-in user of any service behind the gateway.
type member struct {
	p     *crossEnv
	token string
	base  string
	id    ids.ID
	// codes are an owner's unused recovery codes.
	codes []string
}

func (u *member) do(method, path string, body any) response {
	u.p.t.Helper()
	return u.p.as(u.token, method, u.base+path, body)
}

func (u *member) ok(method, path string, body any) fields {
	u.p.t.Helper()
	r := u.do(method, path, body)
	if r.status >= 300 {
		u.p.t.Fatalf("%s %s%s: %d %s", method, u.base, path, r.status, r.body)
	}
	var out fields
	_ = json.Unmarshal(dataRaw(r), &out)
	return out
}

func refusal(r response) string {
	var e struct {
		Error struct{ Code string }
	}
	_ = json.Unmarshal(r.body, &e)
	return e.Error.Code
}

func (u *member) refused(status int, code, method, path string, body any) {
	u.p.t.Helper()
	if r := u.do(method, path, body); r.status != status || code != "" && refusal(r) != code {
		u.p.t.Fatalf("%s %s%s: %d %s, want %d %s", method, u.base, path, r.status, r.body, status, code)
	}
}

func list(d fields) []any {
	v, _ := d["items"].([]any)
	return v
}

func idIn(d fields) string { v, _ := d["id"].(string); return v }

// expert is a professional with a second factor.
type expert struct {
	member
	totp *bizUser
}

func (p *crossEnv) expert(email string) *expert {
	p.t.Helper()
	tok, id := p.domainUser(platform.DomainProfessionalServices, email)
	e := &expert{member: member{p: p, token: tok, base: "/api/v1/professional-services", id: id}}
	old := p.capturedCode(email)
	challenge := e.ok("POST", "/auth/step-up/request", nil)["challenge_id"]
	e.ok("POST", "/auth/step-up", fields{"challenge_id": challenge, "code": p.freshCode(email, old)})
	secret, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(e.ok("POST", "/auth/mfa/enrol", nil)["secret"].(string))
	if err != nil {
		p.t.Fatal(err)
	}
	e.totp = &bizUser{totpSecret: secret}
	e.ok("POST", "/auth/mfa/confirm", fields{"code": e.totp.code(p.t)})
	return e
}

func (e *expert) stepUp() {
	e.p.t.Helper()
	e.ok("POST", "/auth/step-up", fields{"code": e.totp.code(e.p.t)})
}

// qualify is decided by the Verification Service from a scanned licence.
func (e *expert) qualify(profession string) {
	t, p := e.p.t, e.p
	t.Helper()
	id := idIn(e.ok("POST", "/credentials", fields{"profession": profession, "licence_number": "LIC-" + ids.New().String()[24:], "issuing_body": "Professional Council", "jurisdiction": "NG", "practice_address": "1 Broad Street"}))
	doc := p.upload(e.token, "VERIFICATION_DOCUMENT", "licence.pdf", "application/pdf", pdf("licence "+id), fields{"document_type": "PROFESSIONAL_LICENSE", "access_classification": "DOMAIN_RESTRICTED"})
	e.ok("POST", "/credentials/"+id+"/submit", fields{"version": e.ok("GET", "/credentials/"+id, nil)["version"], "evidence": []any{fields{"media_id": doc, "kind": "PROFESSIONAL_LICENSE"}}})
	eventually(t, 60*time.Second, "credential decided by Verification", func() bool {
		return e.ok("POST", "/credentials/"+id+"/refresh", nil)["state"] == "VERIFIED"
	})
}

func (e *expert) draft(service string) string {
	e.p.t.Helper()
	return idIn(e.ok("POST", "/offerings", fields{"service": service, "title": "Careful " + service, "description": "Independent professional work with a clear written result.", "jurisdictions": []string{"NG"}, "languages": []string{"en"}, "fee_basis": "FIXED", "fee_from_minor": 5000000, "currency": "NGN", "turnaround_days": 10}))
}

// earns registers a verified earnings wallet at Payment.
func (e *expert) earns() {
	t, p := e.p.t, e.p
	t.Helper()
	e.stepUp()
	doc := p.upload(e.token, "VERIFICATION_DOCUMENT", "identity.pdf", "application/pdf", pdf("identity "+e.id.String()), fields{"document_type": "NATIONAL_ID", "access_classification": "DOMAIN_RESTRICTED"})
	e.ok("POST", "/finance/identity", fields{"media_id": doc})
	eventually(t, 60*time.Second, "earnings identity verified and wallet registered", func() bool {
		r := e.do("POST", "/finance/payees", fields{"currency": "NGN"})
		return r.status < 300 && strings.Contains(string(r.body), `"state":"VERIFIED"`)
	})
}

// request asks for work; u.base is where the client's own service serves it.
func (u *member) request(offering, service, role string, more fields) string {
	u.p.t.Helper()
	m := fields{"offering_id": offering, "service": service, "jurisdiction": "NG-LA", "purpose": "Purchase of a family home", "scope": "Everything needed for an informed decision.", "currency": "NGN", "party_role": role,
		"requester_name": "Chidi Client", "origin_type": "PROPERTY_ENQUIRY", "origin_id": ids.New()}
	for k, v := range more {
		m[k] = v
	}
	return idIn(u.ok("POST", "/requests", m))
}

func (e *expert) quote(request string, amount int64) fields {
	e.p.t.Helper()
	if o := e.ok("POST", "/requests/"+request+"/conflicts", fields{"statement": "I searched my records and asked my colleagues about this matter."})["outcome"]; o != "CLEAR" {
		e.p.t.Fatalf("conflict check: %v", o)
	}
	return e.offer(request, amount)
}

// offer prices a request whose conflicts are settled.
func (e *expert) offer(request string, amount int64) fields {
	e.p.t.Helper()
	q := idIn(e.ok("POST", "/requests/"+request+"/quotes", fields{"basis": "MILESTONE", "lines": []any{fields{"code": "WORK", "description": "The agreed work", "component": "MILESTONE", "amount_minor": amount}},
		"deliverables": []string{"Signed report"}, "reliance": "Only the named client may rely on it.", "expense_cap_minor": 0, "no_show_fee_minor": 0, "ends_on": time.Now().UTC().AddDate(0, 6, 0).Format(time.DateOnly), "valid_days": 14}))
	return e.ok("POST", "/quotes/"+q+"/issue", nil)
}

func accepts(q fields) fields {
	return fields{"digest": q["digest"], "name": "Chidi Client", "capacity": "For themself"}
}

func (e *expert) begins(m fields) string {
	e.p.t.Helper()
	e.stepUp()
	if s := e.ok("POST", "/mandates/"+idIn(m)+"/accept", fields{"terms_digest": m["terms_digest"]})["state"]; s != "ACTIVE" {
		e.p.t.Fatalf("mandate %v", s)
	}
	return idIn(m)
}

func (e *expert) attach(mandate, category, label string) string {
	e.p.t.Helper()
	doc := e.p.upload(e.token, "DOCUMENT", "note.pdf", "application/pdf", pdf(label), fields{"document_type": "PROFESSIONAL_EVIDENCE"})
	return idIn(e.ok("POST", "/mandates/"+mandate+"/evidence", fields{"category": category, "label": label, "confidentiality": "STANDARD", "media_id": doc, "provenance": "Official copy"}))
}

// title records an official title search that found nothing adverse.
func (e *expert) title(mandate string) string {
	e.p.t.Helper()
	k := idIn(e.ok("POST", "/mandates/"+mandate+"/cases/title", fields{"title": "Title of the property", "service": "TITLE_SEARCH", "data": fields{"parcel_ref": "LA/12/345", "registry": "Lagos Lands Registry", "search_valid_days": 90, "current_owner": "Ada Seller"}}))
	doc := e.attach(mandate, "TITLE", "Registry extract")
	record := func(path string, data fields) {
		e.ok("POST", "/cases/"+k+"/"+path, fields{"data": data, "evidence_ids": []string{doc}})
	}
	record("chain", fields{"from": "Lagos State", "to": "Ada Seller", "instrument": "DEED", "reference": "D-1", "dated_on": "1990-01-01", "registered": true, "verified": true})
	record("searches", fields{"parcel_ref": "LA/12/345", "authority": "Lagos Lands Registry", "subject": "TITLE", "official_reference": "S-1", "searched_on": time.Now().UTC().AddDate(0, 0, -1).Format(time.DateOnly), "result": "NOTHING_ADVERSE", "provenance": "OFFICIAL_DOCUMENT"})
	return k
}

// report drafts, freezes, reviews, signs with a second factor and delivers.
func (e *expert) report(mandate, kind, discipline string, more fields, attachments ...string) fields {
	e.p.t.Helper()
	m := fields{"kind": kind, "title": "Report on the property", "language": "en", "body": fields{"summary": "The professional examined the matter.", "plain_summary": "It is mostly fine.", "methodology": "Visit and document review.", "assumptions": []string{"Papers are complete."},
		"conclusion": "Proceed.", "limitations": "Visible parts only.", "reliance": "Only the named client may rely on it.", "findings": []any{fields{"title": "Roof", "detail": "Two tiles are missing.", "severity": "MEDIUM", "recommendation": "Replace them."}}}}
	for k, v := range more {
		m[k] = v
	}
	if len(attachments) > 0 {
		m["body"].(fields)["attachments"] = attachments
	}
	id := idIn(e.ok("POST", "/mandates/"+mandate+"/reports", m))
	path := "/reports/" + id
	frozen := e.ok("POST", path+"/submit", nil)
	r := e.ok("POST", path+"/review", fields{"outcome": "APPROVED", "notes": "Read in full.", "manifest_digest": frozen["manifest_digest"]})
	e.refused(409, "", "POST", path+"/deliver", nil) // unsigned
	e.stepUp()
	e.ok("POST", path+"/sign", fields{"manifest_digest": r["manifest_digest"], "discipline": discipline})
	return e.ok("POST", path+"/deliver", nil)
}

func (e *expert) invoice(mandate string, amount int64) (invoice string, charge fields) {
	e.p.t.Helper()
	invoice = idIn(e.ok("POST", "/mandates/"+mandate+"/invoices", fields{"lines": []any{fields{"description": "Agreed work", "component": "MILESTONE", "amount_minor": amount}}}))
	d := e.ok("POST", "/invoices/"+invoice+"/issue", nil)
	return invoice, d["charges"].([]any)[0].(fields)
}

// collected pays the hosted checkout at the provider double and lets the
// provider's signed webhook arrive twice.
func (p *crossEnv) collected(intent string) {
	p.t.Helper()
	if !p.paystack.pay("cf-"+intent, "success") {
		p.t.Fatalf("the provider has no charge for %s", intent)
	}
	for range 2 {
		if r := p.paystack.webhook(p.t, p.gateway, p.providerAccount, "charge.success", "cf-"+intent); r.status >= 300 {
			p.t.Fatalf("provider webhook %d %s", r.status, r.body)
		}
	}
}

// pays pays one approved charge and checks every service's own record.
func (u *member) pays(e *expert, invoice string, charge fields, amount int64) {
	t, p := u.p.t, u.p
	t.Helper()
	path := "/charges/" + idIn(charge)
	started := u.ok("POST", path+"/pay", nil)
	again := u.ok("POST", path+"/pay", nil)
	intent, _ := started["intent_id"].(string)
	if intent == "" || again["intent_id"] != intent || started["amount_minor"] != float64(amount) {
		t.Fatalf("checkout %v then %v", started, again)
	}
	if s := e.ok("GET", "/invoices/"+invoice, nil)["state"]; s == "PAID" {
		t.Fatal("an unpaid checkout settled the invoice")
	}
	p.collected(intent)
	if s := e.ok("GET", "/invoices/"+invoice, nil)["state"]; s == "PAID" {
		t.Fatal("paid before the money was settled")
	}
	mustStatus(t, u.do("POST", path+"/sync-payment", nil), 200)
	// Finance attests the provider's settlement at Payment.
	finance := serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: ids.New()}
	settled := fields{"intent_id": intent, "settlement_ref": p.paystack.settle("cf-" + intent), "cash_evidence_ref": "bank-" + intent, "approvers": []string{"finance-a", "finance-b"}}
	eventually(t, 60*time.Second, "Payment verified the collection and takes the settlement", func() bool {
		return p.signedCall(platform.AdminService, platform.PaymentService, finance, "POST", "/internal/v1/transaction-funding", settled, ids.New().String()).status == 200
	})
	eventually(t, 90*time.Second, "Payment confirms and allocates the charge", func() bool {
		r := u.do("POST", path+"/sync-payment", nil)
		if r.status >= 500 {
			t.Fatalf("sync %d %s", r.status, r.body)
		}
		return e.ok("GET", "/invoices/"+invoice, nil)["state"] == "PAID"
	})
	x := e.ok("GET", "/invoices/"+invoice, nil)["charges"].([]any)[0].(fields)
	if x["net_minor"] != float64(amount-amount/10) { // the Admin policy keeps ten per cent
		t.Fatalf("share of the professional: %v", x["net_minor"])
	}
}

// professionalFees publishes the commission policy through Admin: one person
// writes it and another approves its exact content.
func (p *crossEnv) professionalFees() {
	p.t.Helper()
	a := p.policyAdmins()
	id, version := a.draftAndSubmit(p, fields{"policy_key": "PROFESSIONAL_SERVICE", "jurisdiction": "NG", "currency": "NGN", "contract_type": "PROFESSIONAL_MANDATE", "product": "PROFESSIONAL_WORK", "version": "e2e-professional-v1",
		"effective_from": time.Now().UTC().Add(-time.Hour), "cancellation_policy_ref": "CANCEL:v1", "refund_policy_ref": "REFUND:v1", "dispute_policy_ref": "DISPUTE:v1", "adjustment_policy_ref": "ADJUST:v1",
		"release_conditions": []string{"MANDATE", "DELIVERABLE"}, "evidence_services": []string{string(platform.ProfessionalServicesService)}, "schedules": []string{"ONE_TIME"},
		"owner_commission_bps": 1000, "commission_contract_ref": "e2e-commission-contract", "withdrawal_limit_minor": 1000000000, "dual_approval_above_minor": 100000000})
	a.approve(p, a.approver, a.approverMFA, id, version)
	mustStatus(p.t, a.call(p, a.author, "POST", "/financial-policies/"+id.String()+"/activate", fields{}, ""), 200)
}

// sendFile uploads through the client's own service in parts; the first
// session stops after one part and a later one finds what is missing.
func (u *member) sendFile(name, mime string, content []byte) string {
	t := u.p.t
	t.Helper()
	sum := sha256.Sum256(content)
	up := u.ok("POST", "/files", fields{"filename": name, "mime_type": mime, "size_bytes": len(content), "checksum_sha256": hex.EncodeToString(sum[:]), "resumable": true})
	id := up["media_id"].(string)
	if up["url"] != "" || len(up["parts"].(fields)["next"].([]any)) != 0 {
		t.Fatalf("an upload in parts starts without links: %v", up)
	}
	parts := u.ok("GET", "/files/"+id+"/parts", nil)
	size := int(parts["part_size_bytes"].(float64))
	put := func(x fields) {
		t.Helper()
		from := (int(x["number"].(float64)) - 1) * size
		req, _ := http.NewRequest(x["method"].(string), x["url"].(string), bytes.NewReader(content[from:min(from+size, len(content))]))
		h, _ := x["headers"].(fields)
		for k, v := range h {
			req.Header.Set(k, v.(string))
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, res.Body)
		_ = res.Body.Close()
		if res.StatusCode != 200 {
			t.Fatalf("part %v: %d", x["number"], res.StatusCode)
		}
	}
	put(parts["next"].([]any)[0].(fields))
	if r := u.do("POST", "/files/"+id+"/complete", nil); r.status < 400 {
		t.Fatalf("an incomplete upload was accepted: %s", r.body)
	}
	rest := u.ok("GET", "/files/"+id+"/parts", nil)
	if n := len(rest["received"].([]any)); n != 1 {
		t.Fatalf("%d parts arrived", n)
	}
	for _, x := range rest["next"].([]any) {
		put(x.(fields))
	}
	u.ok("POST", "/files/"+id+"/complete", nil)
	eventually(t, 60*time.Second, "the uploaded file is scanned", func() bool { return u.ok("GET", "/files/"+id, nil)["status"] == "READY" })
	return id
}

// TestProfessionalCustomerJourneyRealProcess follows a remote buyer: verified
// discovery, contract, private documents, signed report and one payment,
// while other users, tokens and lost processes change nothing.
func TestProfessionalCustomerJourneyRealProcess(t *testing.T) {
	p := startCrossPlatform(t)
	p.professionalFees()
	law := p.expert("ngozi@law.cross")
	const directory = "/api/v1/marketplace/professional-services/offerings"
	offering := law.draft("TITLE_SEARCH")
	law.refused(403, "NOT_ELIGIBLE", "POST", "/offerings/"+offering+"/publish", nil)
	law.qualify("LAWYER")
	law.ok("POST", "/offerings/"+offering+"/publish", nil)
	if r := mustStatus(t, p.as("", "GET", directory+"?service=TITLE_SEARCH", nil), 200); !strings.Contains(string(r.body), offering) || strings.Contains(string(r.body), "LIC-") {
		t.Fatalf("public directory %s", r.body)
	}
	client := func(email string) *member {
		tok, id := p.domainUser(platform.DomainMarketplace, email)
		return &member{p: p, token: tok, base: "/api/v1/marketplace/professional-services/client", id: id}
	}
	buyer, stranger := client("remote@buyer.cross"), client("stranger@buyer.cross")

	request := buyer.request(offering, "TITLE_SEARCH", "BUYER", fields{"property_ref": ids.New()})
	stranger.refused(404, "", "GET", "/requests/"+request, nil)
	const amount = 5000000
	q := law.quote(request, amount)
	stranger.refused(404, "", "POST", "/quotes/"+idIn(q)+"/accept", accepts(q))
	mandate := law.begins(buyer.ok("POST", "/quotes/"+idIn(q)+"/accept", accepts(q)))
	stranger.refused(404, "", "GET", "/mandates/"+mandate, nil)

	t.Run("PS-J55 identity and gateway boundaries", func(t *testing.T) {
		defer func(outer *testing.T) { p.t = outer }(p.t)
		p.t = t
		const own = "/api/v1/professional-services"
		if r := p.as(buyer.token, "GET", own+"/mandates/"+mandate, nil); r.status != 401 && r.status != 403 {
			t.Fatalf("a customer token at the professional API: %d", r.status)
		}
		if r := p.as(law.token, "GET", buyer.base+"/mandates/"+mandate, nil); r.status != 401 && r.status != 403 {
			t.Fatalf("a professional token at the customer API: %d", r.status)
		}
		mustStatus(t, p.as("", "GET", own+"/mandates/"+mandate, nil), 401)
		mustStatus(t, p.as(law.token, "GET", "/internal/v1/professionals/mandates", nil), 404)
		// Identity headers of a caller never pass the gateway.
		req, _ := http.NewRequest("GET", p.gateway+own+"/mandates/"+mandate, nil)
		req.Header.Set("Authorization", "Bearer "+stranger.token)
		for _, h := range []string{"X-Actor-ID", "X-User-ID", "X-Account-ID"} {
			req.Header.Set(h, law.id.String())
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != 401 && res.StatusCode != 403 {
			t.Fatalf("spoofed identity: %d", res.StatusCode)
		}
		internal := p.internal[platform.ProfessionalServicesService]
		path := "/internal/v1/professionals/mandates/" + mandate
		mustStatus(t, send(t, "GET", internal+path, "", "", nil, ""), 401)
		mustStatus(t, send(t, "GET", internal+path, buyer.token, "", nil, ""), 401)
		actor := serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: buyer.id}
		wrong, err := p.signers[platform.MarketplaceService].TokenFor(string(platform.PaymentService), actor)
		if err != nil {
			t.Fatal(err)
		}
		mustStatus(t, send(t, "GET", internal+path, wrong, "", nil, ""), 401) // signed for Payment
		read := func(caller platform.Service, d serviceauth.Delegation) int {
			return p.signedCall(caller, platform.ProfessionalServicesService, d, "GET", path, nil, "").status
		}
		if s := read(platform.MarketplaceService, actor); s != 200 {
			t.Fatalf("the signed client service reads the mandate: %d", s)
		}
		// The same id in another domain is another person.
		same := serviceauth.Delegation{ActorDomain: platform.DomainIndividualOwner, ActorID: buyer.id}
		if s := read(platform.IndividualOwnerService, same); s != 404 {
			t.Fatalf("same id of another domain: %d", s)
		}
		if s := read(platform.MarketplaceService, same); s != 403 {
			t.Fatalf("a service speaks for another domain's user: %d", s)
		}
		// Partner access needs its own key, which the gateway passes on.
		req, _ = http.NewRequest("GET", p.gateway+own+"/client-api/v1/offerings", nil)
		req.Header.Set("X-Institution-Key", "cfps_not-a-key")
		if res, err = http.DefaultClient.Do(req); err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode == 200 {
			t.Fatal("an unknown partner key was accepted")
		}
	})

	// A requested document arrives in two sessions, from the client only.
	asked := law.ok("POST", "/mandates/"+mandate+"/evidence/requests", fields{"from": "CLIENT", "items": []any{fields{"category": "SURVEY", "label": "Survey drawing", "confidentiality": "STANDARD", "required": true}}})
	doc := idIn(list(asked)[0].(fields))
	drawing := append([]byte("AC1032"), bytes.Repeat([]byte("survey line "), 1<<20)...)
	file := buyer.sendFile("survey.dwg", "image/vnd.dwg", drawing)
	stranger.refused(404, "", "GET", "/files/"+file, nil)
	give := fields{"media_id": file, "provenance": "From the seller"}
	stranger.refused(422, "EVIDENCE_NOT_FOUND", "POST", "/evidence/"+doc+"/file", give) // not even their own file
	buyer.ok("POST", "/evidence/"+doc+"/file", give)
	link := law.ok("POST", "/evidence/"+doc+"/download", fields{"purpose": "Compare the boundaries"})
	res, err := http.Get(link["url"].(string))
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if !bytes.Equal(got, drawing) {
		t.Fatalf("the shared drawing changed: %d bytes, status %d", len(got), res.StatusCode)
	}

	k := law.title(mandate)
	r := law.report(mandate, "TITLE_REPORT", "TITLE_SEARCH", fields{"case_id": k})
	report := "/reports/" + idIn(r)
	stranger.refused(404, "", "GET", report, nil)
	seen := buyer.ok("GET", report, nil)
	buyer.ok("POST", report+"/acknowledge", fields{"manifest_digest": r["manifest_digest"]})
	if raw, _ := json.Marshal(seen); !strings.Contains(string(raw), r["manifest_digest"].(string)) {
		t.Fatalf("the client does not see the signed digest: %s", raw)
	}
	verify := func(digest any) fields {
		return (&member{p: p, base: law.base}).ok("POST", "/reports/verify", fields{"report_id": r["id"], "manifest_digest": digest})
	}
	if v := verify(r["manifest_digest"]); v["genuine"] != true || v["current"] != true {
		t.Fatalf("verification %v", v)
	}
	if v := verify(strings.Repeat("0", 64)); v["genuine"] == true {
		t.Fatalf("an altered report verifies: %v", v)
	}
	// Nothing was charged by the appointment or the report.
	if n := len(p.paystack.charges); n != 0 {
		t.Fatalf("%d provider charges before any consent", n)
	}
	invoice, charge := law.invoice(mandate, amount)
	path := "/charges/" + idIn(charge)
	yes := fields{"digest": charge["digest"], "approve": true}
	stranger.refused(404, "", "POST", path+"/answer", yes)
	if r := buyer.do("POST", path+"/pay", nil); r.status != 409 {
		t.Fatalf("payment without consent: %d %s", r.status, r.body)
	}
	buyer.ok("POST", path+"/answer", yes)
	law.earns()
	stranger.refused(404, "", "POST", path+"/pay", nil)

	// PS-J39: Payment is away; the charge stays payable and is paid once.
	p.stopAPI(platform.PaymentService)
	if r := buyer.do("POST", path+"/pay", nil); r.status != 503 {
		t.Fatalf("payment outage: %d %s", r.status, r.body)
	}
	p.startAPI(platform.PaymentService)
	eventually(t, 90*time.Second, "Payment is reachable again", func() bool { return buyer.do("POST", path+"/pay", nil).status < 300 })
	buyer.pays(law, invoice, charge, amount)
	if n := len(p.paystack.charges); n != 1 {
		t.Fatalf("%d provider charges for one invoice", n)
	}

	t.Run("PS-J56 lost broker and worker", func(t *testing.T) {
		defer func(outer *testing.T) { p.t = outer }(p.t)
		p.t = t
		p.killWorker(platform.ProfessionalServicesService)
		p.nats.Shutdown()
		q := law.quote(buyer.request(offering, "TITLE_SEARCH", "BUYER", nil), amount)
		m := idIn(buyer.ok("POST", "/quotes/"+idIn(q)+"/accept", accepts(q)))
		law.refused(409, "", "POST", "/quotes/"+idIn(q)+"/issue", nil)
		p.nats.Restart()
		p.restartWorker(platform.ProfessionalServicesService)
		p.restartWorker(platform.ProfessionalServicesService) // and once more in the middle of its work
		if s := buyer.ok("GET", "/mandates/"+m, nil)["state"]; s == "ACTIVE" || s == nil {
			t.Fatalf("mandate after the outage: %v", s)
		}
		p.delivered(t)
	})
}

// delivered waits until every fact was published and every notice was
// accepted, and fails when one was refused.
func (p *crossEnv) delivered(t *testing.T) {
	t.Helper()
	eventually(t, 150*time.Second, "events and notices leave Professional Services", func() bool {
		r := p.signedCall(platform.AdminService, platform.ProfessionalServicesService, serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: ids.New()}, "GET", "/internal/v1/professionals/operations", nil, "")
		mustStatus(t, r, 200)
		var v struct {
			Observations []struct {
				Family, Kind, State string
				Value               float64
			}
		}
		if err := json.Unmarshal(dataRaw(r), &v); err != nil || len(v.Observations) == 0 {
			t.Fatalf("operations %s", r.body)
		}
		for _, o := range v.Observations {
			if o.Kind != "outbox" && o.Kind != "notices" || o.Value == 0 {
				continue
			}
			if o.State != "PENDING" {
				t.Fatalf("%v %s %s", o.Value, o.State, o.Kind)
			}
			return false
		}
		return true
	})
}

// TestProfessionalSourcesRealProcess gives the same professional the same
// kind of work from a property owner, that owner's manager and a company.
// Each source proves its own authority; none inherits another's.
func TestProfessionalSourcesRealProcess(t *testing.T) {
	if !consolidatePropertyOperations() {
		t.Skip("requires the consolidated owner and company sources")
	}
	p := startCrossPlatform(t)
	p.professionalFees()
	law := p.expert("ada@law.cross")
	law.qualify("LAWYER")
	offering := law.draft("TITLE_SEARCH")
	law.ok("POST", "/offerings/"+offering+"/publish", nil)
	law.earns()
	const amount = 5000000

	m := p.managedListing(t, "ps12", []string{"property.view", "professionals.appoint"})
	owner := &member{p: p, token: m.tok, base: "/api/v1/owner/professional-services"}
	otherTok, _ := p.activeOwner(t)
	other := &member{p: p, token: otherTok, base: owner.base}
	manager := &member{p: p, token: m.mgrTok, base: "/api/v1/property-manager/professional-services/OWNER/" + m.mandateID}

	// PS-J09: owner.
	q := law.quote(owner.request(offering, "TITLE_SEARCH", "OWNER", fields{"property_ref": m.propertyID}), amount)
	other.refused(404, "", "POST", "/quotes/"+idIn(q)+"/accept", accepts(q))
	mandate := law.begins(owner.ok("POST", "/quotes/"+idIn(q)+"/accept", accepts(q)))
	r := law.report(mandate, "TITLE_REPORT", "TITLE_SEARCH", fields{"case_id": law.title(mandate)})
	other.refused(404, "", "GET", "/reports/"+idIn(r), nil)
	owner.ok("GET", "/reports/"+idIn(r), nil)
	manager.refused(404, "", "GET", "/reports/"+idIn(r), nil) // the owner's private legal work
	invoice, charge := law.invoice(mandate, amount)
	owner.ok("POST", "/charges/"+idIn(charge)+"/answer", fields{"digest": charge["digest"], "approve": true})
	owner.pays(law, invoice, charge, amount)

	// PS-J46: the report joins the passport of this property only by the
	// professional's offer, the client's consent and the holder's decision.
	offer := fields{"source": "individual-owner", "property_ref": m.propertyID, "public_summary": "The registry search found one owner.", "visibility": "BUYER"}
	wrong := fields{"source": "individual-owner", "property_ref": ids.New(), "public_summary": offer["public_summary"], "visibility": "BUYER"}
	law.refused(409, "PROPERTY_MISMATCH", "POST", "/reports/"+idIn(r)+"/passport", wrong)
	component := law.ok("POST", "/reports/"+idIn(r)+"/passport", offer)
	home := &member{p: p, token: m.tok, base: "/api/v1/owner/properties/" + m.propertyID.String() + "/passport"}
	foreign := &member{p: p, token: otherTok, base: home.base}
	foreign.refused(404, "", "GET", "/offers", nil)
	eventually(t, 60*time.Second, "the holder sees the offer", func() bool { return len(list(home.ok("GET", "/offers", nil))) == 1 })
	home.ok("POST", "/components/"+idIn(component)+"/decide", fields{"version": component["version"], "action": "ACCEPT", "reason": "Matches our papers."})
	buyerTok, buyerID := p.domainUser(platform.DomainMarketplace, "passport@buyer.cross")
	strangerTok, _ := p.domainUser(platform.DomainMarketplace, "passport-stranger@buyer.cross")
	grant := home.ok("POST", "/grants", fields{"grantee_domain": "marketplace", "grantee_id": buyerID, "purpose": "Due diligence before the lease", "expires_at": time.Now().UTC().Add(48 * time.Hour)})
	buyer := &member{p: p, token: buyerTok, base: "/api/v1/marketplace/passports/" + idIn(grant)}
	if raw, _ := json.Marshal(buyer.ok("GET", "", nil)); !strings.Contains(string(raw), idIn(component)) {
		t.Fatalf("shared passport %s", raw)
	}
	buyer.ok("GET", "/components/"+idIn(component)+"/report", nil)
	(&member{p: p, token: strangerTok, base: buyer.base}).refused(404, "", "GET", "", nil)
	home.ok("POST", "/grants/"+idIn(grant)+"/revoke", nil)
	buyer.refused(404, "", "GET", "", nil)

	// PS-J12: the manager works for the mandate, binds nobody, and loses the
	// access the moment the owner ends the mandate.
	asked := manager.request(offering, "TITLE_SEARCH", "OWNER", nil)
	mq := law.quote(asked, amount)
	manager.ok("GET", "/requests/"+asked, nil)
	manager.refused(404, "", "POST", "/quotes/"+idIn(mq)+"/accept", accepts(mq))
	bad := &member{p: p, token: m.mgrTok, base: manager.base}
	bad.refused(403, "", "POST", "/requests", fields{"offering_id": offering, "service": "TITLE_SEARCH", "property_ref": ids.New()})
	assignment := "/api/v1/owner/manager-assignments/" + m.assignmentID
	if r := p.asUser(m.tok, "POST", assignment+"/revoke", fields{"reason_code": "OWNER_DECISION"}, ids.New().String()); r.status >= 300 {
		t.Fatalf("revoke: %d %s", r.status, r.body)
	}
	eventually(t, 60*time.Second, "the ended mandate closes the access", func() bool { return manager.do("GET", "/requests/"+asked, nil).status == 403 })

	t.Run("PS-J10 company", func(t *testing.T) { companyWork(t, p, law, offering, amount) })
	p.delivered(t)
}

func companyWork(t *testing.T, p *crossEnv, law *expert, offering string, amount int64) {
	defer func(outer *testing.T) { p.t = outer }(p.t)
	p.t = t
	b := onboardBusiness(t, p)
	b.supplyBusiness()
	const base = "/professional-services"
	do := func(u *bizUser, method, path string, body any, status int) fields {
		t.Helper()
		var out fields
		_ = json.Unmarshal(dataRaw(b.must(u, method, base+path, body, status)), &out)
		return out
	}
	request := idIn(do(b.owner, "POST", "/requests", fields{"offering_id": offering, "service": "TITLE_SEARCH", "jurisdiction": "NG-LA", "purpose": "Expansion of the hotel", "scope": "Everything needed for an informed decision.", "currency": "NGN", "party_role": "OWNER",
		"requester_name": "Lekki Suites", "origin_type": "PROPERTY_ENQUIRY", "origin_id": ids.New(), "property_ref": b.property}, 200))
	q := law.quote(request, amount)
	rival := onboardBusinessAs(t, p, "Other Suites", "RC7654321")
	rival.must(rival.owner, "POST", base+"/quotes/"+idIn(q)+"/accept", accepts(q), 404)
	mandate := law.begins(do(b.owner, "POST", "/quotes/"+idIn(q)+"/accept", accepts(q), 200))
	r := law.report(mandate, "TITLE_REPORT", "TITLE_SEARCH", fields{"case_id": law.title(mandate)})
	do(b.owner, "GET", "/reports/"+idIn(r), nil, 200)
	rival.must(rival.owner, "GET", base+"/reports/"+idIn(r), nil, 404)

	// One person asks, another approves this exact charge, and only then does
	// the professional hear a yes. Paying is a further, separate step.
	invoice, charge := law.invoice(mandate, amount)
	path := "/charges/" + idIn(charge)
	yes := fields{"digest": charge["digest"], "approve": true}
	do(b.owner, "POST", path+"/answer", yes, 403)
	ask := do(b.owner, "GET", path+"/company-approval", nil, 200)
	yes["company_approval_id"] = b.approval(ask["approval_action"].(string), "finance:approve", "", &amount, "NGN", ask["operation"], "COMPANY", b.owner.org)
	do(b.owner, "POST", path+"/answer", yes, 200)
	b.stepUp(b.owner)
	(&member{p: p, token: b.owner.access, base: "/api/v1/business" + base}).pays(law, invoice, charge, amount)
}
