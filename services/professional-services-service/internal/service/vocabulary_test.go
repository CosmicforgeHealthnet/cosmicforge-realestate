package service

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

func with(m obj, more obj) obj {
	out := obj{}
	for _, x := range []obj{m, more} {
		for k, v := range x {
			out[k] = v
		}
	}
	return out
}

// on reports to the subtest until the returned function is called.
func (w *world) on(t *testing.T) func() {
	old := w.T
	w.T = t
	return func() { w.T = old }
}

// kept fails unless the stored data repeats the given field.
func (w *world) kept(e map[string]any, field string, value any) {
	w.T.Helper()
	d, ok := e["data"].(map[string]any)
	if !ok {
		d = e
	}
	if fmt.Sprint(d[field]) != fmt.Sprint(value) {
		w.T.Fatalf("%s became %v, want %v", field, d[field], value)
	}
}

// each records one entry for every value of a field and reads it back.
func (p *person) each(k, path, field string, base, more obj, values ...string) {
	p.w.T.Helper()
	for _, v := range values {
		p.w.kept(p.record(k, path, with(base, obj{field: v}), more), field, v)
	}
}

// cases opens one case for every value of a field and returns the first.
func (p *person) cases(m, path, service, field string, base obj, values ...string) string {
	p.w.T.Helper()
	first := ""
	for _, v := range values {
		k := p.kase(m, path, service, with(base, obj{field: v}), nil)
		p.w.kept(p.ok("GET", "/cases/"+k, nil), field, v)
		if first == "" {
			first = k
		}
	}
	return first
}

