package service

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/credentials"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func (w *world) eligible(account ids.ID, service, region string) (bool, error) {
	e, err := credentials.Eligible(core.NewSystem(context.Background(), core.NewEnv(w.RT), nil), account, service, region, false)
	return e.Eligible, err
}

func (w *world) at(d time.Duration) string {
	return w.RT.Now().Add(d).UTC().Truncate(time.Second).Format(time.RFC3339)
}

func (w *world) course(trainer *person, more obj) obj {
	c := obj{"kind": "COURSE", "title": "Reading a building", "summary": "Two evenings on structure, damp and safe access.", "trainer_id": trainer.id, "service": "BUILDING_INSPECTION", "region": "NG-LA", "language": "en", "mode": "ONLINE", "accessibility": "Captions and slides in large type.", "timezone": "Africa/Lagos", "capacity": 2, "currency": "NGN", "min_attendance": 50, "refund_days": 1,
		"sessions": []any{obj{"title": "One", "starts_at": w.at(72 * time.Hour), "ends_at": w.at(74 * time.Hour)}, obj{"title": "Two", "starts_at": w.at(96 * time.Hour), "ends_at": w.at(98 * time.Hour)}}}
	for k, v := range more {
		c[k] = v
	}
	return c
}

func (p *person) opens(body obj) map[string]any {
	p.w.T.Helper()
	x := p.ok("POST", "/courses", body)
	p.stepUp()
	return p.ok("POST", "/courses/"+x["id"].(string)+"/publish", obj{"version": x["version"]})
}

func seatOn(x map[string]any, name string) obj { return obj{"digest": x["digest"], "name": name} }

func hasEntry(v any, state string, tenths float64) bool {
	for _, e := range v.([]any) {
		if e := e.(map[string]any); e["state"] == state && e["credit_tenths"] == tenths {
			return true
		}
	}
	return false
}

