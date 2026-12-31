package service

import (
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// customer is a user of another service who acts through its signed calls.
type customer struct {
	w       *world
	service platform.Service
	domain  platform.Domain
	id, org ids.ID
}

func (w *world) customer(s platform.Service) *customer {
	d, _ := platform.DomainForService(s)
	u := &customer{w: w, service: s, domain: d, id: ids.New()}
	if d == platform.DomainPropertyManager {
		u.org = ids.New() // the management mandate they act under
	}
	return u
}

func (u *customer) do(method, path string, body any) domaintest.Response {
	u.w.T.Helper()
	return u.w.ServiceAs(u.service, serviceauth.Delegation{ActorDomain: u.domain, ActorID: u.id, OrganizationID: u.org}, method, "/professionals"+path, "cust-"+ids.New().String(), body)
}

func (u *customer) ok(method, path string, body any) map[string]any {
	u.w.T.Helper()
	r := u.do(method, path, body)
	if r.Status >= 300 {
		u.w.T.Fatalf("%s %s: %d %s", method, path, r.Status, r.Raw)
	}
	return r.Data()
}

func (u *customer) refused(status int, code, method, path string, body any) {
	u.w.T.Helper()
	want(u.w.T, u.do(method, path, body), status, code)
}

func (p *person) offer(service string, regions ...string) string {
	p.w.T.Helper()
	id := p.ok("POST", "/offerings", map[string]any{"service": service, "title": "Careful " + service, "description": "Independent professional work with a clear written result.", "jurisdictions": regions, "languages": []string{"en"}, "focus": []string{"RESIDENTIAL"}, "consultation_modes": []string{"VIDEO"}, "fee_basis": "FIXED", "fee_from_minor": 5000000, "currency": "NGN", "turnaround_days": 10})["id"].(string)
	p.ok("POST", "/offerings/"+id+"/publish", nil)
	return id
}

func work(service, region, role string, more map[string]any) map[string]any {
	m := map[string]any{"service": service, "jurisdiction": region, "purpose": "Purchase of a family home", "scope": "Everything needed for an informed decision.", "currency": "NGN", "party_role": role}
	for k, v := range more {
		m[k] = v
	}
	return m
}

func (u *customer) request(offering, service, region, role string, more map[string]any) string {
	u.w.T.Helper()
	m := work(service, region, role, more)
	m["offering_id"], m["requester_name"], m["origin_type"] = offering, "Chidi Buyer", "PROPERTY_ENQUIRY"
	if m["origin_id"] == nil {
		m["origin_id"] = ids.New()
	}
	return u.ok("POST", "/requests", m)["id"].(string)
}

const statement = "I searched my records and asked my colleagues about this matter."

func (p *person) clear(request string) {
	p.w.T.Helper()
	if o := p.ok("POST", "/requests/"+request+"/conflicts", map[string]any{"statement": statement})["outcome"]; o != "CLEAR" {
		p.w.T.Fatalf("conflict check: %v", o)
	}
}

func (p *person) quote(request string, amount int64, more map[string]any) map[string]any {
	p.w.T.Helper()
	m := map[string]any{"basis": "MILESTONE", "lines": []any{map[string]any{"code": "WORK", "description": "The agreed work", "component": "MILESTONE", "amount_minor": amount}}, "deliverables": []string{"Signed report"}, "reliance": "Only the named client may rely on it.", "expense_cap_minor": 100000, "no_show_fee_minor": 25000,
		"ends_on": p.w.RT.Now().AddDate(0, 6, 0).Format(time.DateOnly), "valid_days": 14}
	for k, v := range more {
		m[k] = v
	}
	id := p.ok("POST", "/requests/"+request+"/quotes", m)["id"].(string)
	return p.ok("POST", "/quotes/"+id+"/issue", nil)
}

func acceptance(q map[string]any) map[string]any {
	return map[string]any{"digest": q["digest"], "name": "Chidi Buyer", "capacity": "Buyer in person"}
}

// engage takes p and u from request to active mandate through public steps.
func (p *person) engage(u *customer, offering, service, region string, more map[string]any) string {
	p.w.T.Helper()
	r := u.request(offering, service, region, "BUYER", more)
	p.clear(r)
	q := p.quote(r, 5000000, nil)
	m := u.ok("POST", "/quotes/"+q["id"].(string)+"/accept", acceptance(q))
	p.stepUp()
	p.ok("POST", "/mandates/"+m["id"].(string)+"/accept", map[string]any{"terms_digest": m["terms_digest"]})
	return m["id"].(string)
}

func items(d map[string]any) []any { return d["items"].([]any) }

// PS-J07: only eligible services are found, and the answer follows authority.
func TestPS03VerifiedDirectoryAndDiscovery(t *testing.T) {
	w := newWorld(t)
	p := w.signUp("valuer")
	draft := p.ok("POST", "/offerings", map[string]any{"service": "VALUATION", "title": "House valuations", "description": "Market value for homes, with comparables.", "jurisdictions": []string{"NG-LA"}, "fee_basis": "ON_REQUEST"})["id"].(string)
	p.refused(403, "NOT_ELIGIBLE", "POST", "/offerings/"+draft+"/publish", nil)
	cred := p.qualify("VALUER", "NG-LA")
	p.ok("POST", "/offerings/"+draft+"/publish", nil)
	p.refused(422, "UNKNOWN_PRACTITIONER", "POST", "/offerings", map[string]any{"service": "VALUATION", "title": "House valuations", "description": "Market value for homes, with comparables.", "jurisdictions": []string{"NG-LA"}, "fee_basis": "ON_REQUEST", "practitioner_ids": []ids.ID{w.signUp("x").id}})
	market := w.customer(platform.MarketplaceService)
	find := func(q string) int {
		t.Helper()
		public := w.public("GET", "/directory"+q, nil)
		want(t, public, 200, "")
		n := len(items(market.ok("GET", "/offerings"+q, nil)))
		if n != len(public.Items()) {
			t.Fatalf("signed and public search differ for %s", q)
		}
		for _, secret := range []string{"LIC-", "@pro.test", "password", "licence_number"} {
			if strings.Contains(string(public.Raw), secret) {
				t.Fatalf("the directory reveals %s", secret)
			}
		}
		return n
	}
	for q, n := range map[string]int{"": 1, "?service=VALUATION&jurisdiction=NG-LA": 1, "?jurisdiction=NG-FC": 0, "?service=LAND_SURVEY": 0, "?verified_firm=true": 0, "?min_rating=4": 0, "?sort=fee&accepting=true": 1} {
		if got := find(q); got != n {
			t.Errorf("search %q found %d, want %d", q, got, n)
		}
	}
	want(t, w.public("GET", "/directory?sort=secret", nil), 400, "")
	card := w.public("GET", "/directory/"+draft, nil)
	if n := card.Data()["practitioners"].([]any)[0].(map[string]any); n["issuing_body"] != "Professional Council" {
		t.Fatalf("card %s", card.Raw)
	}
	// An unrelated service user cannot ask for another service or region.
	bad := work("LAND_SURVEY", "NG-LA", "BUYER", map[string]any{"offering_id": draft, "requester_name": "Someone", "origin_type": "ENQUIRY", "origin_id": ids.New()})
	market.refused(422, "SERVICE_MISMATCH", "POST", "/requests", bad)
	bad["service"], bad["jurisdiction"] = "VALUATION", "NG-FC"
	market.refused(404, "SERVICE_NOT_FOUND", "POST", "/requests", bad)
	want(t, w.Service(platform.MarketplaceService, ids.Nil, "POST", "/professionals/requests", "no-actor-1", bad), 403, "")

	restrict := map[string]any{"scope": "CREDENTIAL", "target_id": cred, "effect": "NO_NEW_WORK", "reason_code": "REGULATOR_NOTICE", "reason": "Regulator notice", "decision_reference": "case-d-1", "decision_version": 1}
	want(t, w.Service(platform.AdminService, ids.Nil, "POST", "/professionals/restrictions", "restrict-d1", restrict), 201, "")
	if find("") != 0 {
		t.Fatal("a restricted professional is still listed")
	}
	market.refused(404, "SERVICE_NOT_FOUND", "GET", "/offerings/"+draft, nil)
	want(t, w.Service(platform.AdminService, ids.Nil, "POST", "/professionals/restrictions/lift", "lift-d1", map[string]any{"decision_reference": "case-d-1", "target_id": cred, "lifted_reference": "case-d-2"}), 200, "")
	if find("") != 1 {
		t.Fatal("a lifted restriction still hides the service")
	}
	p.ok("POST", "/offerings/"+draft+"/pause", nil)
	if find("") != 0 {
		t.Fatal("a paused service is listed")
	}
}

// PS-J13 and PS-J14, service part of PS-J09 and PS-J10: request to mandate, races, conflicts, changes.
func TestPS04QuoteConflictMandateLifecycle(t *testing.T) {
	w := newWorld(t)
	law := w.signUp("law")
	law.qualify("LAWYER", "NG")
	offering := law.offer("CONVEYANCING", "NG")
	buyer, stranger := w.customer(platform.MarketplaceService), w.customer(platform.MarketplaceService)
	property := ids.New()
	r := buyer.request(offering, "CONVEYANCING", "NG-LA", "BUYER", map[string]any{"property_ref": property})
	stranger.refused(404, "REQUEST_NOT_FOUND", "GET", "/requests/"+r, nil)
	stranger.refused(404, "REQUEST_NOT_FOUND", "POST", "/requests/"+r+"/withdraw", map[string]any{})
	law.ok("POST", "/requests/"+r+"/messages", map[string]any{"body": "Is there a survey plan?"})
	buyer.ok("POST", "/requests/"+r+"/messages", map[string]any{"body": "Yes, from 2019."})
	first := law.quote(r, 9000000, nil)
	second := law.quote(r, 8000000, nil) // supersedes the first
	buyer.refused(409, "QUOTE_NOT_OPEN", "POST", "/quotes/"+first["id"].(string)+"/accept", acceptance(first))
	stranger.refused(404, "QUOTE_NOT_FOUND", "POST", "/quotes/"+second["id"].(string)+"/accept", acceptance(second))
	wrong := acceptance(first)
	buyer.refused(409, "QUOTE_CHANGED", "POST", "/quotes/"+second["id"].(string)+"/accept", wrong)

	// Two acceptances at once make one mandate.
	var wg sync.WaitGroup
	status := make([]int, 2)
	var mandate map[string]any
	for i := range status {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res := w.ServiceAs(buyer.service, serviceauth.Delegation{ActorDomain: buyer.domain, ActorID: buyer.id}, "POST", "/professionals/quotes/"+second["id"].(string)+"/accept", []string{"race-0001", "race-0002"}[i], acceptance(second))
			status[i] = res.Status
			if res.Status == 201 {
				mandate = res.Data()
			}
		}()
	}
	wg.Wait()
	if status[0]+status[1] != 201+409 {
		t.Fatalf("racing acceptances answered %v", status)
	}
	id := mandate["id"].(string)
	sign := map[string]any{"terms_digest": mandate["terms_digest"]}
	law.stepUp()
	law.refused(403, "CONFLICT_CHECK_REQUIRED", "POST", "/mandates/"+id+"/accept", sign)
	law.clear(r)
	law.refused(409, "TERMS_CHANGED", "POST", "/mandates/"+id+"/accept", map[string]any{"terms_digest": strings.Repeat("0", 64)})
	if v := law.ok("POST", "/mandates/"+id+"/accept", sign); v["state"] != "ACTIVE" || v["provider_credential_id"] == nil {
		t.Fatalf("mandate %v", v)
	}

	// The seller of the same property cannot be represented as well.
	seller := w.customer(platform.IndividualOwnerService)
	r2 := seller.request(offering, "CONVEYANCING", "NG-LA", "SELLER", map[string]any{"property_ref": property})
	q2 := law.quote(r2, 1000000, nil)
	c := law.ok("POST", "/requests/"+r2+"/conflicts", map[string]any{"statement": statement})
	if c["outcome"] != "BLOCKED" {
		t.Fatalf("concealed conflict: %v", c)
	}
	m2 := seller.ok("POST", "/quotes/"+q2["id"].(string)+"/accept", acceptance(q2))
	law.refused(403, "CONFLICT_BLOCKED", "POST", "/mandates/"+m2["id"].(string)+"/accept", map[string]any{"terms_digest": m2["terms_digest"]})

	// A minor conflict needs the client's informed consent.
	r3 := buyer.request(offering, "CONVEYANCING", "NG-LA", "BUYER", nil)
	c = law.ok("POST", "/requests/"+r3+"/conflicts", map[string]any{"statement": statement, "interests": []any{map[string]any{"code": "PRIOR_WORK", "detail": "I advised the seller's bank in 2020."}}})
	if c["outcome"] != "WAIVER_REQUIRED" {
		t.Fatalf("outcome %v", c)
	}
	q3 := law.quote(r3, 1000000, nil)
	m3 := buyer.ok("POST", "/quotes/"+q3["id"].(string)+"/accept", acceptance(q3))
	law.refused(403, "CONFLICT_WAIVER_REQUIRED", "POST", "/mandates/"+m3["id"].(string)+"/accept", map[string]any{"terms_digest": m3["terms_digest"]})
	disclosed := buyer.ok("GET", "/requests/"+r3+"/conflict", nil)
	buyer.ok("POST", "/requests/"+r3+"/conflict/waive", map[string]any{"digest": disclosed["digest"], "name": "Chidi Buyer"})
	law.ok("POST", "/mandates/"+m3["id"].(string)+"/accept", map[string]any{"terms_digest": m3["terms_digest"]})

	// More money needs a new yes to the exact change.
	x := law.ok("POST", "/mandates/"+id+"/changes", map[string]any{"kind": "FEE", "description": "A second search at the registry.", "amount_minor": 500000})
	if v := law.ok("GET", "/mandates/"+id, nil); v["fee_minor"] != 8000000.0 {
		t.Fatalf("a proposal changed the fee: %v", v["fee_minor"])
	}
	answer := "/mandates/" + id + "/changes/" + x["id"].(string) + "/answer"
	stranger.refused(404, "CHANGE_NOT_FOUND", "POST", answer, map[string]any{"accept": true, "digest": x["digest"]})
	buyer.ok("POST", answer, map[string]any{"accept": true, "digest": x["digest"]})
	buyer.refused(409, "", "POST", answer, map[string]any{"accept": true, "digest": x["digest"]})
	if v := buyer.ok("GET", "/mandates/"+id, nil); v["fee_minor"] != 8500000.0 {
		t.Fatalf("fee %v", v["fee_minor"])
	}

	// Referral outside competence, expiry, and termination by the client.
	r4 := buyer.request(offering, "CONVEYANCING", "NG-LA", "BUYER", nil)
	if v := law.ok("POST", "/requests/"+r4+"/answer", map[string]any{"outcome": "REFERRED", "reason": "OUTSIDE_COMPETENCE"}); v["state"] != "REFERRED" {
		t.Fatalf("request %v", v)
	}
	buyer.ok("POST", "/mandates/"+m3["id"].(string)+"/terminate", map[string]any{"reason": "I no longer buy it"})
	w.now += 200 * 24 * time.Hour
	w.sweep()
	w.session(law)
	if s := w.scan(`SELECT state FROM mandates WHERE id=$1`, id); s != "EXPIRED" {
		t.Fatalf("mandate %s after its end date", s)
	}
	law.refused(409, "MANDATE_NOT_ACTIVE", "POST", "/bookings", map[string]any{"mandate_id": id, "kind": "SITE_VISIT", "mode": "IN_PERSON", "title": "Site visit", "local_start": "2030-01-07T10:00", "timezone": "Africa/Lagos", "minutes": 60})
}

