package e2e

import (
	"os"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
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
	p := startCrossPlatform(t)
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
	runWithCounterparties(t, p.platformEnv, m.mgrEmail, freeAddr(t), "professional-browser.mjs", []counterparty{{"disclose", disclose}, {"quote", quote}}, "PM_TEST_PROPERTY="+m.propertyID.String())
	r := manager.ok("GET", "/requests/"+asked, nil)
	q := r["quotes"].([]any)
	if len(q) != 1 || q[0].(fields)["state"] != "DECLINED" {
		t.Fatal("quote was not declined")
	}
	mustStatus(t, p.asUser(m.tok, "POST", "/api/v1/owner/manager-assignments/"+m.assignmentID+"/revoke", fields{"reason_code": "OWNER_DECISION"}, ids.New().String()), 200)
	// A delayed projection must never leave a window for private file access.
	manager.refused(403, "", "GET", "/requests/"+asked, nil)
	manager.refused(403, "", "POST", "/evidence/"+ids.New().String()+"/download", fields{})
	manager.refused(403, "", "POST", "/files/"+ids.New().String()+"/complete", fields{})
}