// PS-J50. Training is recorded, signed and revocable, seats never overbook,
// paid places follow Payment, and nothing here changes who may do the work.
func TestPS29EducationCPDAndCredentialBoundary(t *testing.T) {
	var pay payments
	w := newWorld(t, withPayment(&pay))
	admin := ids.New()
	tutor := w.signUp("tutor")
	draft := tutor.ok("POST", "/courses", w.course(tutor, nil))
	tutor.stepUp()
	if s := tutor.do("POST", "/courses/"+draft["id"].(string)+"/publish", obj{"version": draft["version"]}); s.Status < 400 {
		t.Fatalf("an unqualified trainer published: %v", s)
	}
	tutor.qualify("INSPECTOR", "NG")

	// CPD: the rule is the administrator's, the credit needs an approved document.
	resp := w.admin(admin, "POST", "/professionals/learning/cpd-rules", obj{"code": "INSPECTORS_CPD", "body": "Institute of Inspectors", "profession": "INSPECTOR", "region": "NG", "required_tenths": 200, "period_months": 12, "reference": "Handbook 2026, section 4", "effective_on": "2026-01-01"})
	want(t, resp, 201, "")
	rule := resp.Data()["id"]
	proof := tutor.upload()
	body := w.course(tutor, obj{"cpd_rule_id": rule, "credit_tenths": 60, "accreditation_media": proof, "pass_score": 60, "materials": []any{tutor.upload()}})
	tutor.refused(422, "ACCREDITATION_INCOMPLETE", "POST", "/courses", w.course(tutor, obj{"credit_tenths": 60}))
	x := tutor.opens(body)
	id := x["id"].(string)
	tutor.refused(409, "COURSE_PUBLISHED", "PUT", "/courses/"+id, body)
	want(t, w.admin(admin, "POST", "/professionals/learning/courses/"+id+"/accreditation", obj{"version": tutor.ok("GET", "/courses/"+id, nil)["version"], "approve": true, "reason": "The approval letter matches the register.", "decision_reference": "CPD-1"}), 200, "")
	shown := w.public("GET", "/directory/courses/"+id, nil)
	want(t, shown, 200, "")
	if m, _ := shown.Data()["materials"].([]any); len(m) != 0 || shown.Data()["accreditation_media"] != nil {
		t.Fatalf("private files are public: %v", shown.Data())
	}

	// Two seats, six people at once.
	people := make([]*person, 6)
	for i := range people {
		people[i] = w.signUp("learner" + itoa(i))
	}
	tutor.refused(409, "SELF_DEALING", "POST", "/directory/courses/"+id+"/enrol", seatOn(x, "Tutor"))
	places := make([]map[string]any, 6)
	var wg sync.WaitGroup
	for i, p := range people {
		wg.Add(1)
		go func() {
			defer wg.Done()
			b := seatOn(x, "Learner "+itoa(i))
			b["wait"] = true
			if r := p.do("POST", "/directory/courses/"+id+"/enrol", b); r.Status == 201 {
				places[i] = r.Data()
			}
		}()
	}
	wg.Wait()
	var in, waiting []int
	for i, e := range places {
		if e == nil {
			t.Fatalf("learner %d got no answer", i)
		}
		if e["state"] == "ENROLLED" {
			in = append(in, i)
		} else if e["state"] == "WAITLISTED" {
			waiting = append(waiting, i)
		}
	}
	if len(in) != 2 || len(waiting) != 4 {
		t.Fatalf("%d seated, %d waiting", len(in), len(waiting))
	}
	ann, bob := people[in[0]], people[in[1]]
	e, b := places[in[0]]["id"].(string), places[in[1]]["id"].(string)
	bob.refused(404, "ENROLMENT_NOT_FOUND", "GET", "/learning/enrolments/"+e, nil)
	ann.refused(404, "ENROLMENT_NOT_FOUND", "POST", "/course-enrolments/"+e+"/records", obj{"score": 100})
	mat := ann.ok("GET", "/learning/enrolments/"+e, nil)["course"].(map[string]any)["materials"].([]any)[0].(string)
	ann.ok("POST", "/learning/enrolments/"+e+"/materials/"+mat+"/download", nil)
	people[waiting[0]].refused(404, "MATERIAL_NOT_FOUND", "POST", "/learning/enrolments/"+places[waiting[0]]["id"].(string)+"/materials/"+mat+"/download", nil)

	// A returned place goes to somebody who waited.
	bob.ok("POST", "/learning/enrolments/"+b+"/cancel", obj{"reason": "I am travelling."})
	seated := 0
	for _, i := range waiting {
		if people[i].ok("GET", "/learning/enrolments/"+places[i]["id"].(string), nil)["state"] == "ENROLLED" {
			seated++
		}
	}
	if seated != 1 || tutor.ok("GET", "/courses/"+id, nil)["seats_taken"] != 2.0 {
		t.Fatalf("%d moved up", seated)
	}

	sessions := x["sessions"].([]any)
	session := func(n int) any { return sessions[n].(map[string]any)["id"] }
	tutor.refused(409, "SESSION_NOT_STARTED", "POST", "/course-enrolments/"+e+"/records", obj{"session_id": session(0), "present": true})
	w.now += 100 * time.Hour
	w.session(tutor)
	w.session(ann)
	tutor.ok("POST", "/course-enrolments/"+e+"/records", obj{"session_id": session(0), "present": true})
	tutor.stepUp()
	tutor.refused(409, "REQUIREMENTS_NOT_MET", "POST", "/course-enrolments/"+e+"/finish", obj{"completed": true})
	tutor.ok("POST", "/course-enrolments/"+e+"/records", obj{"score": 71})
	done := tutor.ok("POST", "/course-enrolments/"+e+"/finish", obj{"completed": true})
	cert := done["certificate"].(map[string]any)
	if cert["kind"] != "COMPLETION" || cert["credit_tenths"] != 60.0 || cert["badge"] != false {
		t.Fatalf("certificate %v", cert)
	}

	// The certificate verifies but is no qualification.
	check := func(code any) map[string]any {
		r := w.public("POST", "/directory/certificates/verify", obj{"code": code})
		want(t, r, 200, "")
		return r.Data()
	}
	if v := check(cert["code"]); v["signature_valid"] != true || v["state"] != "VALID" || v["licence"] != false || v["learner_name"] != nil {
		t.Fatalf("verification %v", v)
	}
	if r := ann.ok("GET", "/credentials", nil); len(items(r)) != 0 {
		t.Fatalf("training became a credential: %v", r)
	}
	if v := ann.do("POST", "/offerings", obj{}); v.Status < 400 {
		t.Fatal("training opened an offering")
	}
	ok, err := w.eligible(ann.id, "BUILDING_INSPECTION", "NG-LA")
	if err != nil || ok {
		t.Fatalf("a certificate made somebody eligible: %v %v", ok, err)
	}

	ann.ok("POST", "/learning/cpd/plans", obj{"rule_id": rule, "starts_on": w.at(-240 * time.Hour)[:10]})
	claim := obj{"rule_id": rule, "title": "Fire doors", "provider": "Another school", "credit_tenths": 150, "done_on": w.at(-48 * time.Hour)[:10], "media_id": ann.upload()}
	k := ann.ok("POST", "/learning/cpd/claims", claim)
	g := ann.ok("GET", "/learning/cpd", nil)
	if p := g["plans"].([]any)[0].(map[string]any); p["credited_tenths"] != 60.0 || p["claimed_tenths"] != 150.0 || p["remaining_tenths"] != 140.0 {
		t.Fatalf("an unproved claim counted: %v", p)
	}
	want(t, w.admin(admin, "POST", "/professionals/learning/cpd-claims/"+k["id"].(string)+"/decide", obj{"version": k["version"], "outcome": "REJECTED", "reason": "The document names another person.", "decision_reference": "CPD-2"}), 200, "")
	want(t, w.admin(admin, "POST", "/professionals/learning/cpd-claims/"+k["id"].(string)+"/decide", obj{"version": 2, "outcome": "VERIFIED", "reason": "A second try on a decided claim.", "decision_reference": "CPD-3"}), 409, "INVALID_STATE_TRANSITION")

	// The badge is the learner's choice, and ends with the certificate.
	cid := cert["id"].(string)
	want(t, w.public("GET", "/directory/profiles/"+ann.id.String(), nil), 404, "PROFILE_NOT_FOUND")
	tutor.refused(404, "CERTIFICATE_NOT_FOUND", "POST", "/learning/certificates/"+cid+"/badge", obj{"show": true})
	ann.ok("POST", "/learning/certificates/"+cid+"/badge", obj{"show": true})
	want(t, w.public("GET", "/directory/profiles/"+ann.id.String(), nil), 200, "")
	if v := check(cert["code"]); v["learner_name"] == nil {
		t.Fatalf("a shown badge has no name: %v", v)
	}
	tutor.stepUp()
	next := tutor.ok("POST", "/course-certificates/"+cid+"/correct", obj{"name": "Ann Learner-Bello", "reason": "The surname was misspelt."})
	if v := check(cert["code"]); v["state"] != "SUPERSEDED" || v["credit_tenths"] != 0.0 {
		t.Fatalf("the old certificate still counts: %v", v)
	}
	tutor.ok("POST", "/course-certificates/"+next["id"].(string)+"/revoke", obj{"reason": "Somebody else sat the test."})
	want(t, w.public("GET", "/directory/profiles/"+ann.id.String(), nil), 404, "PROFILE_NOT_FOUND")
	ann.refused(409, "CERTIFICATE_NOT_VALID", "POST", "/learning/certificates/"+next["id"].(string)+"/badge", obj{"show": true})
	g = ann.ok("GET", "/learning/cpd", nil)
	if g["plans"].([]any)[0].(map[string]any)["credited_tenths"] != 0.0 || !hasEntry(g["entries"], "REVOKED", 60) {
		t.Fatalf("revoked credit counts: %v", g)
	}

	// Mentorship: only a qualified mentor hears of it, and only the mentor accepts.
	ask := obj{"mentor_email": tutor.email, "discipline": "INSPECTOR", "goals": "Learn to write clear defect notes.", "ends_on": w.at(2000 * time.Hour)[:10]}
	want(t, ann.do("POST", "/learning/mentorships", ask), 202, "")
	ask["mentor_email"] = people[waiting[0]].email
	want(t, ann.do("POST", "/learning/mentorships", ask), 202, "") // the same answer; no such mentor
	list := items(ann.ok("GET", "/learning/mentorships", nil))
	if len(list) != 1 {
		t.Fatalf("mentorships %v", list)
	}
	mid := "/learning/mentorships/" + list[0].(map[string]any)["id"].(string)
	ann.refused(403, "MENTOR_ONLY", "POST", mid+"/state", obj{"outcome": "ACTIVE"})
	tutor.ok("POST", mid+"/state", obj{"outcome": "ACTIVE"})
	ann.ok("POST", mid+"/notes", obj{"met_on": w.at(0)[:10], "note": "We read two reports together."})
	bob = people[waiting[1]]
	w.session(bob)
	bob.refused(404, "MENTORSHIP_NOT_FOUND", "GET", mid, nil)
}

