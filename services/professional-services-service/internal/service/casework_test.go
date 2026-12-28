package service

import (
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/accounts"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

type obj = map[string]any

func (p *person) kase(mandate, path, service string, data obj, more obj) string {
	p.w.T.Helper()
	m := obj{"title": "Case for " + service, "service": service, "data": data}
	for k, v := range more {
		m[k] = v
	}
	return p.ok("POST", "/mandates/"+mandate+"/cases/"+path, m)["id"].(string)
}

func (p *person) record(kase, path string, data obj, more obj) map[string]any {
	p.w.T.Helper()
	m := obj{"data": data}
	for k, v := range more {
		m[k] = v
	}
	return p.ok("POST", "/cases/"+kase+"/"+path, m)
}

func (p *person) move(e map[string]any, state string, more obj) map[string]any {
	p.w.T.Helper()
	m := obj{"version": e["version"], "state": state}
	for k, v := range more {
		m[k] = v
	}
	return p.ok("POST", "/cases/"+e["case_id"].(string)+"/records/"+e["id"].(string)+"/state", m)
}

func (p *person) result(kase string) (res, computed map[string]any, codes string) {
	p.w.T.Helper()
	res = p.ok("GET", "/cases/"+kase, nil)["result"].(map[string]any)
	for _, l := range []string{"missing", "adverse"} {
		for _, b := range res[l].([]any) {
			codes += " " + b.(map[string]any)["code"].(string)
		}
	}
	computed, _ = res["computed"].(map[string]any)
	return res, computed, codes + " "
}

func (p *person) lacks(kase string, codes ...string) {
	p.w.T.Helper()
	_, _, got := p.result(kase)
	for _, c := range codes {
		if !strings.Contains(got, " "+c+" ") {
			p.w.T.Fatalf("%s is not among%s", c, got)
		}
	}
}

func (p *person) clean(kase string) map[string]any {
	p.w.T.Helper()
	r, c, got := p.result(kase)
	if r["favourable"] != true {
		p.w.T.Fatalf("not clean:%s", got)
	}
	return c
}

func (p *person) signedOn(mandate, kase, kind, discipline string) map[string]any {
	p.w.T.Helper()
	return p.issue(mandate, kind, discipline, obj{"case_id": kase})
}

// solo is a verified professional with an active mandate of their service.
func (w *world) solo(name, profession, service string) (*person, *customer, string) {
	w.T.Helper()
	p := w.signUp(name)
	p.qualify(profession, "NG")
	u := w.customer(platform.MarketplaceService)
	return p, u, p.engage(u, p.offer(service, "NG"), service, "NG-LA", obj{"property_ref": ids.New()})
}

func (w *world) day(n int) string { return w.RT.Now().AddDate(0, 0, n).Format(time.DateOnly) }

func ev(list ...string) obj { return obj{"evidence_ids": list} }

// PS-J16.
func TestPS06ConveyancingClosingAndNotice(t *testing.T) {
	w := newWorld(t)
	p, _, m := w.solo("lawyer", "LAWYER", "CONVEYANCING")
	head := obj{"matter": "PURCHASE", "acts_for": "BUYER", "jurisdiction": "NG-LA", "price_minor": 5000000000, "deposit_minor": 500000000, "currency": "NGN"}
	bad := obj{"title": "Purchase", "service": "TITLE_SEARCH", "data": head}
	p.refused(422, "WRONG_DISCIPLINE", "POST", "/mandates/"+m+"/cases/legal", bad)
	head["jurisdiction"] = "GH"
	p.refused(422, "WRONG_JURISDICTION", "POST", "/mandates/"+m+"/cases/legal", obj{"title": "Purchase", "service": "CONVEYANCING", "data": head})
	head["jurisdiction"] = "NG-LA"
	k := p.kase(m, "legal", "CONVEYANCING", head, nil)
	p.lacks(k, "PARTIES", "CONCLUSION")
	id := p.file(m, "IDENTITY", nil)
	seller := obj{"role": "SELLER", "name": "Ada Seller", "capacity": "INDIVIDUAL", "identity_checked": true, "authority_verified": false, "authority_basis": "Registered owner"}
	s := p.record(k, "parties", seller, ev(id))
	p.record(k, "parties", obj{"role": "BUYER", "name": "Ben Buyer", "capacity": "INDIVIDUAL", "identity_checked": true, "authority_verified": true, "authority_basis": "Buys for himself"}, ev(id))
	p.lacks(k, "AUTHORITY")
	seller["authority_verified"] = true
	p.ok("PUT", "/cases/"+k+"/parties/"+s["id"].(string), obj{"version": s["version"], "data": seller, "evidence_ids": []string{id}})
	if h := items(p.ok("GET", "/cases/"+k+"/records/"+s["id"].(string)+"/history", nil)); len(h) != 2 {
		t.Fatalf("%d versions kept", len(h))
	}
	issue := p.record(k, "issues", obj{"title": "Penalty clause", "clause": "9.2", "risk": "Unlimited penalty for late completion.", "severity": "HIGH", "recommendation": "Cap the penalty."}, nil)
	consent := p.record(k, "conditions", obj{"stage": "PRE_COMPLETION", "kind": "CONSENT", "title": "Governor's consent", "responsible": "Seller", "mandatory": true}, obj{"due_on": w.day(2)})
	p.record(k, "conditions", obj{"stage": "POST_COMPLETION", "kind": "REGISTRATION", "title": "Register the deed", "responsible": "Buyer", "mandatory": true}, nil)
	p.refused(422, "EVIDENCE_REQUIRED", "POST", "/cases/"+k+"/notices", obj{"data": obj{"kind": "COMPLETION", "recipient": "Ada Seller", "method": "COURIER", "served_on": w.day(0)}})
	p.record(k, "notices", obj{"kind": "COMPLETION", "recipient": "Ada Seller", "method": "COURIER", "served_on": w.day(0)}, ev(id))
	p.record(k, "reviews", obj{"document": "Deed of assignment", "document_version": 1, "purpose": "REVIEWED", "outcome": "CHANGES_NEEDED", "notes": "Fix the parties."}, ev(id))
	p.lacks(k, "ISSUE_OPEN", "CONDITION_OPEN", "DOCUMENT_NOT_ACCEPTABLE")
	conclude := obj{"version": 1, "recommendation": "PROCEED", "risk": "LOW", "rationale": "Everything is in order."}
	p.refused(409, "CONCLUSION_CONTRADICTED", "POST", "/cases/"+k+"/conclusion", conclude)
	w.sweep()
	if n := w.scan(`SELECT count(*)::text FROM notices WHERE kind='DEADLINE'`); n != "1" {
		t.Fatalf("%s deadline reminders", n)
	}
	p.refused(422, "EVIDENCE_REQUIRED", "POST", "/cases/"+k+"/records/"+consent["id"].(string)+"/state", obj{"version": 2, "state": "DONE"})
	consent["version"] = 2
	p.move(consent, "DONE", ev(id))
	p.move(issue, "DONE", obj{"resolution": "Capped at 5%."})
	p.record(k, "reviews", obj{"document": "Deed of assignment", "document_version": 2, "purpose": "REVIEWED", "outcome": "ACCEPTABLE", "notes": "Good now."}, ev(id))
	p.ok("POST", "/cases/"+k+"/conclusion", conclude)
	if c := p.clean(k); c["balance_minor"] != 4500000000.0 {
		t.Fatalf("closing statement %v", c)
	}
	r := p.signedOn(m, k, "LEGAL_OPINION", "CONVEYANCING")
	if r["outcome"] != "READY_TO_COMPLETE" || r["blocking"] != false || !strings.Contains(r["content"].(string), "Capped at 5%") {
		t.Fatalf("opinion %v %v", r["outcome"], r["blocking"])
	}
	want(t, w.Service(platform.IndividualOwnerService, ids.Nil, "POST", "/cases/"+k+"/conclusion", "x-0000001", conclude), 404, "ROUTE_NOT_FOUND") // only the professional signs
}

// PS-J17.
func TestPS07TitleChainEncumbranceAndExpiry(t *testing.T) {
	w := newWorld(t)
	p, _, m := w.solo("searcher", "LAWYER", "TITLE_SEARCH")
	k := p.kase(m, "title", "TITLE_SEARCH", obj{"parcel_ref": "LA/12/345", "registry": "Lagos Lands Registry", "search_valid_days": 30, "current_owner": "Ada Seller"}, nil)
	p.lacks(k, "SEARCH", "TITLE_CHAIN")
	doc := p.file(m, "TITLE", nil)
	search := obj{"parcel_ref": "LA/99/999", "authority": "Lagos Lands Registry", "subject": "TITLE", "official_reference": "S-1", "searched_on": w.day(-1), "result": "NOTHING_ADVERSE", "provenance": "OFFICIAL_DOCUMENT"}
	p.refused(422, "WRONG_PARCEL", "POST", "/cases/"+k+"/searches", obj{"data": search})
	search["parcel_ref"], search["result"] = "LA/12/345", "UNAVAILABLE"
	p.record(k, "searches", search, nil)
	link := func(from, to, on string, registered bool) {
		p.record(k, "chain", obj{"from": from, "to": to, "instrument": "DEED", "reference": "D-1", "dated_on": on, "registered": registered, "verified": true}, ev(doc))
	}
	link("Lagos State", "Old Owner", "1990-01-01", true)
	link("Someone Else", "Ada Seller", "2010-01-01", true)
	p.lacks(k, "SEARCH_UNKNOWN", "CHAIN_BROKEN")
	link("Old Owner", "Someone Else", "2000-01-01", true) // recorded late, ordered by date
	i := p.record(k, "interests", obj{"kind": "MORTGAGE", "holder": "Big Bank", "severity": "HIGH", "amount_minor": 1000, "currency": "NGN", "detail": "Registered mortgage."}, nil)
	search["result"] = "NOTHING_ADVERSE"
	p.record(k, "searches", search, nil) // no official document attached
	p.lacks(k, "SEARCH_NOT_OFFICIAL", "INTEREST_OPEN")
	p.record(k, "searches", search, ev(doc))
	r := p.signedOn(m, k, "TITLE_REPORT", "TITLE_SEARCH") // a negative finding is still a report
	if r["outcome"] != "NOT_CLEAR" || r["blocking"] != true {
		t.Fatalf("a mortgaged title is %v", r["outcome"])
	}
	p.refused(422, "EVIDENCE_REQUIRED", "POST", "/cases/"+k+"/records/"+i["id"].(string)+"/state", obj{"version": 1, "state": "DONE"})
	p.move(i, "DONE", ev(p.file(m, "TITLE", nil)))
	p.clean(k)
	w.now += 40 * 24 * time.Hour
	w.session(p)
	p.lacks(k, "SEARCH_EXPIRED")
	other := p.kase(m, "title", "TITLE_SEARCH", obj{"parcel_ref": "LA/12/345", "registry": "Lagos Lands Registry", "search_valid_days": 30, "current_owner": "Ada Seller"}, obj{"previous_id": k})
	p.lacks(other, "SEARCH") // a refresh starts with new searches; the old findings stay
	stranger := w.signUp("stranger")
	stranger.refused(404, "CASE_NOT_FOUND", "GET", "/cases/"+k, nil)
}

// PS-J18.
func TestPS08ParcelSurveyBoundaryAndEvidence(t *testing.T) {
	w := newWorld(t)
	p, _, m := w.solo("surveyor", "SURVEYOR", "LAND_SURVEY")
	head := obj{"parcel_ref": "LA/7", "crs": "EPSG:4326", "document_area": "0.06", "area_unit": "HECTARE", "tolerance_bps": 50}
	p.refused(422, "UNSUPPORTED_CRS", "POST", "/mandates/"+m+"/cases/survey", obj{"title": "Boundary survey", "service": "LAND_SURVEY", "data": head})
	head["crs"] = "EPSG:32631"
	k := p.kase(m, "survey", "LAND_SURVEY", head, nil)
	ring := func(xy ...string) []obj {
		var out []obj
		for i := 0; i < len(xy); i += 2 {
			out = append(out, obj{"x": xy[i], "y": xy[i+1]})
		}
		return out
	}
	geo := obj{"parcel_ref": "LA/7", "instrument": "RTK_GNSS", "accuracy_mm": 15, "measured_on": w.day(0), "source": "FIELD", "points": ring("540000", "720000", "540020", "720030", "540020", "720000", "540000", "720030")}
	p.refused(422, "INVALID_GEOMETRY", "POST", "/cases/"+k+"/geometry", obj{"data": geo}) // a bow tie
	geo["points"] = ring("540000", "720000", "540020", "720000")
	p.refused(422, "INVALID_GEOMETRY", "POST", "/cases/"+k+"/geometry", obj{"data": geo})
	geo["points"], geo["parcel_ref"] = ring("540000", "720000", "540020", "720000", "540020", "720030.5", "540000", "720030.5", "540000", "720000"), "LA/8"
	p.refused(422, "WRONG_PARCEL", "POST", "/cases/"+k+"/geometry", obj{"data": geo})
	geo["parcel_ref"] = "LA/7"
	book, ref := p.file(m, "SURVEY", nil), ids.New()
	sync := obj{"data": geo, "evidence_ids": []string{book}, "client_ref": ref}
	a, b := p.ok("POST", "/cases/"+k+"/geometry", sync), p.ok("POST", "/cases/"+k+"/geometry", sync) // an offline draft sent twice
	if a["id"] != b["id"] {
		t.Fatal("an offline draft was stored twice")
	}
	geo["accuracy_mm"] = 20
	p.refused(409, "SYNC_CONFLICT", "POST", "/cases/"+k+"/geometry", sync)
	_, c, _ := p.result(k)
	if c["area_sqm"] != "610.000" || c["difference_sqm"] != "10.000" || c["document_area_sqm"] != "600.000" {
		t.Fatalf("area %v", c)
	}
	p.lacks(k, "BOUNDARY_DISCREPANCY") // 1.67% against 0.5%
	head["document_area"] = "610"
	head["area_unit"] = "SQM"
	p.ok("PUT", "/cases/"+k+"/survey", obj{"version": 1, "data": head})
	f := p.record(k, "features", obj{"kind": "ENCROACHMENT", "severity": "MEDIUM", "detail": "The neighbour's wall is 40 cm inside.", "neighbour": "Plot 8", "points": ring("540020", "720000", "540019.6", "720000", "540019.6", "720030")}, nil)
	p.lacks(k, "ENCROACHMENT")
	p.move(f, "WAIVED", obj{"resolution": "The client accepts the wall."})
	p.clean(k)
	if r := p.signedOn(m, k, "SURVEY_REPORT", "LAND_SURVEY"); r["outcome"] != "BOUNDARY_CONFIRMED" {
		t.Fatalf("survey %v", r["outcome"])
	}
}

// PS-J19.
func TestPS09ValuationTraceabilityAndValidity(t *testing.T) {
	w := newWorld(t)
	p, _, m := w.solo("valuer", "VALUER", "VALUATION")
	head := obj{"purpose": "LENDING", "basis": "MARKET_VALUE", "valuation_date": w.day(0), "currency": "NGN", "property_type": "Detached house", "area_sqm": "200", "occupancy": "VACANT", "interest": "Freehold", "inspected": true, "round_to_minor": 100000, "valid_days": 90, "independent": false, "disclosure": "None known.", "method_version": "2026.1"}
	k := p.kase(m, "valuation", "VALUATION", head, nil)
	p.lacks(k, "NOT_INDEPENDENT", "METHOD_REQUIRED")
	head["independent"], head["fee_depends_on_value"] = true, true
	p.ok("PUT", "/cases/"+k+"/valuation", obj{"version": 1, "data": head})
	p.lacks(k, "NOT_INDEPENDENT") // paid by the result
	head["fee_depends_on_value"] = false
	p.ok("PUT", "/cases/"+k+"/valuation", obj{"version": p.ok("GET", "/cases/"+k, nil)["version"], "data": head})
	proof := p.file(m, "AGREEMENT", nil)
	comp := func(price, weight int, area string, bps int) obj {
		return obj{"description": "House nearby", "kind": "SALE", "deal_on": w.day(-30), "price_minor": price, "currency": "NGN", "area_sqm": area, "source": "Registered deed", "permission_to_use": true, "verified": true, "weight": weight, "adjustments": []obj{{"reason": "Better condition", "bps": bps}}}
	}
	usd := comp(1, 1, "1", 0)
	usd["currency"] = "USD"
	p.refused(422, "CURRENCY_MISMATCH", "POST", "/cases/"+k+"/comparables", obj{"data": usd})
	p.record(k, "comparables", comp(100000000, 1, "100", 0), ev(proof))    // 1,000,000 each m²
	p.record(k, "comparables", comp(200000000, 2, "160", -400), ev(proof)) // 1,200,000
	method := func(name string, weight int, more obj) obj {
		out := obj{"method": name, "weight": weight, "rationale": "Suits this property and market.", "inputs_have_evidence": true}
		for k, v := range more {
			out[k] = v
		}
		return out
	}
	p.record(k, "methods", method("COMPARISON", 3, nil), nil)
	p.lacks(k, "COMPARABLES")                                           // two are not enough
	p.record(k, "comparables", comp(90000000, 1, "100", 0), nil)        // no proof: does not count
	p.record(k, "comparables", comp(110000000, 1, "100", 0), ev(proof)) // 1,100,000
	// Income: 30m × 95% − 3.5m = 25m at 10% = 250m.
	p.refused(422, "INPUT_REQUIRED", "POST", "/cases/"+k+"/methods", obj{"data": method("INCOME", 1, obj{"gross_income_minor": 100})})
	p.record(k, "methods", method("INCOME", 1, obj{"gross_income_minor": 30000000, "void_bps": 500, "outgoings_minor": 3500000, "yield_bps": 1000}), ev(proof))
	c := p.clean(k)
	// Comparison: (1.0+2×1.2+1.1)/4 = 1.125m × 200 = 225m. Weighted 3:1 = 231.25m, to 100,000 = 231.3m.
	if c["value_minor"] != 231300000.0 || c["comparables"] != 3.0 {
		t.Fatalf("value %v", c)
	}
	if v := c["methods"].([]any)[0].(map[string]any)["value_minor"]; v != "225000000.00" {
		t.Fatalf("comparison %v", v)
	}
	// A valuer may depart from the calculation, with a reason, and both stay visible.
	depart := func(minor int, reason string) obj {
		data := obj{"override_minor": minor, "override_reason": reason}
		for k, v := range head {
			data[k] = v
		}
		return obj{"version": p.ok("GET", "/cases/"+k, nil)["version"], "data": data}
	}
	p.refused(422, "", "PUT", "/cases/"+k+"/valuation", depart(225000000, ""))
	p.ok("PUT", "/cases/"+k+"/valuation", depart(225000000, "The road closes next year and buyers know it."))
	if c = p.clean(k); c["value_minor"] != 225000000.0 || c["calculated_minor"] != 231300000.0 || c["override_reason"] == nil {
		t.Fatalf("override %v", c)
	}
	p.ok("PUT", "/cases/"+k+"/valuation", depart(0, ""))
	r := p.signedOn(m, k, "VALUATION_REPORT", "VALUATION")
	if r["outcome"] != "NGN 231300000" {
		t.Fatalf("report %v", r["outcome"])
	}
	w.now += 91 * 24 * time.Hour
	w.session(p)
	p.lacks(k, "VALUATION_EXPIRED")
	id := p.ok("POST", "/mandates/"+m+"/reports", obj{"kind": "VALUATION_REPORT", "title": "Again", "language": "en", "body": reportBody(nil), "case_id": k})["id"].(string)
	p.refused(409, "CASE_NOT_READY", "POST", "/reports/"+id+"/submit", nil)
}

// PS-J20 and part of PS-J22.
func TestPS10InspectionDefectAndDanger(t *testing.T) {
	w := newWorld(t)
	lead, mate, u, m := w.firmMandate("BUILDING_INSPECTION", "INSPECTOR")
	tpl := ""
	for _, x := range items(lead.ok("GET", "/case-templates?kind=INSPECTION&page_size=50", nil)) {
		if x.(map[string]any)["code"] == "PRE_PURCHASE" {
			tpl = x.(map[string]any)["id"].(string)
		}
	}
	k := lead.kase(m, "inspection", "BUILDING_INSPECTION", obj{"type": "PRE_PURCHASE", "inspected_on": w.day(0)}, obj{"template_id": tpl})
	lead.lacks(k, "CHECK_MISSING")
	lead.refused(422, "UNKNOWN_ITEM", "POST", "/cases/"+k+"/checks", obj{"data": obj{"code": "SWIMMING", "result": "PASS"}})
	for _, code := range []string{"STRUCTURE", "ROOF", "WALLS", "FLOORS", "OPENINGS", "PLUMBING", "ELECTRICAL", "WATER", "FIRE"} {
		lead.record(k, "checks", obj{"code": code, "result": "PASS"}, nil)
	}
	lead.record(k, "readings", obj{"meter": "Electricity", "value": "10234.5", "unit": "kWh", "read_on": w.day(0)}, nil)
	lead.clean(k)
	bad := obj{"title": "Live wire", "location": "Kitchen", "detail": "Bare live wire beside the sink.", "severity": "HIGH", "priority": "URGENT", "responsible": "OWNER", "immediate_danger": true, "advice": "Switch off the main breaker. Keep out."}
	lead.refused(422, "INVALID_SEVERITY", "POST", "/cases/"+k+"/defects", obj{"data": bad})
	bad["severity"] = "CRITICAL"
	d := lead.record(k, "defects", bad, nil)
	did := d["id"].(string)
	if n := w.scan(`SELECT count(*)::text FROM notices WHERE kind='SAFETY' AND urgent`); n != "2" {
		t.Fatalf("%s urgent warnings", n) // the client and the lead, at once
	}
	lead.ok("PUT", "/cases/"+k+"/defects/"+did, obj{"version": 1, "data": bad})
	if n := w.scan(`SELECT count(*)::text FROM escalations`); n != "1" {
		t.Fatalf("%s escalations for one danger", n)
	}
	lead.lacks(k, "DEFECT_OPEN")
	lead.refused(403, "NOT_WAIVABLE", "POST", "/cases/"+k+"/records/"+did+"/state", obj{"version": 2, "state": "WAIVED", "resolution": "Not our problem"})
	w.now += 2 * time.Hour
	w.sweep()
	space := w.scan(`SELECT workspace_id::text FROM mandates WHERE id=$1`, m)
	w.session(lead)
	w.session(mate)
	lead.use(space)
	mate.use(space)
	x := items(u.ok("GET", "/mandates/"+m+"/escalations", nil))[0].(map[string]any)
	if x["reminders"] != 1.0 {
		t.Fatalf("%v reminders", x["reminders"])
	}
	w.customer(platform.MarketplaceService).refused(404, "ESCALATION_NOT_FOUND", "POST", "/escalations/"+x["id"].(string)+"/acknowledge", obj{})
	u.ok("POST", "/escalations/"+x["id"].(string)+"/acknowledge", obj{})
	lead.record(k, "referrals", obj{"entry_id": did, "to": "VENDOR_ARTISAN", "scope": "Repair by a licensed electrician"}, nil)
	step := func(p *person, version int, state, file string) (int, string) {
		r := p.do("POST", "/cases/"+k+"/records/"+did+"/state", obj{"version": version, "state": state, "resolution": "See the photos", "evidence_ids": []string{file}})
		e, _ := r.Body["error"].(map[string]any)
		code, _ := e["code"].(string)
		return r.Status, code
	}
	f1, f2 := lead.file(m, "PHOTO", nil), lead.file(m, "PHOTO", nil)
	if s, c := step(lead, 2, "DONE", f1); s != 409 || c != "REPAIR_REQUIRED" {
		t.Fatal(s, c)
	}
	lead.refused(409, "DANGER_OPEN", "POST", "/escalations/"+x["id"].(string)+"/resolve", obj{"resolution": "Repaired and tested", "evidence_ids": []string{f1}})
	lead.refused(409, "DANGER_OPEN", "POST", "/cases/"+k+"/close", nil)
	if s, c := step(lead, 2, "REPAIRED", f1); s != 200 {
		t.Fatal(s, c)
	}
	if s, c := step(lead, 3, "DONE", f2); s != 403 || c != "INDEPENDENT_REINSPECTION" {
		t.Fatal(s, c)
	}
	mate.clearFor(w, u, m)
	mate.refused(404, "CASE_NOT_FOUND", "GET", "/cases/"+k, nil)
	lead.ok("POST", "/mandates/"+m+"/members", obj{"account_id": mate.id, "role": "REVIEWER", "discipline": "BUILDING_INSPECTION"})
	if s, c := step(mate, 3, "DONE", f1); s != 422 || c != "REINSPECTION_REQUIRED" {
		t.Fatal(s, c)
	}
	if s, c := step(mate, 3, "DONE", f2); s != 200 {
		t.Fatal(s, c)
	}
	mate.ok("POST", "/escalations/"+x["id"].(string)+"/resolve", obj{"resolution": "Repaired and tested", "evidence_ids": []string{f2}})
	lead.clean(k)
	lead.ok("POST", "/cases/"+k+"/close", nil)
	lead.refused(409, "CASE_CLOSED", "POST", "/cases/"+k+"/readings", obj{"data": obj{"meter": "Water", "value": "1", "unit": "m3", "read_on": w.day(0)}})
}

// PS-J22.
func TestPS13SpecialistAssessmentAndEscalation(t *testing.T) {
	w := newWorld(t)
	p, _, m := w.solo("assessor", "ENVIRONMENTAL_ASSESSOR", "ENVIRONMENTAL_ASSESSMENT")
	p.refused(422, "WRONG_DISCIPLINE", "POST", "/mandates/"+m+"/cases/assessment", obj{"title": "Fire", "service": "TITLE_SEARCH", "data": obj{"type": "FIRE", "method": "Walk-through", "valid_days": 10}})
	tpl := p.ok("POST", "/case-templates", obj{"kind": "ASSESSMENT", "code": "FLOOD_LOCAL", "title": "Local flood check", "method": "State drainage guideline", "content": obj{"thresholds": []obj{{"parameter": "FLOOR_ABOVE_FLOOD", "unit": "m", "min": "0.3", "source": "State drainage guideline 2024, table 2"}, {"parameter": "LEAD_IN_SOIL", "unit": "mg/kg", "max": "200", "source": "State soil guideline 2023, table 1"}}}})
	k := p.kase(m, "assessment", "ENVIRONMENTAL_ASSESSMENT", obj{"type": "FLOOD", "method": "State drainage guideline", "site_visited": true, "valid_days": 365}, obj{"template_id": tpl["id"]})
	p.lacks(k, "MEASUREMENT_MISSING")
	log := p.file(m, "OTHER", nil)
	x := obj{"parameter": "FLOOR_ABOVE_FLOOD", "value": "0.25", "unit": "cm", "location": "Front door", "instrument": "Level", "taken_on": w.day(0)}
	p.refused(422, "UNIT_MISMATCH", "POST", "/cases/"+k+"/measurements", obj{"data": x, "evidence_ids": []string{log}})
	x["unit"], x["calibrated_until"] = "m", w.day(-5)
	p.refused(422, "NOT_CALIBRATED", "POST", "/cases/"+k+"/measurements", obj{"data": x, "evidence_ids": []string{log}})
	x["calibrated_until"] = w.day(50)
	p.record(k, "measurements", x, ev(log))
	p.record(k, "measurements", obj{"parameter": "LEAD_IN_SOIL", "value": "199.99", "unit": "mg/kg", "location": "Garden", "instrument": "Laboratory", "taken_on": w.day(0)}, ev(log))
	p.lacks(k, "OUTSIDE_LIMIT")
	r := p.signedOn(m, k, "ASSESSMENT_REPORT", "ENVIRONMENTAL_ASSESSMENT")
	if r["outcome"] != "ACTION_NEEDED" || !strings.Contains(r["content"].(string), "State drainage guideline 2024") {
		t.Fatalf("assessment %v", r["outcome"])
	}
	next := p.ok("POST", "/case-templates", obj{"kind": "ASSESSMENT", "code": "FLOOD_LOCAL", "title": "Local flood check", "method": "State drainage guideline", "content": obj{"thresholds": []obj{{"parameter": "FLOOR_ABOVE_FLOOD", "unit": "m", "min": "0.2", "source": "State drainage guideline 2026, table 2"}}}})
	if next["revision"] != 2.0 {
		t.Fatalf("revision %v", next["revision"])
	}
	p.lacks(k, "OUTSIDE_LIMIT") // an open case keeps the method it started with
}

// PS-J21.
func TestPS11BOQCostPlanAndVariation(t *testing.T) {
	w := newWorld(t)
	p, u, m := w.solo("qs", "QUANTITY_SURVEYOR", "QUANTITY_SURVEYING")
	k := p.kase(m, "cost", "QUANTITY_SURVEYING", obj{"stage": "CONTRACT", "currency": "NGN", "ceiling_minor": 600000, "contingency_bps": 500, "tax_bps": 750, "rate_source": "Supplier quotes", "rates_on": w.day(-1)}, nil)
	line := func(kind, qty string, rate, waste, periods, deposit int) obj {
		return obj{"section": "A", "type": kind, "description": kind + " for the roof", "quantity": qty, "unit": "no", "rate_minor": rate, "waste_bps": waste, "hire_periods": periods, "refundable_deposit_minor": deposit}
	}
	p.refused(422, "INVALID_DEPOSIT", "POST", "/cases/"+k+"/lines", obj{"data": line("MATERIAL", "1", 1, 0, 0, 5)})
	a := p.record(k, "lines", line("MATERIAL", "33.333", 3000, 1000, 0, 0), nil)    // 109,998.9 → 109,999
	b := p.record(k, "lines", line("LABOUR", "10", 20000, 0, 0, 0), nil)            // 200,000
	h := p.record(k, "lines", line("EQUIPMENT_HIRE", "2", 25000, 0, 3, 40000), nil) // 150,000 and a deposit
	_, c, _ := p.result(k)
	// 459,999 + 5% = 23,000 + 7.5% = 34,500 → 517,499.
	if c["lines_minor"] != 459999.0 || c["contingency_minor"] != 23000.0 || c["tax_minor"] != 34500.0 || c["baseline_minor"] != 517499.0 || c["refundable_deposits_minor"] != 40000.0 {
		t.Fatalf("totals %v", c)
	}
	doc := p.file(m, "OTHER", nil)
	rate := func(e map[string]any, r int) obj { return obj{"line_id": e["id"], "rate_minor": r} }
	p.record(k, "tenders", obj{"bidder": "Cheap but partial", "program_days": 60, "rates": []obj{rate(a, 2500), rate(b, 19000)}, "exclusions": []string{"Equipment"}}, ev(doc))
	p.record(k, "tenders", obj{"bidder": "Complete", "program_days": 50, "rates": []obj{rate(a, 2600), rate(b, 18000), rate(h, 20000)}}, ev(doc))
	_, c, _ = p.result(k)
	best := c["tenders"].([]any)[0].(map[string]any)
	if best["bidder"] != "Complete" || c["tenders"].([]any)[1].(map[string]any)["unpriced_lines"] != 1.0 {
		t.Fatalf("comparison %v", c["tenders"])
	}
	ask := p.ok("POST", "/cases/"+k+"/cost/submit", nil)
	b2 := line("LABOUR", "11", 20000, 0, 0, 0)
	p.ok("PUT", "/cases/"+k+"/lines/"+b["id"].(string), obj{"version": 1, "data": b2})
	u.refused(409, "TERMS_CHANGED", "POST", "/approvals/"+ask["id"].(string)+"/decide", obj{"digest": ask["digest"], "approve": true})
	ask = p.ok("POST", "/cases/"+k+"/cost/submit", nil)
	w.customer(platform.MarketplaceService).refused(404, "APPROVAL_NOT_FOUND", "POST", "/approvals/"+ask["id"].(string)+"/decide", obj{"digest": ask["digest"], "approve": true})
	u.ok("POST", "/approvals/"+ask["id"].(string)+"/decide", obj{"digest": ask["digest"], "approve": true})
	p.refused(409, "BASELINE_APPROVED", "PUT", "/cases/"+k+"/lines/"+b["id"].(string), obj{"version": 2, "data": b2})
	p.refused(409, "BASELINE_APPROVED", "POST", "/cases/"+k+"/records/"+a["id"].(string)+"/state", obj{"version": 1, "state": "REMOVED", "resolution": "Not needed"})
	// 517,499 + 22,500 for one more labour unit = 539,999.
	p.refused(409, "OVER_CEILING", "POST", "/cases/"+k+"/variations", obj{"data": obj{"title": "More roof", "reason": "A larger roof", "amount_minor": 60002}})
	v := p.record(k, "variations", obj{"title": "Better tiles", "reason": "The client chose other tiles", "amount_minor": 50000, "delay_days": 4}, nil)
	p.lacks(k, "VARIATION_OPEN")
	p.refused(403, "CLIENT_DECIDES", "POST", "/cases/"+k+"/records/"+v["id"].(string)+"/state", obj{"version": 1, "state": "DONE"})
	open := ""
	var digest any
	for _, x := range items(u.ok("GET", "/mandates/"+m+"/approvals", nil)) {
		if x.(map[string]any)["state"] == "PENDING" {
			open, digest = x.(map[string]any)["id"].(string), x.(map[string]any)["digest"]
		}
	}
	u.ok("POST", "/approvals/"+open+"/decide", obj{"digest": digest, "approve": true})
	u.refused(409, "", "POST", "/approvals/"+open+"/decide", obj{"digest": digest, "approve": false})
	paid := obj{"kind": "PAID", "amount_minor": 300000, "on_date": w.day(0), "source": "SITE_MEASUREMENT", "reference": "PAY-1"}
	p.refused(422, "WRONG_SOURCE", "POST", "/cases/"+k+"/actuals", obj{"data": paid, "evidence_ids": []string{doc}})
	paid["source"] = "PAYMENT"
	p.record(k, "actuals", paid, ev(doc))
	p.refused(409, "DUPLICATE", "POST", "/cases/"+k+"/actuals", obj{"data": paid, "evidence_ids": []string{doc}})
	p.record(k, "actuals", obj{"kind": "CERTIFIED", "amount_minor": 400000, "on_date": w.day(0), "source": "SITE_MEASUREMENT", "reference": "CERT-1"}, ev(doc))
	p.record(k, "actuals", obj{"kind": "REFUNDED", "amount_minor": 10000, "on_date": w.day(0), "source": "PAYMENT", "reference": "REF-1"}, ev(doc))
	c = p.clean(k)
	if c["revised_minor"] != 589999.0 || c["cost_to_complete_minor"] != 189999.0 || c["net_paid_minor"] != 290000.0 || c["balance_due_minor"] != 110000.0 || c["delay_days"] != 4.0 {
		t.Fatalf("account %v", c)
	}
	p.signedOn(m, k, "COST_CERTIFICATE", "QUANTITY_SURVEYING")
}

// PS-J34 (service part).
func TestPS12ProgressCertificationAndHandover(t *testing.T) {
	w := newWorld(t)
	p, _, m := w.solo("monitor", "DEVELOPMENT_MONITOR", "DEVELOPMENT_MONITORING")
	k := p.kase(m, "monitoring", "DEVELOPMENT_MONITORING", obj{"currency": "NGN", "budget_minor": 1000000, "starts_on": w.day(-40), "ends_on": w.day(60), "stage_ref": ids.New(), "stage_version": 3}, nil)
	doc := p.file(m, "PHOTO", nil)
	s := p.record(k, "stages", obj{"name": "Foundation", "starts_on": w.day(-40), "ends_on": w.day(-1), "budget_minor": 400000}, ev(doc))
	p.record(k, "stages", obj{"name": "Roof", "starts_on": w.day(10), "ends_on": w.day(60), "budget_minor": 600000}, ev(doc))
	p.lacks(k, "NOT_OBSERVED")
	seen := obj{"stage_id": s["id"], "observed_on": w.day(0), "complete_bps": 7500, "spent_minor": 400000, "spent_source": "Payment statement", "quality": "REWORK"}
	p.refused(422, "EVIDENCE_REQUIRED", "POST", "/cases/"+k+"/observations", obj{"data": seen})
	p.record(k, "observations", seen, ev(doc))
	p.lacks(k, "QUALITY", "STAGE_LATE")
	release := obj{"stage_id": s["id"], "requested_minor": 400000, "recommended_minor": 300000, "reason": "Work seen on site"}
	p.refused(409, "NOT_EARNED", "POST", "/cases/"+k+"/releases", obj{"data": release})
	seen["quality"] = "ACCEPTABLE"
	p.record(k, "observations", seen, ev(doc))
	p.record(k, "releases", release, nil)
	_, c, _ := p.result(k)
	if c["earned_minor"] != 300000.0 || c["schedule_variance_minor"] != -100000.0 || c["cost_index_bps"] != 7500.0 || c["forecast_minor"] != 1333333.0 {
		t.Fatalf("earned value %v", c)
	}
	if r := p.signedOn(m, k, "STAGE_CERTIFICATE", "DEVELOPMENT_MONITORING"); r["blocking"] != true {
		t.Fatal("a late stage was certified as complete")
	}
	seen["complete_bps"] = 10000
	p.record(k, "observations", seen, ev(doc))
	p.clean(k)
}

// PS-J27.
func TestPS22DesignEngineeringRevisionControl(t *testing.T) {
	w := newWorld(t)
	lead, mate := w.signUp("architect"), w.signUp("engineer")
	lead.qualify("ARCHITECT", "NG")
	mate.qualify("STRUCTURAL_ENGINEER", "NG")
	_, space := lead.firm("Design House Ltd")
	lead.join(mate, space, "PRACTITIONER")
	u := w.customer(platform.IndividualOwnerService)
	m := lead.engage(u, lead.offer("ARCHITECTURAL_DESIGN", "NG"), "ARCHITECTURAL_DESIGN", "NG-LA", obj{"property_ref": ids.New()})
	mate.clearFor(w, u, m)
	lead.ok("POST", "/mandates/"+m+"/members", obj{"account_id": mate.id, "role": "REVIEWER", "discipline": "STRUCTURAL_ENGINEERING"})
	k := lead.kase(m, "design", "ARCHITECTURAL_DESIGN", obj{"brief": "A three-bedroom family house.", "deliverables": []string{"Plans"}}, nil)
	pdf := lead.file(m, "DRAWING", nil)
	dwg := func(rev, note string) obj {
		return obj{"number": "S-101", "revision": rev, "title": "Roof beam", "discipline": "STRUCTURE", "kind": "DRAWING", "format": "PDF", "release": "ISSUED_FOR_CONSTRUCTION", "change_note": note}
	}
	model := dwg("A", "")
	model["format"] = "IFC"
	lead.refused(422, "DRAWING_FILE_MISSING", "POST", "/cases/"+k+"/drawings", obj{"data": model, "evidence_ids": []string{pdf}})
	d1 := lead.record(k, "drawings", dwg("A", ""), ev(pdf))
	lead.refused(409, "REVISION_EXISTS", "POST", "/cases/"+k+"/drawings", obj{"data": dwg("A", ""), "evidence_ids": []string{pdf}})
	rec := "/cases/" + k + "/records/"
	ok := obj{"version": 1, "notes": "Checked against the brief"}
	lead.refused(403, "SECOND_READER_REQUIRED", "POST", rec+d1["id"].(string)+"/approve", ok)
	clash := mate.record(k, "markups", obj{"drawing_id": d1["id"], "kind": "CLASH", "sheet": "1", "x": "120.5", "y": "80", "text": "The duct passes through the beam", "severity": "HIGH"}, nil)
	mate.refused(409, "REVIEW_OPEN", "POST", rec+d1["id"].(string)+"/approve", ok)
	lead.move(clash, "DONE", obj{"resolution": "Moved the duct"})
	mate.ok("POST", rec+d1["id"].(string)+"/approve", ok)
	lead.refused(409, "RECORD_CLOSED", "PUT", "/cases/"+k+"/drawings/"+d1["id"].(string), obj{"version": 2, "data": dwg("A", "x"), "evidence_ids": []string{pdf}})
	lead.lacks(k, "CALCULATION_REQUIRED")
	calc := obj{"reference": "C-1", "element": "Roof beam", "method": "Limit state", "method_version": "2004", "assumptions": []string{"Dead load 2 kN/m"}, "demand": "120", "capacity": "100", "unit": "kNm", "drawing_id": d1["id"]}
	e := mate.record(k, "calculations", calc, ev(pdf))
	lead.refused(409, "CAPACITY_EXCEEDED", "POST", rec+e["id"].(string)+"/approve", ok)
	calc["capacity"] = "160"
	e = mate.ok("PUT", "/cases/"+k+"/calculations/"+e["id"].(string), obj{"version": 1, "data": calc, "evidence_ids": []string{pdf}})
	lead.ok("POST", rec+e["id"].(string)+"/approve", obj{"version": 2, "notes": "Repeated by hand"})
	if c := lead.clean(k); c["calculations"].([]any)[0].(map[string]any)["utilisation"] != "0.750" {
		t.Fatalf("calculation %v", c["calculations"])
	}
	a := lead.ok("POST", rec+d1["id"].(string)+"/submit", nil)
	u.ok("POST", "/approvals/"+a["id"].(string)+"/decide", obj{"digest": a["digest"], "approve": true})

	// A quantity surveyor of the same client prices the approved revision.
	qs := w.signUp("qs")
	qs.qualify("QUANTITY_SURVEYOR", "NG")
	property := w.scan(`SELECT property_ref::text FROM mandates WHERE id=$1`, m)
	cm := qs.engage(u, qs.offer("QUANTITY_SURVEYING", "NG"), "QUANTITY_SURVEYING", "NG-LA", obj{"property_ref": property})
	ck := qs.kase(cm, "cost", "QUANTITY_SURVEYING", obj{"stage": "CONTRACT", "currency": "NGN", "rate_source": "Quotes", "rates_on": w.day(0)}, nil)
	line := obj{"section": "A", "type": "MATERIAL", "description": "Beam steel", "quantity": "1", "unit": "t", "rate_minor": 1000, "drawing_id": d1["id"]}
	qs.record(ck, "lines", line, nil)
	bq := qs.ok("POST", "/cases/"+ck+"/cost/submit", nil)
	u.ok("POST", "/approvals/"+bq["id"].(string)+"/decide", obj{"digest": bq["digest"], "approve": true})
	other, ou, om := w.solo("qs2", "QUANTITY_SURVEYOR", "QUANTITY_SURVEYING")
	_ = ou
	ok2 := other.kase(om, "cost", "QUANTITY_SURVEYING", obj{"stage": "CONTRACT", "currency": "NGN", "rate_source": "Quotes", "rates_on": w.day(0)}, nil)
	other.refused(422, "WRONG_PROJECT", "POST", "/cases/"+ok2+"/lines", obj{"data": line})

	// Revision B replaces A: calculation, client approval and bill lapse.
	lead.refused(422, "CHANGE_NOTE_REQUIRED", "POST", "/cases/"+k+"/drawings", obj{"data": dwg("B", ""), "evidence_ids": []string{pdf}})
	d2 := lead.record(k, "drawings", dwg("B", "Deeper beam"), ev(pdf))
	mate.ok("POST", rec+d2["id"].(string)+"/approve", ok)
	lead.lacks(k, "CALCULATION_REQUIRED")
	if s := w.scan(`SELECT string_agg(state,',' ORDER BY id) FROM approvals`); s != "STALE,STALE" {
		t.Fatalf("approvals %s", s)
	}
	qs.lacks(ck, "STALE_DRAWING")
	qs.refused(409, "DRAWING_NOT_APPROVED", "POST", "/cases/"+ck+"/lines", obj{"data": line})
	mate.refused(409, "DRAWING_SUPERSEDED", "POST", "/cases/"+k+"/markups", obj{"data": obj{"drawing_id": d1["id"], "kind": "COMMENT", "text": "Old remark", "severity": "LOW"}})
	calc["drawing_id"] = d2["id"]
	calc["reference"] = "C-2"
	e = mate.record(k, "calculations", calc, ev(pdf))
	lead.ok("POST", rec+e["id"].(string)+"/approve", obj{"version": 1, "notes": "Repeated by hand"})
	lead.clean(k)
}

// PS-J28.
func TestPS23PlanningPermitLifecycle(t *testing.T) {
	w := newWorld(t)
	p, u, m := w.solo("planner", "ARCHITECT", "PLANNING_PERMITS")
	k := p.kase(m, "planning", "PLANNING_PERMITS", obj{"jurisdiction": "NG-LA", "authority": "State planning authority", "application": "BUILDING_PERMIT", "applicant": "The owner", "land_use": "Residential"}, nil)
	receipt := p.file(m, "PLANNING", nil)
	p.record(k, "submissions", obj{"kind": "APPLICATION", "official_reference": "APP-1", "on_date": w.day(0), "official_fee_minor": 5000, "currency": "NGN", "detail": "Submitted at the counter"}, ev(receipt))
	permit := obj{"status": "UNKNOWN", "scope": "Two-storey house"}
	e := p.record(k, "permits", permit, nil)
	p.lacks(k, "NOT_GRANTED")
	granted := obj{"status": "GRANTED", "scope": "Two-storey house", "official_reference": "BP-77", "issued_on": w.day(0), "expires_on": w.day(30)}
	path := "/cases/" + k + "/permits/" + e["id"].(string)
	p.refused(422, "OFFICIAL_EVIDENCE_REQUIRED", "PUT", path, obj{"version": 1, "data": granted}) // nobody grants their own permit
	p.ok("PUT", path, obj{"version": 1, "data": granted, "evidence_ids": []string{receipt}})
	c := p.record(k, "permit-conditions", obj{"permit_id": e["id"], "text": "Build a soakaway", "before": "START"}, nil)
	p.lacks(k, "CONDITION_OPEN")
	p.refused(403, "NOT_WAIVABLE", "POST", "/cases/"+k+"/records/"+c["id"].(string)+"/state", obj{"version": 1, "state": "WAIVED", "resolution": "Not needed"})
	p.move(c, "DONE", ev(receipt))
	p.clean(k)
	r := p.signedOn(m, k, "PLANNING_REPORT", "PLANNING_PERMITS")
	if r["outcome"] != "PERMITTED" {
		t.Fatalf("permit %v", r["outcome"])
	}
	_ = u
	w.now += 31 * 24 * time.Hour
	w.session(p)
	p.lacks(k, "PERMIT_EXPIRED")
	// A renewal is a new decision of the authority, with its own document.
	renewed := obj{"status": "GRANTED", "scope": "Two-storey house", "official_reference": "BP-77/R1", "issued_on": w.day(0), "expires_on": w.day(365)}
	v := w.version("case_entries", e["id"])
	p.record(k, "submissions", obj{"kind": "APPLICATION", "official_reference": "APP-1/R", "on_date": w.day(0), "official_fee_minor": 5000, "currency": "NGN", "detail": "Renewal requested"}, ev(receipt))
	p.refused(422, "OFFICIAL_EVIDENCE_REQUIRED", "PUT", path, obj{"version": v, "data": renewed})
	p.ok("PUT", path, obj{"version": v, "data": renewed, "evidence_ids": []string{p.file(m, "PLANNING", nil)}})
	p.clean(k)
	// The professional may hold a permit file of one mandate only.
	stranger, _, _ := w.solo("other", "ARCHITECT", "PLANNING_PERMITS")
	stranger.refused(404, "CASE_NOT_FOUND", "GET", "/cases/"+k, nil)
}

// Two routes on one path would silently hide one of them.
func TestPSAPIRoutesAreUnique(t *testing.T) {
	seen := map[string]bool{}
	for _, r := range build(&accounts.Module{}, nil).routes() {
		if k := r.Method + " " + r.Path; seen[k] {
			t.Errorf("declared twice: %s", k)
		} else {
			seen[k] = true
		}
	}
}