// TestPSVocabulary runs every variant that the original product document
// names through the public API: each one is accepted, stored and read back.
// What a variant means for a decision is tested with its own service.
func TestPSVocabulary(t *testing.T) {
	w := newWorld(t)
	t.Run("V5-01-01 professions", func(t *testing.T) {
		defer w.on(t)()
		services := map[string]string{"LAWYER": "CONVEYANCING", "TITLE_SEARCH_SPECIALIST": "TITLE_SEARCH", "SURVEYOR": "LAND_SURVEY", "VALUER": "VALUATION", "INSPECTOR": "BUILDING_INSPECTION",
			"STRUCTURAL_ENGINEER": "STRUCTURAL_ASSESSMENT", "QUANTITY_SURVEYOR": "QUANTITY_SURVEYING", "ENVIRONMENTAL_ASSESSOR": "ENVIRONMENTAL_ASSESSMENT", "DOCUMENTATION_SPECIALIST": "DOCUMENTATION",
			"DUE_DILIGENCE_SPECIALIST": "DUE_DILIGENCE", "ARCHITECT": "ARCHITECTURAL_DESIGN", "ENGINEER": "CIVIL_ENGINEERING", "CIVIL_ENGINEER": "PAYMENT_CERTIFICATION", "MECHANICAL_ENGINEER": "MEP_ENGINEERING", "ELECTRICAL_ENGINEER": "MEP_ENGINEERING",
			"GEOTECHNICAL_ENGINEER": "GEOTECHNICAL_ENGINEERING", "SAFETY_ASSESSOR": "SAFETY_ASSESSMENT", "ENERGY_ASSESSOR": "ENERGY_ACCESSIBILITY_ASSESSMENT", "DEVELOPMENT_MONITOR": "DEVELOPMENT_MONITORING", "AUDITOR": "PROPERTY_AUDIT",
			"PRINCIPAL_CONTRACTOR": "CONSTRUCTION_MANAGEMENT", "TOWN_PLANNER": "PLANNING_PERMITS", "LANDSCAPE_ARCHITECT": "LANDSCAPE_DESIGN"}
		want := strings.Join(slices.Sorted(maps.Keys(services)), " ")
		if regulated := w.scan(`SELECT string_agg(code,' ' ORDER BY code COLLATE "C") FROM current_professions WHERE regulated`); regulated != want {
			t.Fatalf("tested professions %s, catalogue %s", want, regulated)
		}
		for profession, service := range services {
			p := w.signUp("v-" + profession)
			p.qualify(profession, "NG")
			p.offer(service, "NG")
			other := "ARCHITECTURAL_DESIGN"
			if profession == "ARCHITECT" {
				other = "CONVEYANCING"
			}
			id := p.ok("POST", "/offerings", obj{"service": other, "title": "Something else", "description": "A service that this licence does not cover.", "jurisdictions": []string{"NG"}, "fee_basis": "ON_REQUEST"})["id"].(string)
			p.refused(403, "NOT_ELIGIBLE", "POST", "/offerings/"+id+"/publish", nil)
		}
	})
	t.Run("V5-02 credential and firm records", func(t *testing.T) {
		defer w.on(t)()
		p := w.signUp("v-file")
		c := obj{"profession": "LAWYER", "licence_number": "SCN-1234", "issuing_body": "Bar", "jurisdiction": "NG", "practice_address": "1 Broad Street", "qualifications": []string{"LLB"}, "specialisations": []string{"Land law"}, "years_experience": 9, "professional_references": []string{"Senior partner"}}
		v := p.ok("GET", "/credentials/"+p.ok("POST", "/credentials", c)["id"].(string), nil)
		for k, x := range c {
			if fmt.Sprint(v[k]) != fmt.Sprint(x) {
				t.Errorf("%s became %v", k, v[k])
			}
		}
		id := p.qualify("SURVEYOR", "NG")
		for _, kind := range []string{"PROFESSIONAL_INDEMNITY", "DISCIPLINARY_STATUS"} {
			p.stepUp()
			p.ok("POST", "/credentials/"+id+"/proofs", obj{"kind": kind, "issuer": "Council", "reference": kind + "-1", "media_id": ids.New()})
		}
		p.firm("Vocabulary Partners")
		p.stepUp()
		for i, capacity := range []string{"PARTNER", "DIRECTOR", "BENEFICIAL_OWNER", "SIGNATORY"} {
			w.kept(p.ok("POST", "/firm/people", obj{"capacity": capacity, "full_name": "Person " + capacity, "ownership_bps": 1000 * (i + 1)}), "capacity", capacity)
		}
	})
	t.Run("V5-03 profile, focus and format", func(t *testing.T) {
		defer w.on(t)()
		p := w.signUp("v-card")
		p.qualify("VALUER", "NG")
		focus := []string{"RESIDENTIAL", "COMMERCIAL", "LAND", "DEVELOPMENT", "HOSPITALITY", "DISPUTES", "VALUATION", "RENTAL", "SALE", "INSURANCE"}
		modes := []string{"IN_PERSON", "VIDEO", "PHONE", "WRITTEN"}
		id := p.ok("POST", "/offerings", obj{"service": "VALUATION", "title": "Valuations", "description": "Independent valuations of every kind.", "jurisdictions": []string{"NG"}, "fee_basis": "FIXED", "fee_from_minor": 100, "currency": "NGN",
			"focus": focus, "consultation_modes": modes, "languages": []string{"en", "yo"}, "accessibility": []string{"SIGN_LANGUAGE"}, "turnaround_days": 7})["id"].(string)
		p.ok("POST", "/offerings/"+id+"/publish", nil)
		card := w.public("GET", "/directory/"+id, nil).Data()
		if fmt.Sprint(card["focus"]) != fmt.Sprint(focus) || fmt.Sprint(card["consultation_modes"]) != fmt.Sprint(modes) || card["turnaround_days"] != 7.0 || fmt.Sprint(card["languages"]) != "[en yo]" || fmt.Sprint(card["accessibility"]) != "[SIGN_LANGUAGE]" {
			t.Fatalf("card %v", card)
		}
	})
	law, buyer, legal := w.solo("v-law", "LAWYER", "CONVEYANCING")
	t.Run("V5-04 terms and answers", func(t *testing.T) {
		defer w.on(t)()
		off := law.offer("LEGAL_REVIEW", "NG")
		group := ids.New()
		r := buyer.request(off, "LEGAL_REVIEW", "NG-LA", "BUYER", obj{"deliverables": []string{"Opinion"}, "deadline": w.day(20), "confidential": true, "joint_group": group, "joint_lead": true})
		v := buyer.ok("GET", "/requests/"+r, nil)
		if v["scope"] == "" || v["confidential"] != true || v["joint_group"] != group.String() || v["joint_lead"] != true || v["party_role"] != "BUYER" {
			t.Fatalf("request %v", v)
		}
		if s := law.ok("POST", "/requests/"+r+"/answer", obj{"outcome": "DECLINED", "reason": "CAPACITY"})["state"]; s != "DECLINED" {
			t.Fatalf("declined request is %v", s)
		}
		m := law.engage(buyer, off, "LEGAL_REVIEW", "NG-LA", nil)
		if q := law.ok("GET", "/mandates/"+m, nil); fmt.Sprint(q["terms"].(map[string]any)["reliance"]) == "" {
			t.Fatalf("terms %v", q["terms"])
		}
		buyer.ok("POST", "/mandates/"+m+"/terminate", obj{"reason": "We changed our plans"})
		if s := law.ok("GET", "/mandates/"+m, nil)["state"]; s != "TERMINATED" {
			t.Fatalf("mandate %v", s)
		}
	})
	t.Run("V5-05 document categories", func(t *testing.T) {
		defer w.on(t)()
		for _, c := range []string{"PROPERTY", "OWNERSHIP", "IDENTITY", "TITLE", "SURVEY", "PLANNING", "BUILDING", "AGREEMENT", "PAYMENT", "DISPUTE"} {
			f := law.ok("GET", "/evidence/"+law.file(legal, c, obj{"document_date": w.day(-5), "folder": "Purchase/" + c, "tags": []string{"due-diligence", c}, "confidentiality": map[bool]string{true: "SEALED", false: "PRIVILEGED"}[c == "IDENTITY"]}), nil)
			w.kept(f, "folder", "Purchase/"+c)
			w.kept(f, "tags", []any{"due-diligence", c})
			if f["category"] != c || f["sha256"] == "" || f["document_date"] == nil || f["provenance"] == "" {
				t.Fatalf("evidence %v", f)
			}
		}
	})
	t.Run("V5-06 legal matters", func(t *testing.T) {
		defer w.on(t)()
		base := obj{"matter": "PURCHASE", "acts_for": "BUYER", "jurisdiction": "NG-LA", "questions": []string{"Is the title good?"}}
		k := law.cases(legal, "legal", "CONVEYANCING", "matter", base, "PURCHASE", "SALE", "TENANCY", "COMMERCIAL_LEASE", "LAND_LEASE", "MANAGEMENT_MANDATE", "DEVELOPMENT", "HOSPITALITY", "AMENDMENT", "OPINION", "DISPUTE")
		law.cases(legal, "legal", "CONVEYANCING", "acts_for", base, "BUYER", "SELLER", "OWNER", "LANDLORD", "TENANT", "DEVELOPER", "OPERATOR", "MANAGER")
		doc := law.file(legal, "AGREEMENT", nil)
		law.each(k, "parties", "role", obj{"name": "A Party", "capacity": "COMPANY", "authority_basis": "Board resolution", "authority_verified": true, "identity_checked": true}, ev(doc), "SELLER", "BUYER", "OWNER", "LANDLORD", "TENANT", "DEVELOPER", "OPERATOR", "MANAGER", "SIGNATORY")
		condition := obj{"title": "A condition of closing", "kind": "CONDITION", "stage": "OFFER", "mandatory": true, "responsible": "Buyer"}
		law.each(k, "conditions", "stage", condition, nil, "OFFER", "DUE_DILIGENCE", "PRE_COMPLETION", "COMPLETION", "POST_COMPLETION")
		law.each(k, "conditions", "kind", condition, nil, "CONSENT", "STAMP_DUTY", "REGISTRATION", "PERFECTION", "PAYMENT_EVIDENCE")
		law.each(k, "reviews", "purpose", obj{"document": "Agreement", "document_version": 2, "outcome": "ACCEPTABLE", "notes": "Read in full"}, ev(doc), "PREPARED", "REVIEWED", "AMENDMENT")
		n := law.record(k, "notices", obj{"kind": "DEFAULT", "recipient": "The seller", "method": "COURIER", "served_on": w.day(-1), "reference": "N-1", "response": "They will cure the breach"}, ev(doc))
		w.kept(n, "response", "They will cure the breach")
	})
	t.Run("V5-07 title instruments and interests", func(t *testing.T) {
		defer w.on(t)()
		p, _, m := w.solo("v-title", "TITLE_SEARCH_SPECIALIST", "TITLE_SEARCH")
		doc := p.file(m, "TITLE", nil)
		k := p.kase(m, "title", "TITLE_SEARCH", obj{"parcel_ref": "LA/1", "registry": "Lands Registry", "search_valid_days": 90, "current_owner": "Ada"}, nil)
		p.each(k, "chain", "instrument", obj{"from": "State", "to": "Ada", "reference": "R-1", "dated_on": "1990-01-01", "registered": true, "verified": true}, ev(doc),
			"ROOT_ALLOCATION", "CERTIFICATE_OF_OCCUPANCY", "DEED", "GOVERNOR_CONSENT", "GAZETTE", "EXCISION", "PROBATE", "COURT_ORDER", "CUSTOMARY_GRANT")
		p.each(k, "interests", "kind", obj{"holder": "A bank", "detail": "Registered against the plot", "reference": "I-1", "severity": "HIGH"}, ev(doc),
			"MORTGAGE", "CHARGE", "LIEN", "CAVEAT", "LITIGATION", "ACQUISITION", "REVOCATION", "RESTRICTION", "COMPETING_CLAIM")
		p.each(k, "consistency", "subject", obj{"consistent": false, "detail": "The names differ"}, ev(doc), "SELLER_IDENTITY", "OWNER_IDENTITY", "PROPERTY_DESCRIPTION", "SURVEY_PLAN", "SIGNATURE")
		search := obj{"parcel_ref": "LA/1", "authority": "Lands Registry", "subject": "TITLE", "official_reference": "S-1", "searched_on": w.day(-1), "result": "INCOMPLETE", "provenance": "OFFICIAL_DOCUMENT", "limitations": "Two volumes were missing."}
		p.each(k, "searches", "subject", search, ev(doc), "TITLE", "CHARTING", "COURT", "ACQUISITION", "PROBATE", "CAVEAT")
		p.each(k, "searches", "result", search, ev(doc), "NOTHING_ADVERSE", "ADVERSE", "DISPUTED", "INCOMPLETE", "UNAVAILABLE")
	})
	t.Run("V5-08 survey records", func(t *testing.T) {
		defer w.on(t)()
		p, _, m := w.solo("v-survey", "SURVEYOR", "LAND_SURVEY")
		photo := p.file(m, "PHOTO", nil)
		base := obj{"parcel_ref": "LA/1", "plan_number": "LS/D/45", "block": "B", "scheme": "Epe Scheme", "crs": "EPSG:26331", "area_unit": "SQM", "document_area": "600", "tolerance_bps": 100}
		k := p.cases(m, "survey", "LAND_SURVEY", "area_unit", base, "SQM", "HECTARE", "ACRE")
		w.kept(p.ok("GET", "/cases/"+k, nil), "scheme", "Epe Scheme")
		points := []obj{{"beacon": "PB1", "x": "540000.000", "y": "720000.000"}, {"beacon": "PB2", "x": "540020.000", "y": "720000.000"}, {"beacon": "PB3", "x": "540020.000", "y": "720030.000"}, {"beacon": "PB4", "x": "540000.000", "y": "720030.000"}}
		p.each(k, "geometry", "source", obj{"parcel_ref": "LA/1", "points": points, "instrument": "TOTAL_STATION", "accuracy_mm": 20, "measured_on": w.day(-1)}, ev(photo), "FIELD", "PLAN")
		p.each(k, "features", "kind", obj{"detail": "Seen along the northern side", "correction": "Agree the line with the neighbour", "severity": "MEDIUM", "points": points[:2]}, ev(photo),
			"EASEMENT", "RIGHT_OF_WAY", "ENCROACHMENT", "OVERLAP", "ACCESS", "DISPUTED_BEACON", "ACQUISITION")
	})
	t.Run("V5-09 valuation purposes, bases and methods", func(t *testing.T) {
		defer w.on(t)()
		p, _, m := w.solo("v-value", "VALUER", "VALUATION")
		doc := p.file(m, "OTHER", nil)
		base := obj{"purpose": "SALE", "basis": "MARKET_VALUE", "valuation_date": w.day(0), "currency": "NGN", "property_type": "HOUSE", "area_sqm": "100", "inspected": true, "interest": "Freehold", "occupancy": "VACANT", "independent": true, "fee_depends_on_value": false, "disclosure": "None", "valid_days": 90, "round_to_minor": 1000, "method_version": "2026-1"}
		k := p.cases(m, "valuation", "VALUATION", "purpose", base, "SALE", "RENT", "INSURANCE", "DEVELOPMENT", "HOSPITALITY", "LENDING")
		p.cases(m, "valuation", "VALUATION", "basis", base, "MARKET_RENT", "REINSTATEMENT_COST", "INVESTMENT_VALUE")
		p.cases(m, "valuation", "VALUATION", "occupancy", base, "TENANTED", "OWNER_OCCUPIED")
		p.each(k, "methods", "method", obj{"weight": 1, "rationale": "Suits this property", "inputs_have_evidence": true, "gross_income_minor": 1000000, "outgoings_minor": 100000, "void_bps": 500, "yield_bps": 800, "cost_per_sqm_minor": 50000, "depreciation_bps": 1000, "land_value_minor": 1000000,
			"development_value_minor": 9000000, "development_cost_minor": 4000000, "profit_bps": 1500, "discount_bps": 1000, "cash_flows_minor": []int{100, 200}, "terminal_value_minor": 5000}, ev(doc), "INCOME", "COST", "RESIDUAL", "DCF")
	})
	insp, client, visits := w.solo("v-inspect", "INSPECTOR", "BUILDING_INSPECTION")
	t.Run("V5-10 inspection types and systems", func(t *testing.T) {
		defer w.on(t)()
		insp.cases(visits, "inspection", "BUILDING_INSPECTION", "type", obj{"inspected_on": w.day(0)}, "PRE_RENTAL", "PRE_PURCHASE", "MOVE_IN", "MOVE_OUT", "HANDOVER", "MAINTENANCE", "SAFETY", "INSURANCE")
		systems, items := []string{"STRUCTURE", "ROOF", "WALLS", "FLOORS", "DOORS", "WINDOWS", "PLUMBING", "ELECTRICAL", "HVAC", "WATER", "DRAINAGE", "FIRE", "SECURITY", "ACCESSIBILITY"}, []obj{}
		for _, s := range systems {
			items = append(items, obj{"code": s, "area": "Whole house", "label": "Condition of " + s, "required": true})
		}
		tpl := insp.ok("POST", "/case-templates", obj{"kind": "INSPECTION", "code": "FULL_HOUSE", "title": "Full house", "method": "Visual inspection", "content": obj{"items": items}})["id"]
		k := insp.kase(visits, "inspection", "BUILDING_INSPECTION", obj{"type": "PRE_PURCHASE", "inspected_on": w.day(0)}, obj{"template_id": tpl})
		for _, s := range systems {
			w.kept(insp.record(k, "checks", obj{"code": s, "room": "Kitchen", "result": "PASS"}, nil), "room", "Kitchen")
		}
	})
	t.Run("V5-11 cost stages and lines", func(t *testing.T) {
		defer w.on(t)()
		p, _, m := w.solo("v-cost", "QUANTITY_SURVEYOR", "QUANTITY_SURVEYING")
		doc := p.file(m, "OTHER", nil)
		k := p.cases(m, "cost", "QUANTITY_SURVEYING", "stage", obj{"currency": "NGN", "contingency_bps": 500, "tax_bps": 750, "ceiling_minor": 90000000, "rate_source": "Market survey", "rates_on": w.day(-1)}, "ESTIMATE", "TENDER", "CONTRACT", "FINAL_ACCOUNT", "LIFECYCLE")
		l := obj{"section": "A", "description": "Blockwork", "unit": "m2", "quantity": "10", "rate_minor": 1000, "lead_days": 5}
		p.each(k, "lines", "type", l, nil, "MATERIAL", "LABOUR", "TRADE", "PRELIMINARY", "PROVISIONAL")
		p.each(k, "actuals", "kind", obj{"amount_minor": 100, "on_date": w.day(-1), "source": "CONTRACT", "reference": "C-1"}, ev(doc), "COMMITTED", "CERTIFIED", "INVOICED")
	})
	t.Run("V5-13 assessment types", func(t *testing.T) {
		defer w.on(t)()
		p, _, m := w.solo("v-assess", "ENVIRONMENTAL_ASSESSOR", "ENVIRONMENTAL_ASSESSMENT")
		p.cases(m, "assessment", "ENVIRONMENTAL_ASSESSMENT", "type", obj{"method": "Walkover and records", "site_visited": true, "valid_days": 90}, "FLOOD", "DRAINAGE", "ENVIRONMENTAL", "CONTAMINATION", "STRUCTURAL", "FIRE", "ACCESSIBILITY", "ENERGY", "PEST")
	})
	t.Run("V5-15 appointments and visit records", func(t *testing.T) {
		defer w.on(t)()
		day := w.RT.Now().Add(24 * time.Hour)
		for i, kind := range []string{"CONSULTATION", "DOCUMENT_REVIEW", "SITE_VISIT", "REGISTRY_VISIT", "CLOSING"} {
			b := insp.ok("POST", "/bookings", obj{"mandate_id": visits, "kind": kind, "mode": map[bool]string{true: "IN_PERSON", false: "REMOTE"}[i > 1], "title": "Visit " + kind, "local_start": fmt.Sprintf("%sT%02d:00", day.Format(time.DateOnly), 9+i), "timezone": "Africa/Lagos", "minutes": 30,
				"directions": "Second gate", "access_requirements": "Ask for the keys", "attendee_name": "Bola Agent", "attendee_authority": "Letter of the owner"})
			w.kept(b, "kind", kind)
			if b["directions"] != "Second gate" || b["access_requirements"] == "" || b["attendee_name"] != "Bola Agent" {
				t.Fatalf("booking %v", b)
			}
			if kind != "SITE_VISIT" {
				continue
			}
			client.ok("POST", "/bookings/"+b["id"].(string)+"/answer", obj{"version": b["version"], "state": "CONFIRMED", "allows_access": true, "scope": "Everything"})
			at, _ := time.Parse(time.RFC3339, b["starts_at"].(string))
			w.now += at.Sub(w.RT.Now()) + time.Minute
			w.session(insp)
			for _, r := range []string{"DELAY", "NO_ACCESS", "NOTE"} {
				w.kept(insp.ok("POST", "/bookings/"+b["id"].(string)+"/visit", obj{"kind": r, "note": "Written at the gate"}), "kind", r)
			}
		}
	})
	t.Run("V5-16 charged components", func(t *testing.T) {
		defer w.on(t)()
		w.session(law)
		r := buyer.request(law.offer("AGREEMENT_DRAFTING", "NG"), "AGREEMENT_DRAFTING", "NG-LA", "BUYER", nil)
		var lines []obj
		for i, c := range []string{"RETAINER", "APPOINTMENT", "MILESTONE", "REPORT", "VISIT"} {
			lines = append(lines, obj{"code": c, "description": "For the " + c, "component": c, "amount_minor": 100 + i})
		}
		if q := law.quote(r, 1, obj{"basis": "FIXED", "lines": lines}); len(q["lines"].([]any)) != 5 || q["amount_minor"] != 510.0 {
			t.Fatalf("quote %v", q)
		}
	})
	t.Run("V5-18 conversations and preferences", func(t *testing.T) {
		defer w.on(t)()
		prefs := law.ok("GET", "/me/preferences", nil)
		set := obj{"version": prefs["version"], "preferred_name": "Tola", "photo_media_id": w.setMedia(ids.New(), obj{"mime_type": "image/png", "owner_id": law.id.String(), "size_bytes": 100}), "sms_consent": true, "whatsapp_consent": true, "email": true, "push": true, "quiet_from": "22:00", "quiet_to": "06:00", "screen_reader": true, "large_text": true, "phone": "+2348012345678"}
		v := law.ok("POST", "/me/preferences", set)
		for _, k := range []string{"preferred_name", "sms_consent", "whatsapp_consent", "email", "push", "quiet_from", "screen_reader", "large_text"} {
			if v[k] != set[k] {
				t.Errorf("%s became %v", k, v[k])
			}
		}
		law.ok("POST", "/me", obj{"display_name": "Tola Law", "locale": "yo-NG", "timezone": "Africa/Lagos"})
		if s := law.ok("GET", "/me", nil)["locale"]; s != "yo-NG" {
			t.Errorf("locale %v", s)
		}
	})
	t.Run("V5-19-03 protected reports", func(t *testing.T) {
		defer w.on(t)()
		for _, kind := range []string{"FORGED_DOCUMENT", "IMPERSONATION", "CONFLICT_OF_INTEREST", "BRIBERY", "UNSAFE_PROPERTY"} {
			want(t, w.public("POST", "/protected-reports", obj{"kind": kind, "subject": "A deed I was shown", "statement": "What I saw, with dates and names."}), 201, "")
		}
		if n := w.scan(`SELECT count(DISTINCT kind)::text FROM protected_reports`); n != "5" {
			t.Fatalf("%s kinds of report", n)
		}
	})
	if n := w.scan(`SELECT count(*)::text FROM charges`); n != "0" {
		t.Fatalf("%s charges appeared", n)
	}
}