// Paid places: one collection each, no place without confirmed money, and a
// cancellation holds the money for Payment's refund.
func TestPS29PaidTrainingFollowsPayment(t *testing.T) {
	var pay payments
	w := newWorld(t, withPayment(&pay))
	tutor := w.signUp("tutor")
	tutor.qualify("INSPECTOR", "NG")
	paid := w.course(tutor, obj{"price_minor": 1500000, "capacity": 1})
	c := tutor.ok("POST", "/courses", paid)
	tutor.stepUp()
	tutor.refused(409, "PAYEE_REQUIRED", "POST", "/courses/"+c["id"].(string)+"/publish", obj{"version": c["version"]})
	tutor.earner()
	tutor.stepUp()
	x := tutor.ok("POST", "/courses/"+c["id"].(string)+"/publish", obj{"version": c["version"]})
	path := "/directory/courses/" + x["id"].(string) + "/enrol"
	ann, bob := w.signUp("ann"), w.signUp("bob")
	a := ann.ok("POST", path, seatOn(x, "Ann"))
	if a["state"] != "PAYMENT_DUE" || pay.collected != 0 {
		t.Fatalf("enrolling charged somebody: %v", a)
	}
	bob.refused(409, "COURSE_FULL", "POST", path, seatOn(x, "Bob"))
	late := seatOn(x, "Bob")
	late["wait"] = true
	b := bob.ok("POST", path, late)
	mine := "/learning/enrolments/" + a["id"].(string)
	w.now += 25 * time.Hour // the held place runs out
	w.sweep()
	w.session(ann)
	w.session(bob)
	if n := w.scan(`SELECT count(*)::text FROM charges WHERE reminded_at IS NOT NULL`); n == "0" {
		t.Fatal("nobody was reminded of a charge that is due")
	}
	if s := ann.ok("GET", mine, nil)["state"]; s != "EXPIRED" {
		t.Fatalf("unpaid place: %v", s)
	}
	mine = "/learning/enrolments/" + b["id"].(string)
	b = bob.ok("GET", mine, nil)
	if b["state"] != "PAYMENT_DUE" {
		t.Fatalf("the place was not offered: %v", b)
	}
	bob.stepUp()
	first, second := bob.ok("POST", mine+"/pay", nil), bob.ok("POST", mine+"/pay", nil)
	if first["intent_id"] != second["intent_id"] || pay.collected != 1 {
		t.Fatalf("collected %d times", pay.collected)
	}
	if s := bob.ok("POST", mine+"/settle", nil)["state"]; s != "PAYMENT_DUE" {
		t.Fatalf("a place without money: %v", s)
	}
	pay.decides("VERIFIED_SUCCESS")
	b = bob.ok("POST", mine+"/settle", nil)
	charge := b["charge"].(map[string]any)
	if b["state"] != "ENROLLED" || charge["state"] != "PAID" || charge["net_minor"] != 1350000.0 {
		t.Fatalf("settled %v", b)
	}
	// Still before the refund limit.
	b = bob.ok("POST", mine+"/cancel", obj{"reason": "I am ill."})
	charge = b["charge"].(map[string]any)
	if b["state"] != "CANCELLED" || b["refund_due"] != true || charge["disputed_at"] == nil {
		t.Fatalf("cancelled %v", b)
	}
	w.session(tutor)
	tutor.stepUp()
	tutor.refused(409, "CHARGE_DISPUTED", "POST", "/payouts", obj{"charge_id": charge["id"], "amount_minor": 1000})
	refund := ids.New().String()
	pay.mu.Lock()
	pay.refunds = map[string]map[string]any{refund: {"refund_id": refund, "line_id": charge["line_id"], "amount_minor": 1500000, "currency": "NGN", "state": "CONFIRMED_REFUNDED"}}
	pay.mu.Unlock()
	want(t, w.admin(ids.New(), "POST", "/professionals/charges/"+charge["id"].(string)+"/refunds", obj{"refund_id": refund}), 200, "")
	if v := bob.ok("GET", mine, nil)["charge"].(map[string]any); v["refunded_minor"] != 1500000.0 {
		t.Fatalf("refund %v", v)
	}
}