// PS-J14: the person who designed a project cannot certify it, even from
// another workspace, and no client can waive that.
func TestPS04IndependenceAcrossWorkspaces(t *testing.T) {
	w := newWorld(t)
	p := w.signUp("engineer")
	p.qualify("STRUCTURAL_ENGINEER", "NG")
	design := p.offer("STRUCTURAL_ENGINEERING", "NG")
	owner, project := w.customer(platform.IndividualOwnerService), ids.New()
	p.engage(owner, design, "STRUCTURAL_ENGINEERING", "NG-LA", map[string]any{"project_ref": project})
	p.firm("Second Look Ltd")
	inspect := p.offer("BUILDING_INSPECTION", "NG")
	r := owner.request(inspect, "BUILDING_INSPECTION", "NG-LA", "OWNER", map[string]any{"project_ref": project})
	c := p.ok("POST", "/requests/"+r+"/conflicts", map[string]any{"statement": statement, "interests": []any{map[string]any{"code": "DESIGNER_ON_PROJECT", "detail": "I designed the frame personally."}}})
	if c["outcome"] != "BLOCKED" {
		t.Fatalf("a designer may inspect their own design: %v", c)
	}
	owner.refused(409, "NOT_WAIVABLE", "POST", "/requests/"+r+"/conflict/waive", map[string]any{"digest": c["digest"], "name": "Olu Owner"})
	// Another engineer of the same firm is not independent of that design
	// only when the firm made it; the personal design stays the person's.
	q := w.signUp("other-engineer")
	q.qualify("STRUCTURAL_ENGINEER", "NG")
	p.join(q, p.workspace("Second Look Ltd"), "INDEPENDENT_INSPECTOR")
	if o := q.ok("POST", "/requests/"+r+"/conflicts", map[string]any{"statement": statement})["outcome"]; o != "CLEAR" {
		t.Fatalf("independent colleague: %v", o)
	}
}

