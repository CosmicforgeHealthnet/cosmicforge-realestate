package e2e

import (
	"testing"
	"time"
)

// The matching company can accept its agent's exact proposal. A separate
// company cannot see it, and withdrawing the agency leaves the contract
// with the company. No charge is created or collected in this journey.
func TestPropertyManagerBusinessProfessionalPrincipalRealProcess(t *testing.T) {
	if !consolidatePropertyOperations() {
		t.Skip("requires consolidated company and manager sources")
	}
	p := startCrossPlatform(t)
	p.professionalFees()
	practice := p.expert("advice@managed-company.cross")
	practice.qualify("LAWYER")
	offering := practice.draft("TITLE_SEARCH")
	practice.ok("POST", "/offerings/"+offering+"/publish", nil)
	practice.earns()
	b := onboardBusiness(t, p)
	b.supplyBusiness()
	// A company role must never be accepted as external agency authority.
	b.must(b.owner, "POST", "/manager-assignments", fields{
		"scope_id": b.property, "kind": "PROPERTY_MANAGER", "title": "Refused company permission", "reason": "Check the limits on external appointments",
		"counterparty_reference": "property-manager-service:account:" + b.owner.org.String(),
		"ends_at":                time.Now().UTC().AddDate(0, 0, 10),
		"attributes":             fields{"capabilities": []string{"professional:write"}, "mandate_reference": "invalid-professional-grant"},
	}, 403)
	m := delegateToManager(t, p, b, "agent@managed-company.cross", []string{"professionals.appoint"})
	manager := &member{p: p, token: m.tok, base: "/api/v1/property-manager/professional-services/BUSINESS/" + m.mandate.String()}
	asked := manager.request(offering, "TITLE_SEARCH", "MANAGER", nil)
	proposal := practice.quote(asked, 5000000)
	scope := "?manager_assignment_id=" + m.assignment.ID.String()
	detail := "/requests/" + asked
	accept := "/quotes/" + idIn(proposal) + "/accept"
	const base = "/api/v1/business/professional-services"
	company := &member{p: p, token: b.owner.access, base: base}
	rival := onboardBusinessAs(t, p, "Other Suites", "RC7654321")
	other := &member{p: p, token: rival.owner.access, base: base}
	other.refused(404, "", "GET", detail+scope, nil)
	rival.stepUp(rival.owner)
	other.refused(404, "", "POST", accept+scope, accepts(proposal))
	company.refused(404, "", "GET", detail, nil)
	requests := list(company.ok("GET", "/requests"+scope, nil))
	if len(requests) != 1 || idIn(requests[0].(fields)) != asked {
		t.Fatal("incorrect company assignment")
	}
	if company.ok("GET", detail+scope, nil)["property_ref"] != b.property.String() {
		t.Fatal("incorrect company property")
	}
	b.stepUp(b.owner)
	contract := company.ok("POST", accept+scope, accepts(proposal))
	if contract["party_domain"] != "business-operations" || contract["party_org"] != b.owner.org.String() || contract["property_ref"] != b.property.String() || contract["origin_id"] != m.mandate.String() {
		t.Fatal("wrong contract party or mandate")
	}
	path := "/mandates/" + practice.begins(contract)
	other.refused(404, "", "GET", path, nil)
	if manager.ok("GET", path, nil)["state"] != "ACTIVE" {
		t.Fatal("no access to assigned engagement")
	}
	assignment := "/manager-assignments/" + m.assignment.ID.String()
	current := b.opsGet(assignment)
	b.must(b.owner, "POST", assignment+"/revoke", fields{"version": current.Version, "reason": "Company will continue directly"}, 200)
	manager.refused(403, "", "GET", path, nil)
	company.refused(403, "", "GET", detail+scope, nil)
	if company.ok("GET", path, nil)["state"] != "ACTIVE" {
		t.Fatal("company contract disappeared with agency")
	}
}