// A portfolio shows real, finished work, in words the client permitted.
func TestPS29PortfolioNeedsRealWorkAndPermission(t *testing.T) {
	w := newWorld(t)
	p, u, m := w.solo("ada", "INSPECTOR", "BUILDING_INSPECTION")
	in := obj{"mandate_id": m, "title": "Inspection of a family house", "summary": "Structure and damp, with a repair list."}
	p.refused(404, "MANDATE_NOT_FOUND", "POST", "/learning/portfolio", in)
	p.ok("POST", "/mandates/"+m+"/end", obj{"outcome": "COMPLETED", "reason": "The work is finished."})
	other := w.signUp("other")
	other.refused(404, "MANDATE_NOT_FOUND", "POST", "/learning/portfolio", in)
	x := p.ok("POST", "/learning/portfolio", in)["id"].(string)
	p.refused(409, "CLIENT_PERMISSION_REQUIRED", "POST", "/learning/portfolio/"+x+"/publish", obj{"show": true})
	stranger := w.customer(platform.MarketplaceService)
	stranger.refused(404, "PORTFOLIO_ITEM_NOT_FOUND", "POST", "/portfolio-requests/"+x+"/answer", obj{"allow": true})
	u.ok("POST", "/portfolio-requests/"+x+"/answer", obj{"allow": true})
	want(t, w.public("GET", "/directory/profiles/"+p.id.String(), nil), 404, "PROFILE_NOT_FOUND")
	p.ok("POST", "/learning/portfolio/"+x+"/publish", obj{"show": true})
	r := w.public("GET", "/directory/profiles/"+p.id.String(), nil)
	want(t, r, 200, "")
	if e := r.Data()["experience"].([]any); len(e) != 1 {
		t.Fatalf("profile %v", r.Data())
	}
	u.ok("POST", "/portfolio-requests/"+x+"/answer", obj{"allow": false, "reason": "I sold the house."})
	want(t, w.public("GET", "/directory/profiles/"+p.id.String(), nil), 404, "PROFILE_NOT_FOUND")
}

// upload is a clean file of p; the media double accepts any id.
func (p *person) upload() string { return ids.New().String() }