// PS-J08: an off-platform client is served without any platform identity.
func TestPS21OffPlatformClient(t *testing.T) {
	w := newWorld(t)
	p := w.signUp("surveyor")
	p.qualify("SURVEYOR", "NG-LA")
	client := map[string]any{"kind": "INDIVIDUAL", "name": "Mama Ngozi", "email": "ngozi@example.test", "consent_basis": "CLIENT_REQUEST", "consent_at": w.RT.Now()}
	k := p.ok("POST", "/clients", client)["id"].(string)
	p.refused(409, "DUPLICATE", "POST", "/clients", client)
	lead := p.ok("POST", "/leads", map[string]any{"title": "Boundary survey", "source": "REFERRAL", "client_id": k})["id"].(string)
	d := work("LAND_SURVEY", "NG-LA", "OWNER", map[string]any{"client_id": k, "lead_id": lead, "property_label": "Plot 7, Epe"})
	r := p.ok("POST", "/requests", d)["id"].(string)
	p.clear(r)
	q := p.quote(r, 3000000, nil)
	link := p.ok("POST", "/clients/"+k+"/access", map[string]any{"days": 14})["access_token"]
	open := func(path string, input map[string]any) domaintest.Response {
		body := map[string]any{"access_token": link}
		if input != nil {
			body["input"] = input
		}
		return w.public("POST", "/client-access"+path, body)
	}
	seen := open("/requests/"+r+"/read", nil)
	want(t, seen, 200, "")
	res := open("/quotes/"+q["id"].(string)+"/accept", acceptance(q))
	want(t, res, 201, "")
	m := res.Data()
	p.stepUp()
	p.ok("POST", "/mandates/"+m["id"].(string)+"/accept", map[string]any{"terms_digest": m["terms_digest"]})
	if m["party_id"] != nil || m["property_ref"] != nil || m["property_label"] != "Plot 7, Epe" {
		t.Fatalf("a platform reference was invented: %v", m)
	}
	if s := w.scan(`SELECT state FROM leads WHERE id=$1`, lead); s != "WON" {
		t.Fatalf("lead %s", s)
	}
	// Another workspace may know the same person and never learns of this one.
	other := w.signUp("rival")
	other.refused(404, "CLIENT_NOT_FOUND", "GET", "/clients/"+k, nil)
	other.ok("POST", "/clients", client)
	other.refused(404, "MANDATE_NOT_FOUND", "GET", "/mandates/"+m["id"].(string), nil)
	want(t, p.do("DELETE", "/clients/"+k+"/access", nil), 200, "")
	want(t, open("/requests/"+r+"/read", nil), 401, "ACCESS_LINK_INVALID")
	if n := w.scan(`SELECT count(*)::text FROM idempotency_records WHERE position($1::bytea in response_body)>0`, []byte(link.(string))); n != "0" {
		t.Fatal("the private link was stored")
	}
}

