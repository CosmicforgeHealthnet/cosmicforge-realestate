package service

import (
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// decide answers the pending approval of one kind as the client.
func (u *customer) decide(mandate, subject string, yes bool) map[string]any {
	u.w.T.Helper()
	for _, x := range items(u.ok("GET", "/mandates/"+mandate+"/approvals", nil)) {
		if a := x.(map[string]any); a["state"] == "PENDING" && a["subject_type"] == subject {
			return u.ok("POST", "/approvals/"+a["id"].(string)+"/decide", obj{"digest": a["digest"], "approve": yes})
		}
	}
	u.w.T.Fatalf("no pending %s", subject)
	return nil
}

// vendorOutcome links a supply to a purchasing contract. The contract and the
// observation are set up directly: tests/integration and the real-process
// project tests prove how they come to be.
func (p *person) vendorOutcome(mandate, k string, property ids.ID) {
	w, t := p.w, p.w.T
	t.Helper()
	contract, line, other, inspector := ids.New(), ids.New(), ids.New(), w.signUp("buyerinspector")
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := w.RT.Pool.Exec(t.Context(), q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO professional_profiles(id,account_id,profession,license_number,state) SELECT id,id,'PRINCIPAL_CONTRACTOR','LIC-'||id,'UNVERIFIED' FROM domain_accounts WHERE id=ANY($1::uuid[]) ON CONFLICT DO NOTHING`, []ids.ID{p.id, inspector.id})
	add := func(id, on ids.ID, domain platform.Domain) {
		exec(`INSERT INTO professional_supply_contracts(id,source_domain,grant_id,project_id,property_id,contractor,inspector,grant_terms,grant_digest,expires_at,state,boq_version) VALUES($1,$2,$3,$4,$5,$6,$7,'{}','fixture',now()+interval '90 days','APPROVED',1)`, id, domain, ids.New(), ids.New(), on, p.id, inspector.id)
		exec(`INSERT INTO professional_supply_boq(contract_id,revision,schedule,digest) VALUES($1,1,jsonb_build_object('lines',jsonb_build_array(jsonb_build_object('id',$2::text))),$3)`, id, line, id.String())
	}
	add(contract, property, platform.DomainIndividualOwner)
	add(other, property, platform.DomainBusinessOperations) // the same id in another service is another property
	s := obj{"item": "Roof sheets", "unit": "sheet", "activity_code": "B", "planned": "40", "ordered": "40", "received": "40", "used": "40", "required_by": w.day(5), "vendor_reference": "Contract line", "vendor_contract_id": other, "vendor_line_id": line}
	path := "/cases/" + k + "/supplies"
	p.refused(422, "INVALID_VENDOR_LINE", "POST", path, obj{"data": s})
	s["vendor_contract_id"], s["vendor_line_id"] = contract, ids.New()
	p.refused(422, "INVALID_VENDOR_LINE", "POST", path, obj{"data": s})
	s["vendor_line_id"] = line
	id := p.record(k, "supplies", s, nil)["id"].(string)
	p.lacks(k, "VENDOR_UNKNOWN") // the typed figures say delivered; nobody confirmed it
	exec(`INSERT INTO professional_supply_observations(id,contract_id,revision) VALUES($1,$1,1)`, contract)
	for _, x := range []struct{ state, line, want string }{{"PENDING", "", "VENDOR_UNKNOWN"}, {"IN_PROGRESS", "PARTIAL_RECEIPT", "VENDOR_OPEN"}, {"REVIEW", "DISCREPANCY", "VENDOR_DISCREPANCY"}, {"UNAVAILABLE", "", "VENDOR_UNKNOWN"}, {"DOCUMENTED", "DOCUMENTED", ""}} {
		var progress any
		if x.line != "" {
			progress = map[string]any{"lines": []any{map[string]any{"line_id": line, "state": x.line}}}
		}
		exec(`UPDATE professional_supply_observations SET state=$2,progress=$3,version=version+1 WHERE id=$1`, contract, x.state, progress)
		if x.want != "" {
			p.lacks(k, x.want)
		} else if _, c, _ := p.result(k); c["vendor_states"].(map[string]any)[id] != "DOCUMENTED" {
			t.Fatalf("vendor states %v", c["vendor_states"])
		}
	}
}

// PS-J29, PS-J33 and PS-J35, service part of PS-J31, PS-J32 and PS-J34.
func TestPS24ConstructionProjectIntelligence(t *testing.T) {
	w := newWorld(t)
	property := ids.New()
	u := w.customer(platform.IndividualOwnerService)
	p := w.signUp("contractor")
	p.qualify("PRINCIPAL_CONTRACTOR", "NG")
	m := p.engage(u, p.offer("CONSTRUCTION_MANAGEMENT", "NG"), "CONSTRUCTION_MANAGEMENT", "NG-LA", obj{"property_ref": property})
	k := p.kase(m, "project", "CONSTRUCTION_MANAGEMENT", obj{"currency": "NGN", "budget_minor": 1000000, "starts_on": w.day(-10), "ends_on": w.day(30), "resources": []obj{{"name": "Crew A", "units": 5}}}, nil)
	act := func(code, level string, days, budget, units int, after ...string) obj {
		l := []obj{}
		for _, a := range after {
			l = append(l, obj{"code": a, "lag_days": 0})
		}
		o := obj{"code": code, "name": "Work " + code, "level": level, "duration_days": days, "budget_minor": budget, "after": l}
		if units > 0 {
			o["resource"], o["units"] = "Crew A", units
		}
		return o
	}
	path := "/cases/" + k
	p.refused(422, "UNKNOWN_ACTIVITY", "POST", path+"/activities", obj{"data": act("B", "TASK", 5, 0, 0, "A")})
	a := p.record(k, "activities", act("A", "TASK", 10, 400000, 3), nil)
	p.record(k, "activities", act("B", "TASK", 8, 300000, 3, "A"), nil)
	p.record(k, "activities", act("C", "TASK", 3, 100000, 3, "A"), nil)
	p.record(k, "activities", act("DONE", "MILESTONE", 0, 0, 0, "B", "C"), nil)
	p.refused(422, "DEPENDENCY_CYCLE", "PUT", path+"/activities/"+a["id"].(string), obj{"version": 1, "data": act("A", "TASK", 10, 400000, 3, "DONE")})
	p.refused(422, "DUPLICATE_ACTIVITY", "POST", path+"/activities", obj{"data": act("A", "TASK", 1, 0, 0)})
	p.refused(409, "ACTIVITY_IN_USE", "POST", path+"/records/"+a["id"].(string)+"/state", obj{"version": 1, "state": "REMOVED", "resolution": "Not needed"})
	p.lacks(k, "RESOURCE_CONFLICT", "NOT_COMPLETE", "NOT_ACCEPTED", "NO_AS_BUILT")
	_, c, _ := p.result(k)
	float := map[string]float64{}
	for _, x := range c["activities"].([]any) {
		n := x.(map[string]any)
		float[n["code"].(string)] = n["float_days"].(float64)
	}
	if float["A"] != 0 || float["B"] != 0 || float["C"] != 5 || c["planned_finish"] != w.day(8) {
		t.Fatalf("critical path %v %v", float, c["planned_finish"])
	}

	// The client approves one exact program.
	order := obj{"title": "Second bathroom", "reason": "The owner wants one more bathroom", "amount_minor": 150000, "set": []obj{act("C", "TASK", 9, 200000, 2, "B"), act("D", "TASK", 2, 50000, 0, "C"), act("DONE", "MILESTONE", 0, 0, 0, "B", "D")}, "affects": []string{"DESIGN", "INSPECTION"}}
	p.refused(409, "NO_BASELINE", "POST", path+"/change-orders", obj{"data": order})
	p.ok("POST", path+"/project/baseline", nil)
	extra := p.record(k, "activities", act("E", "TASK", 1, 0, 0, "A"), nil)
	x := items(u.ok("GET", "/mandates/"+m+"/approvals", nil))[0].(map[string]any)
	u.refused(409, "TERMS_CHANGED", "POST", "/approvals/"+x["id"].(string)+"/decide", obj{"digest": x["digest"], "approve": true})
	p.move(extra, "REMOVED", obj{"resolution": "Entered by mistake"})
	p.ok("POST", path+"/project/baseline", nil)
	u.decide(m, "PROJECT_BASELINE", true)
	p.refused(409, "BASELINE_APPROVED", "PUT", path+"/activities/"+a["id"].(string), obj{"version": 1, "data": act("A", "TASK", 11, 400000, 3)})

	// Measured progress, diary and supplies.
	photo := p.file(m, "PHOTO", nil)
	done := func(code string, bps, spent int) obj {
		return obj{"code": code, "on_date": w.day(0), "started_on": w.day(-10), "complete_bps": bps, "spent_minor": spent, "spent_source": "Payment statement"}
	}
	p.refused(422, "EVIDENCE_REQUIRED", "POST", path+"/progress", obj{"data": done("A", 5000, 250000)})
	p.record(k, "progress", done("A", 5000, 250000), ev(photo))
	_, c, _ = p.result(k)
	// A should be finished: 400,000 due, 200,000 earned, 250,000 spent; the
	// remaining five days and B follow from today.
	if c["earned_minor"] != 200000.0 || c["expected_minor"] != 400000.0 || c["schedule_index_bps"] != 5000.0 || c["cost_index_bps"] != 8000.0 || c["forecast_finish"] != w.day(13) || c["delay_days"] != 5.0 || c["forecast_minor"] != 1000000.0 {
		t.Fatalf("figures %v", c)
	}
	p.refused(422, "SOURCE_REQUIRED", "POST", path+"/diary", obj{"data": obj{"on_date": w.day(0), "work": "Poured the slab", "weather": "Rain"}})
	p.record(k, "diary", obj{"on_date": w.day(0), "work": "Poured the slab", "weather": "Rain", "weather_source": "Site observation", "crew": []obj{{"trade": "Masons", "people": 6}}, "latitude": "6.5", "longitude": "3.4"}, ev(photo))
	s := obj{"item": "Cement", "unit": "bag", "activity_code": "B", "planned": "100", "required_by": w.day(5), "lead_days": 7}
	sup := p.record(k, "supplies", s, nil)
	p.lacks(k, "ORDER_DUE")
	s["ordered"], s["received"], s["vendor_reference"], s["committed_minor"] = "100", "120", "PO-9", 80000
	sup = p.ok("PUT", path+"/supplies/"+sup["id"].(string), obj{"version": 1, "data": s})
	p.lacks(k, "SUPPLY_MISMATCH")
	s["received"], s["used"] = "100", "90"
	p.ok("PUT", path+"/supplies/"+sup["id"].(string), obj{"version": sup["version"], "data": s})
	risk := p.record(k, "risks", obj{"title": "Flooded access road", "likelihood": 4, "impact": 4, "cost_minor": 50000, "response": "Raise the road", "responsible": "Site manager"}, nil)
	p.lacks(k, "RISK_OPEN")
	p.move(risk, "DONE", obj{"resolution": "The road was raised"})
	danger := p.record(k, "incidents", obj{"kind": "NEAR_MISS", "title": "Loose scaffold", "happened_on": w.day(0), "severity": "CRITICAL", "detail": "The scaffold moved in the wind.", "required_action": "Stop work and tie the scaffold.", "immediate_danger": true}, nil)
	if n := w.scan(`SELECT count(*)::text FROM escalations WHERE entry_id=$1 AND state='OPEN'`, danger["id"]); n != "1" {
		t.Fatalf("escalations %s", n)
	}
	p.refused(422, "EVIDENCE_REQUIRED", "POST", path+"/records/"+danger["id"].(string)+"/state", obj{"version": 1, "state": "DONE", "resolution": "Tied"})
	p.move(danger, "DONE", obj{"resolution": "Scaffold tied and checked", "evidence_ids": []string{photo}})

	// A change order takes effect only as the client approved it.
	co := p.record(k, "change-orders", order, nil)
	p.lacks(k, "CHANGE_PENDING")
	p.refused(403, "CLIENT_DECIDES", "POST", path+"/records/"+co["id"].(string)+"/state", obj{"version": 1, "state": "DONE", "resolution": "Done"})
	u.decide(m, "CHANGE_ORDER", true)
	p.lacks(k, "CHECK_AGAIN")
	_, c, _ = p.result(k)
	// 10 + 8 + 9 + 2 days from the start; budget plus 150,000.
	if c["planned_finish"] != w.day(19) || c["revised_budget_minor"] != 1150000.0 || c["estimated_minor"] != 950000.0 {
		t.Fatalf("after the change: %v", c)
	}
	refusedOrder := obj{"title": "Swimming pool", "reason": "An idea of the owner", "amount_minor": 900000}
	p.record(k, "change-orders", refusedOrder, nil)
	u.decide(m, "CHANGE_ORDER", false)
	if _, c, _ = p.result(k); c["revised_budget_minor"] != 1150000.0 {
		t.Fatal("a declined change counted")
	}
	for _, g := range strings.Fields(w.scan(`SELECT string_agg(id::text,' ') FROM case_entries WHERE kind='GATE' AND state='OPEN'`)) {
		p.ok("POST", path+"/records/"+g+"/state", obj{"version": 1, "state": "DONE", "resolution": "Checked again on the new drawings", "evidence_ids": []string{photo}})
	}
	for i, code := range []string{"A", "B", "C", "D", "DONE"} {
		w.now += time.Minute
		p.record(k, "progress", done(code, 10000, 150000*min(1, 4-i)), ev(photo))
	}
	p.refused(409, "NOT_READY", "POST", path+"/project/handover", nil)

	// Only an independent practice can accept the milestone.
	own := p.signedOn(m, k, "MONITORING_REPORT", "CONSTRUCTION_MANAGEMENT")
	take := func(report any) obj { return obj{"data": obj{"activity_code": "DONE", "report_id": report}} }
	p.refused(409, "INDEPENDENT_CERTIFICATE_REQUIRED", "POST", path+"/acceptances", take(own["id"]))
	insp := w.signUp("inspector")
	insp.qualify("DEVELOPMENT_MONITOR", "NG")
	im := insp.engage(u, insp.offer("DEVELOPMENT_MONITORING", "NG"), "DEVELOPMENT_MONITORING", "NG-LA", obj{"property_ref": property})
	ik := insp.kase(im, "monitoring", "DEVELOPMENT_MONITORING", obj{"currency": "NGN", "budget_minor": 1000000, "starts_on": w.day(-10), "ends_on": w.day(30), "stage_ref": ids.New(), "stage_version": 1}, nil)
	seen := insp.file(im, "PHOTO", nil)
	st := insp.record(ik, "stages", obj{"name": "Whole", "starts_on": w.day(-10), "ends_on": w.day(1), "budget_minor": 1000000}, ev(seen))
	insp.record(ik, "observations", obj{"stage_id": st["id"], "observed_on": w.day(0), "complete_bps": 10000, "spent_minor": 900000, "spent_source": "Payment statement", "quality": "ACCEPTABLE"}, ev(seen))
	cert := insp.signedOn(im, ik, "STAGE_CERTIFICATE", "DEVELOPMENT_MONITORING")
	p.ok("POST", path+"/acceptances", take(cert["id"]))

	// An approved as-built drawing of the project's architect closes it.
	lead, mate := w.signUp("architect"), w.signUp("engineer")
	lead.qualify("ARCHITECT", "NG")
	mate.qualify("STRUCTURAL_ENGINEER", "NG")
	_, space := lead.firm("As Built Ltd")
	lead.join(mate, space, "PRACTITIONER")
	dm := lead.engage(u, lead.offer("ARCHITECTURAL_DESIGN", "NG"), "ARCHITECTURAL_DESIGN", "NG-LA", obj{"property_ref": property})
	mate.clearFor(w, u, dm)
	lead.ok("POST", "/mandates/"+dm+"/members", obj{"account_id": mate.id, "role": "REVIEWER", "discipline": "STRUCTURAL_ENGINEERING"})
	dk := lead.kase(dm, "design", "ARCHITECTURAL_DESIGN", obj{"brief": "Record drawings.", "deliverables": []string{"Plans"}}, nil)
	d := lead.record(dk, "drawings", obj{"number": "A-1", "revision": "Z", "title": "As built plan", "discipline": "ARCHITECTURE", "kind": "DRAWING", "format": "PDF", "release": "AS_BUILT"}, ev(lead.file(dm, "DRAWING", nil)))
	mate.ok("POST", "/cases/"+dk+"/records/"+d["id"].(string)+"/approve", obj{"version": 1, "notes": "Measured on site"})
	p.record(k, "warranties", obj{"item": "Roof", "provider": "Roof Makers", "starts_on": w.day(0), "ends_on": w.day(365)}, nil)
	p.vendorOutcome(m, k, property)
	p.clean(k)
	p.ok("POST", path+"/project/handover", nil)
	if a := u.decide(m, "PROJECT_HANDOVER", true); a["state"] != "APPROVED" {
		t.Fatalf("handover %v", a)
	}
	if l := items(p.ok("GET", "/projects", nil)); len(l) != 1 || l[0].(map[string]any)["outcome"] != "READY_FOR_HANDOVER" {
		t.Fatalf("portfolio %v", l)
	}
	if l := items(insp.ok("GET", "/projects", nil)); len(l) != 1 || l[0].(map[string]any)["id"] == k {
		t.Fatalf("another practice's project leaked: %v", l)
	}
}
