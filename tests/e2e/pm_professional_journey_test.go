package e2e

import (
	"os"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// The manager may commission a quote in this mandate. Only the principal
// can bind the property, and revocation immediately ends the manager read.
func TestPropertyManagerProfessionalBrowserRealProcess(t *testing.T) {
	if os.Getenv("CF_E2E_PM_BROWSER") != "1" || !consolidatePropertyOperations() {
		t.Skip("requires built PM web, local Chromium and consolidated process fixture")
	}
	if only := os.Getenv("CF_E2E_PM_SUITE"); only != "" && only != "professional-browser.mjs" {
		t.Skip("different browser scenario")
	}
	addr := freeAddr(t)
	p := startCrossPlatformWithDelivery(t, false, "http://"+addr, false)
	p.professionalFees()
	law := p.expert("lawyer@manager.cross")
	law.qualify("LAWYER")
	offering := law.draft("TITLE_SEARCH")
	law.ok("POST", "/offerings/"+offering+"/publish", nil)
	law.earns()
	m := p.managedListing(t, "pmlegal", []string{"property.view", "professionals.appoint"})
	manager := &member{p: p, token: m.mgrTok, base: "/api/v1/property-manager/professional-services/OWNER/" + m.mandateID}
	var asked string
	disclose := func() string {
		rows := list(manager.ok("GET", "/requests", nil))
		if len(rows) != 1 {
			t.Fatal("expected exactly one professional request")
		}
		asked = idIn(rows[0].(fields))
		r := manager.ok("GET", "/requests/"+asked, nil)
		if r["purpose"] != "Review the registered title" || r["offering_id"] != offering {
			t.Fatal("wrong request")
		}
		disclosure := law.ok("POST", "/requests/"+asked+"/conflicts", fields{"statement": "I searched my records and asked my colleagues about this matter.", "interests": []fields{{"code": "PRIOR_WORK", "detail": "We reviewed the title for a previous owner."}}})
		if disclosure["outcome"] != "WAIVER_REQUIRED" {
			t.Fatal("expected a waivable disclosure")
		}
		manager.refused(403, "STEP_UP_REQUIRED", "POST", "/requests/"+asked+"/conflict/waive", fields{"digest": disclosure["digest"], "name": "Synthetic reviewer"})
		return ""
	}
	quote := func() string {
		if manager.ok("GET", "/requests/"+asked+"/conflict", nil)["outcome"] != "WAIVED" {
			t.Fatal("waiver was not recorded")
		}
		offer := law.offer(asked, 5000000)
		manager.refused(404, "", "POST", "/quotes/"+idIn(offer)+"/accept", accepts(offer))
		manager.refused(403, "", "POST", "/requests", fields{"offering_id": offering, "service": "TITLE_SEARCH", "property_ref": ids.New()})
		return ""
	}
	owner := &member{p: p, token: m.tok, base: "/api/v1/owner/professional-services"}
	scope := "?manager_assignment_id=" + m.assignmentID
	var active, survey, chargeID string
	appoint := func() string {
		requests := list(owner.ok("GET", "/requests"+scope, nil))
		if len(requests) != 3 {
			t.Fatalf("expected three assigned enquiries, got %d", len(requests))
		}
		latest := idIn(requests[0].(fields))
		if latest == asked || requests[0].(fields)["purpose"] != "Search the final title entry" {
			t.Fatal("wrong assigned request")
		}
		owner.refused(404, "", "GET", "/requests/"+latest, nil)
		owner.refused(404, "", "GET", "/requests/"+latest+"?manager_assignment_id="+ids.New().String(), nil)
		manager.refused(400, "", "GET", "/requests"+scope, nil)
		offer := law.quote(latest, 5000000)
		detail := owner.ok("GET", "/requests/"+latest+scope, nil)
		quotes := detail["quotes"].([]any)
		if len(quotes) != 1 || idIn(quotes[0].(fields)) != idIn(offer) {
			t.Fatal("principal did not see the correct quote")
		}
		route := "/quotes/" + idIn(offer) + "/accept"
		manager.refused(404, "", "POST", route, accepts(offer))
		bad := accepts(offer)
		bad["digest"] = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		owner.refused(409, "QUOTE_CHANGED", "POST", route+scope, bad)
		made := owner.ok("POST", route+scope, accepts(offer))
		if made["party_domain"] != "individual-owner" || made["party_id"] != m.ownerID.String() || made["property_ref"] != m.propertyID.String() || made["origin_id"] != m.mandateID {
			t.Fatal("invalid principal, property or mandate")
		}
		active = law.begins(made)
		if manager.ok("GET", "/mandates/"+active, nil)["state"] != "ACTIVE" {
			t.Fatal("delegated engagement unavailable")
		}
		booking := law.ok("POST", "/bookings", fields{"mandate_id": active, "kind": "CONSULTATION", "mode": "REMOTE", "title": "Review title search", "local_start": time.Now().UTC().AddDate(0, 0, 3).Format(time.DateOnly) + "T14:00", "timezone": "Africa/Lagos", "minutes": 30})
		manager.refused(403, "", "POST", "/bookings/"+idIn(booking)+"/answer", fields{"version": booking["version"], "state": "CONFIRMED", "allows_access": true, "scope": "all rooms"})
		documents := law.ok("POST", "/mandates/"+active+"/evidence/requests", fields{"from": "CLIENT", "items": []fields{{"category": "SURVEY", "label": "Original survey", "confidentiality": "STANDARD", "required": true}}})
		survey = idIn(list(documents)[0].(fields))
		law.ok("POST", "/mandates/"+active+"/questions", fields{"question": "Is this the registered property?"})
		return ""
	}
	deliver := func() string {
		law.report(active, "TITLE_REPORT", "TITLE_SEARCH", fields{"case_id": law.title(active)}, survey)
		_, charge := law.invoice(active, 5000000)
		chargeID = idIn(charge)
		owner.ok("GET", "/charges/"+idIn(charge), nil)
		manager.refused(404, "", "POST", "/charges/"+idIn(charge)+"/answer", fields{"digest": charge["digest"], "approve": true})
		return ""
	}
	complaint := func(state string) fields {
		rows := list(manager.ok("GET", "/complaints", nil))
		if len(rows) != 1 || rows[0].(fields)["state"] != state {
			t.Fatalf("expected one %s complaint", state)
		}
		return rows[0].(fields)
	}
	answer := func() string {
		x := complaint("OPEN")
		if docs, ok := x["evidence_ids"].([]any); !ok || len(docs) != 1 || docs[0] != survey {
			t.Fatal("complaint evidence did not match the survey")
		}
		owner.refused(404, "", "POST", "/complaints/"+idIn(x)+"/settle", fields{"version": x["version"], "action": "WITHDRAW", "note": "not my complaint"})
		law.ok("POST", "/complaints/"+idIn(x)+"/respond", fields{"version": x["version"], "response": "The invitation was sent on the agreed day.", "proposal": "We can send another invitation."})
		return ""
	}
	// Reviewers use the internal decision channel. The manager only sees the result.
	decide := func(kind string, x fields, outcome string) {
		reviewer := serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: ids.New()}
		mustStatus(t, p.signedCall(platform.AdminService, platform.ProfessionalServicesService, reviewer, "POST", "/internal/v1/professionals/quality/decisions", fields{"subject_type": kind, "subject_id": x["id"], "subject_version": x["version"], "outcome": outcome, "reason": "Decided after reading both statements in full.", "decision_reference": ids.New().String()}, ids.New().String()), 201)
	}
	dismiss := func() string {
		decide("COMPLAINT", complaint("ESCALATED"), "DISMISSED")
		return ""
	}
	appeal := func() string {
		x := complaint("DISMISSED")
		if x["appeal_state"] != "OPEN" {
			t.Fatal("missing appeal")
		}
		reviewer := serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: ids.New()}
		rows := list(dataMap(t, p.signedCall(platform.AdminService, platform.ProfessionalServicesService, reviewer, "GET", "/internal/v1/professionals/quality/challenges?state=OPEN", nil, ""), 200))
		if len(rows) != 1 || rows[0].(fields)["subject_id"] != x["id"] {
			t.Fatal("wrong review subject")
		}
		decide("CHALLENGE", rows[0].(fields), "UPHELD")
		if complaint("UPHELD")["appeal_state"] != "UPHELD" {
			t.Fatal("incorrect appeal outcome")
		}
		return ""
	}
	safety := func() string {
		inspector := p.expert("inspector@manager.cross")
		inspector.qualify("INSPECTOR")
		listing := inspector.draft("BUILDING_INSPECTION")
		inspector.ok("POST", "/offerings/"+listing+"/publish", nil)
		inspector.earns()
		requested := manager.request(listing, "BUILDING_INSPECTION", "MANAGER", nil)
		offered := inspector.quote(requested, 5000000)
		inspection := inspector.begins(owner.ok("POST", "/quotes/"+idIn(offered)+"/accept"+scope, accepts(offered)))
		var tpl string
		for _, raw := range list(inspector.ok("GET", "/case-templates?kind=INSPECTION&page_size=50", nil)) {
			if raw.(fields)["code"] == "PRE_PURCHASE" {
				tpl = idIn(raw.(fields))
			}
		}
		if tpl == "" {
			t.Fatal("missing inspection template")
		}
		k := idIn(inspector.ok("POST", "/mandates/"+inspection+"/cases/inspection", fields{"title": "Case for BUILDING_INSPECTION", "service": "BUILDING_INSPECTION", "data": fields{"type": "PRE_PURCHASE", "inspected_on": time.Now().UTC().Format(time.DateOnly)}, "template_id": tpl}))
		inspector.ok("POST", "/cases/"+k+"/defects", fields{"data": fields{"title": "Live wire", "location": "Kitchen", "detail": "Bare live wire beside the sink.", "severity": "CRITICAL", "priority": "URGENT", "responsible": "OWNER", "immediate_danger": true, "advice": "Keep out until a qualified electrician has made the kitchen safe."}})
		return ""
	}
	runWithCounterparties(t, p.platformEnv, m.mgrEmail, addr, "professional-browser.mjs", []counterparty{{"disclose", disclose}, {"quote", quote}, {"appoint", appoint}, {"deliver", deliver}, {"answer", answer}, {"dismiss", dismiss}, {"appeal", appeal}, {"safety", safety}}, "PM_TEST_PROPERTY="+m.propertyID.String())
	dispute := "/charges/" + chargeID + "/dispute"
	if owner.ok("GET", "/charges/"+chargeID, nil)["disputed_by_manager"] != true {
		t.Fatal("missing delegated dispute")
	}
	owner.ok("POST", dispute, fields{"reason": "Owner reviewed and contests the invoice", "open": true})
	for _, open := range []bool{false, true} {
		manager.refused(403, "PRINCIPAL_DISPUTE", "POST", dispute, fields{"reason": "Attempt to change the owner dispute", "open": open})
	}
	r := manager.ok("GET", "/requests/"+asked, nil)
	q := r["quotes"].([]any)
	if len(q) != 1 || q[0].(fields)["state"] != "DECLINED" {
		t.Fatal("quote was not declined")
	}
	mustStatus(t, p.asUser(m.tok, "POST", "/api/v1/owner/manager-assignments/"+m.assignmentID+"/revoke", fields{"reason_code": "OWNER_DECISION"}, ids.New().String()), 200)
	// A delayed projection must never leave a window for private file access.
	manager.refused(403, "", "GET", "/requests/"+asked, nil)
	manager.refused(403, "", "GET", "/mandates/"+active, nil)
	owner.ok("GET", "/mandates/"+active, nil)
	manager.refused(403, "", "POST", "/evidence/"+ids.New().String()+"/download", fields{})
	manager.refused(403, "", "POST", "/files/"+ids.New().String()+"/complete", fields{})
}