// PS-J25: one slot, one confirmation; local time; access; missed visits.
func TestPS15CalendarConcurrencyAndVisit(t *testing.T) {
	w := newWorld(t)
	p := w.signUp("inspector")
	p.qualify("INSPECTOR", "NG")
	off := p.offer("BUILDING_INSPECTION", "NG")
	a, b := w.customer(platform.MarketplaceService), w.customer(platform.PropertyManagerService)
	ma, mb := p.engage(a, off, "BUILDING_INSPECTION", "NG-LA", nil), p.engage(b, off, "BUILDING_INSPECTION", "NG-LA", nil)
	// Without a mandate a manager is nobody; under another one they see nothing.
	ended := *b
	ended.org = ids.Nil
	ended.refused(403, "MANAGEMENT_MANDATE_REQUIRED", "GET", "/mandates/"+mb, nil)
	ended.org = ids.New()
	ended.refused(404, "MANDATE_NOT_FOUND", "GET", "/mandates/"+mb, nil)
	day := w.RT.Now().AddDate(0, 0, 3)
	local := func(h string) string { return day.Format(time.DateOnly) + "T" + h }
	visit := func(m, at string) map[string]any {
		return p.ok("POST", "/bookings", map[string]any{"mandate_id": m, "kind": "SITE_VISIT", "mode": "IN_PERSON", "title": "Inspection visit", "local_start": local(at), "timezone": "Africa/Lagos", "minutes": 60, "buffer_minutes": 30})
	}
	p.ok("PUT", "/availability", map[string]any{"timezone": "Africa/Lagos", "rules": []any{map[string]any{"weekday": int(day.Weekday()), "starts_minute": 480, "ends_minute": 1080}}})
	p.refused(409, "OUTSIDE_AVAILABILITY", "POST", "/bookings", map[string]any{"mandate_id": ma, "kind": "SITE_VISIT", "mode": "IN_PERSON", "title": "Too early", "local_start": local("05:00"), "timezone": "Africa/Lagos", "minutes": 60})
	va, vb := visit(ma, "10:00"), visit(mb, "10:30")
	// Timestamptz may be decoded in the database driver's local zone.
	// Compare the entire UTC instant, including the calendar date.
	instant, parseErr := time.Parse(time.RFC3339Nano, va["starts_at"].(string))
	if parseErr != nil || !instant.Equal(time.Date(day.Year(), day.Month(), day.Day(), 9, 0, 0, 0, time.UTC)) {
		t.Fatalf("10:00 in Lagos became %v", va["starts_at"])
	}
	p.refused(409, "CLIENT_CONFIRMS", "POST", "/bookings/"+va["id"].(string)+"/confirm", nil)
	res := make([]domaintest.Response, 2)
	var wg sync.WaitGroup
	for i, x := range []struct {
		u *customer
		b map[string]any
	}{{a, va}, {b, vb}} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res[i] = w.ServiceAs(x.u.service, serviceauth.Delegation{ActorDomain: x.u.domain, ActorID: x.u.id, OrganizationID: x.u.org}, "POST", "/professionals/bookings/"+x.b["id"].(string)+"/answer", "slot-"+ids.New().String(), map[string]any{"version": x.b["version"], "state": "CONFIRMED", "allows_access": true, "scope": "Ground floor and roof"})
		}()
	}
	wg.Wait()
	if res[0].Status+res[1].Status != 200+409 {
		t.Fatalf("one slot confirmed twice: %d %d", res[0].Status, res[1].Status)
	}
	won, u := va, a
	if res[1].Status == 200 {
		won, u = vb, b
	}
	path := "/bookings/" + won["id"].(string)
	in := map[string]any{"kind": "CHECK_IN", "consent": true, "latitude": 6.4551234, "longitude": 3.3942345}
	p.refused(403, "ACCESS_NOT_GRANTED", "POST", path+"/visit", in) // three days early
	var start time.Time
	// Moving the visit ends the permission that was given for the old time.
	moved := p.ok("POST", path+"/reschedule", map[string]any{"version": 2, "local_start": local("14:00"), "timezone": "Africa/Lagos", "minutes": 60, "reason": "Traffic closure"})
	if moved["state"] != "PROPOSED" {
		t.Fatalf("moved booking %v", moved["state"])
	}
	u.ok("POST", path+"/answer", map[string]any{"version": moved["version"], "state": "CONFIRMED", "allows_access": true, "scope": "Ground floor and roof"})
	start, _ = time.Parse(time.RFC3339, moved["starts_at"].(string))
	w.now += start.Sub(w.RT.Now()) + time.Minute
	w.session(p)
	v := p.ok("POST", path+"/visit", in)
	if v["latitude"] != 6.455 {
		t.Fatalf("location was not coarsened: %v", v["latitude"])
	}
	p.refused(409, "", "POST", path+"/visit", in) // a permission is used once
	p.ok("POST", path+"/visit", map[string]any{"kind": "SAFETY", "note": "Loose cable on the stairs."})
	p.ok("POST", path+"/visit", map[string]any{"kind": "CHECK_OUT"})
	if s := p.ok("GET", path, nil); s["state"] != "COMPLETED" || len(s["records"].([]any)) != 3 {
		t.Fatalf("visit %v", s)
	}

	// The agreed fee for a missed appointment still needs the client's yes.
	call := p.ok("POST", "/bookings", map[string]any{"mandate_id": ma, "kind": "CONSULTATION", "mode": "REMOTE", "title": "Results call", "local_start": w.RT.Now().AddDate(0, 0, 7).Format(time.DateOnly) + "T10:00", "timezone": "Africa/Lagos", "minutes": 30})
	a.ok("POST", "/bookings/"+call["id"].(string)+"/answer", map[string]any{"version": call["version"], "state": "CONFIRMED"})
	w.now += 8 * 24 * time.Hour
	w.session(p)
	p.ok("POST", "/bookings/"+call["id"].(string)+"/finish", map[string]any{"state": "NO_SHOW", "reason": "Nobody joined"})
	fee := p.ok("POST", "/bookings/"+call["id"].(string)+"/no-show-fee", nil)
	if fee["state"] != "PROPOSED" || fee["amount_minor"] != 25000.0 {
		t.Fatalf("fee %v", fee)
	}
	p.refused(409, "ALREADY_PROPOSED", "POST", "/bookings/"+call["id"].(string)+"/no-show-fee", nil)
	a.ok("POST", "/mandates/"+ma+"/changes/"+fee["id"].(string)+"/answer", map[string]any{"accept": false, "digest": fee["digest"]})
	if m := p.ok("GET", "/mandates/"+ma, nil); m["fee_minor"] != 5000000.0 {
		t.Fatalf("a declined fee was added: %v", m["fee_minor"])
	}
}