// PS-J18, PS-J22, PS-J24, PS-J25: a new inspection or assessment names the
// old one, a withdrawn report ends reliance, and only the named
// representative records a visit.
func TestPS14WithdrawalReassessmentAndRepresentative(t *testing.T) {
	w := newWorld(t)
	p, u, m := w.solo("again", "ENVIRONMENTAL_ASSESSOR", "ENVIRONMENTAL_ASSESSMENT")
	flood := obj{"type": "FLOOD", "method": "Walkover", "site_visited": true, "valid_days": 30}
	first := p.kase(m, "assessment", "ENVIRONMENTAL_ASSESSMENT", flood, nil)
	stranger := w.signUp("stranger")
	stranger.qualify("ENVIRONMENTAL_ASSESSOR", "NG")
	other := stranger.engage(u, stranger.offer("ENVIRONMENTAL_ASSESSMENT", "NG"), "ENVIRONMENTAL_ASSESSMENT", "NG-LA", nil)
	again := p.kase(m, "assessment", "ENVIRONMENTAL_ASSESSMENT", flood, obj{"previous_id": first})
	if v := p.ok("GET", "/cases/"+again, nil)["previous_id"]; v != first {
		t.Fatalf("previous assessment %v", v)
	}
	stranger.refused(404, "", "POST", "/mandates/"+other+"/cases/assessment", obj{"title": "Again", "service": "ENVIRONMENTAL_ASSESSMENT", "data": flood, "previous_id": first})

	r := p.issue(m, "GENERAL_REPORT", "ENVIRONMENTAL_ASSESSMENT", nil)
	path := "/reports/" + r["id"].(string)
	u.refused(404, "", "POST", path+"/withdraw", obj{"reason": "I do not like the result"})
	stranger.refused(404, "REPORT_NOT_FOUND", "POST", path+"/withdraw", obj{"reason": "I do not like the result"})
	p.stepUp()
	p.ok("POST", path+"/withdraw", obj{"reason": "The instrument was faulty."})
	v := u.ok("GET", path, nil)
	if v["state"] != "WITHDRAWN" || v["manifest_digest"] != r["manifest_digest"] || v["integrity"].(map[string]any)["signatures_valid"] != true || v["integrity"].(map[string]any)["current"] != false {
		t.Fatalf("withdrawn report %v %v", v["state"], v["integrity"])
	}
	res := w.public("POST", "/reports/verify", obj{"report_id": r["id"], "manifest_digest": r["manifest_digest"]})
	if d := res.Data(); d["genuine"] != true || d["current"] != false || d["state"] != "WITHDRAWN" {
		t.Fatalf("verdict %v", d)
	}
	// Confirming receipt says that the report is withdrawn.
	if a := u.ok("POST", path+"/acknowledge", obj{"manifest_digest": r["manifest_digest"]}); a["state"] != "WITHDRAWN" {
		t.Fatalf("receipt %v", a)
	}

	lead, mate, client, job := w.firmMandate("BUILDING_INSPECTION", "INSPECTOR")
	mate.clearFor(w, client, job)
	lead.ok("POST", "/mandates/"+job+"/members", obj{"account_id": mate.id, "role": "MEMBER"})
	at := w.RT.Now().Add(26 * time.Hour)
	visit := obj{"mandate_id": job, "kind": "SITE_VISIT", "mode": "IN_PERSON", "title": "Look at the roof", "local_start": at.UTC().Format("2006-01-02T15:04"), "timezone": "UTC", "minutes": 60, "representative_id": stranger.id}
	if s := lead.do("POST", "/bookings", visit).Status; s < 400 {
		t.Fatalf("a stranger may represent the firm: %d", s)
	}
	visit["representative_id"] = mate.id
	b := lead.ok("POST", "/bookings", visit)
	id := b["id"].(string)
	client.ok("POST", "/bookings/"+id+"/answer", obj{"version": b["version"], "state": "CONFIRMED", "allows_access": true, "scope": "The roof only"})
	if h := w.scan(`SELECT holder_id::text FROM visit_grants WHERE booking_id=$1`, id); h != mate.id.String() {
		t.Fatalf("entry was granted to %s", h)
	}
	w.now += 26*time.Hour + time.Minute
	space := w.scan(`SELECT workspace_id::text FROM bookings WHERE id=$1`, id)
	for _, x := range []*person{lead, mate} {
		w.session(x)
		x.use(space)
	}
	in := obj{"kind": "CHECK_IN", "note": "At the gate"}
	lead.refused(403, "NOT_ASSIGNED", "POST", "/bookings/"+id+"/visit", in)
	mate.ok("POST", "/bookings/"+id+"/visit", in)
}