// PS-J06 and PS-J56 (service part): lapsed authority stops existing work.
func TestPS02ExpiryRevocation(t *testing.T) {
	w := newWorld(t)
	p := w.signUp("lapse")
	cred := p.qualify("VALUER", "NG")
	p.qualify("SURVEYOR", "NG")
	value, survey := p.offer("VALUATION", "NG"), p.offer("LAND_SURVEY", "NG")
	u := w.customer(platform.MarketplaceService)
	mv, ms := p.engage(u, value, "VALUATION", "NG-LA", nil), p.engage(u, survey, "LAND_SURVEY", "NG-LA", nil)
	if _, err := w.RT.Pool.Exec(t.Context(), `UPDATE credentials SET expires_at=now()-interval '1 minute',version=version+1 WHERE id=$1`, cred); err != nil {
		t.Fatal(err)
	}
	w.mu.Lock()
	for _, c := range w.cases { // Verification lets the first credential lapse
		if c.body["caller_reference"] == "professional:"+p.id.String() {
			c.status = "EXPIRED"
		}
	}
	w.mu.Unlock()
	w.sweep()
	if s := p.ok("GET", "/mandates/"+mv, nil)["state"]; s != "PAUSED" {
		t.Fatalf("valuation mandate %v after the licence lapsed", s)
	}
	if s := p.ok("GET", "/mandates/"+ms, nil)["state"]; s != "ACTIVE" {
		t.Fatalf("survey mandate %v", s)
	}
	p.refused(403, "NOT_ELIGIBLE", "POST", "/mandates/"+mv+"/resume", nil)
	p.submitCredential(cred)
	w.decide("VERIFIED", 300*24*time.Hour)
	w.sweep()
	if s := p.ok("POST", "/mandates/"+mv+"/resume", nil)["state"]; s != "ACTIVE" {
		t.Fatalf("resume %v", s)
	}
	// A suspension of the account reaches every mandate at once.
	want(t, w.Service(platform.AdminService, ids.Nil, "POST", "/professionals/restrictions", "restrict-all", map[string]any{"scope": "ACCOUNT", "target_id": p.id, "effect": "FULL", "reason_code": "FRAUD_CONFIRMED", "reason": "Decided case", "decision_reference": "case-f-1", "decision_version": 1}), 201, "")
	for _, m := range []string{mv, ms} {
		if s := w.scan(`SELECT state FROM mandates WHERE id=$1`, m); s != "PAUSED" {
			t.Fatalf("mandate %s under a restricted account", s)
		}
	}
}