// Findings with evidence, cost reports, specifications, the access history of
// a firm and a professional's track record.
func TestPS14FindingsHistoryAndTrackRecord(t *testing.T) {
	w := newWorld(t)
	p, u, m := w.solo("qs", "QUANTITY_SURVEYOR", "QUANTITY_SURVEYING")
	doc := p.file(m, "OTHER", nil)
	k := p.kase(m, "cost", "QUANTITY_SURVEYING", obj{"stage": "ESTIMATE", "currency": "NGN", "contingency_bps": 500, "tax_bps": 750, "ceiling_minor": 90000000, "rate_source": "Market survey", "rates_on": w.day(-1)}, nil)
	p.record(k, "lines", obj{"section": "A", "description": "Blockwork", "unit": "m2", "quantity": "10", "rate_minor": 1000, "type": "MATERIAL"}, nil)
	v := p.ok("GET", "/cases/"+k, nil)
	judged := obj{"version": v["version"], "recommendation": "PROCEED_WITH_CONDITIONS", "risk": "MEDIUM", "rationale": "Prices may move before the tender."}
	p.refused(422, "CONDITIONS_REQUIRED", "POST", "/cases/"+k+"/conclusion", judged)
	judged["conditions"] = []string{"Tender within 60 days"}
	if c := p.ok("POST", "/cases/"+k+"/conclusion", judged)["conclusion"].(map[string]any); c["risk"] != "MEDIUM" || c["recommendation"] != "PROCEED_WITH_CONDITIONS" {
		t.Fatalf("conclusion %v", c)
	}
	finding := func(id string) obj {
		return obj{"case_id": k, "body": reportBody(obj{"attachments": []string{doc}, "findings": []obj{{"title": "Blockwork", "detail": "The quantity exceeds the drawing.", "severity": "MEDIUM", "recommendation": "Measure again.", "evidence_ids": []string{id}}}})}
	}
	draft := obj{"kind": "COST_REPORT", "title": "Cost report", "language": "en", "case_id": k, "body": finding(ids.New().String())["body"], "signers": []obj{{"account_id": p.id, "discipline": "QUANTITY_SURVEYING"}}}
	if s := p.do("POST", "/mandates/"+m+"/reports", draft).Status; s < 400 {
		if s = p.do("POST", "/reports/"+p.ok("POST", "/mandates/"+m+"/reports", draft)["id"].(string)+"/submit", nil).Status; s < 400 {
			t.Fatal("a finding may point at evidence that does not exist")
		}
	}
	r := p.issue(m, "COST_REPORT", "QUANTITY_SURVEYING", finding(doc))
	if r["revision"] != 1.0 {
		t.Fatalf("revision %v", r["revision"])
	}
	f := r["body"].(map[string]any)["findings"].([]any)[0].(map[string]any)
	if f["evidence_ids"].([]any)[0] != doc || f["recommendation"] != "Measure again." || f["severity"] != "MEDIUM" {
		t.Fatalf("finding %v", f)
	}
	u.ok("POST", "/reports/"+r["id"].(string)+"/files/"+doc+"/download", obj{"purpose": "See the measurements"})
	seen := func(q *person) bool {
		for _, x := range q.do("GET", "/access-history", nil).Items() {
			if x.(map[string]any)["subject_id"] == r["id"] && x.(map[string]any)["purpose"] == "See the measurements" {
				return true
			}
		}
		return false
	}
	other := w.signUp("other")
	if !seen(p) || seen(other) {
		t.Fatalf("the access history is missing or not private: %s", p.do("GET", "/access-history", nil).Raw)
	}

	p.ok("POST", "/mandates/"+m+"/end", obj{"outcome": "COMPLETED", "reason": "All work was delivered."})
	card := w.public("GET", "/directory?service=QUANTITY_SURVEYING", nil).Items()[0].(map[string]any)
	if card["completed"] != 1.0 {
		t.Fatalf("track record %v", card["completed"])
	}

	a, _, job := w.solo("spec", "ARCHITECT", "ARCHITECTURAL_DESIGN")
	dk := a.kase(job, "design", "ARCHITECTURAL_DESIGN", obj{"brief": "A small clinic with ramps.", "deliverables": []string{"Plans"}}, nil)
	w.kept(a.record(dk, "drawings", obj{"number": "SP-1", "revision": "A", "title": "Material specification", "discipline": "ARCHITECTURE", "kind": "SPECIFICATION", "format": "PDF", "release": "ISSUED_FOR_CONSTRUCTION"}, ev(a.file(job, "DRAWING", nil))), "kind", "SPECIFICATION")
}
