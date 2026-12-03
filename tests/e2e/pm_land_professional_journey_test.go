package e2e

import (
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

// TestPMJ11LandFitOutProfessionalRealProcess certifies J11 with real
// processes (gateway, owner, property-manager, professional-services,
// verification, media and notification services, one JetStream broker): the
// manager records a land inspection and an encroachment report at the
// owner (observations, never a boundary or title finding); a fit-out
// request is recorded only with the owner's approval of that exact request;
// the manager finds a professional whose credential the Verification
// Service verified, requests the appointment at the owner, and once the
// owner appoints the quoted professional, data-room access (sale due
// diligence only) is refused by the owner for this land appointment. An
// unverified professional is not found.
func TestPMJ11LandFitOutProfessionalRealProcess(t *testing.T) {
	p := startOwnerPlatformWith(t, nil, true, true)
	m := p.managedListing(t, "j11", []string{"property.view", "property.edit", "professionals.appoint", "maintenance.request"})
	committed := func(action string, payload map[string]any, approvalID string) map[string]any {
		t.Helper()
		rc := p.pmCommand(t, m, action, payload, approvalID)
		if rc["state"] != "COMMITTED" {
			t.Fatalf("%s was not committed by the owner: %v", action, rc)
		}
		res, _ := rc["result"].(map[string]any)
		return res
	}
	owner := func(method, path string, body any) map[string]any {
		return p.checked(p.asUser(m.tok, method, "/api/v1/owner"+path, body, ids.New().String()), 200)
	}

	// Land: an inspection and an issue report are observations.
	committed("LAND_INSPECT", map[string]any{"observations": "Fence intact on three sides; drainage channel clear"}, "")
	issue := committed("LAND_ISSUE_REPORT", map[string]any{"issue_type": "ENCROACHMENT", "description": "Neighbour's fence has moved about two metres onto the plot"}, "")
	if issue["kind"] != "LAND_ISSUE" || issue["note"] == "" {
		t.Fatalf("issue report %v", issue)
	}
	// Commercial fit-out: only with the owner's approval of the exact request.
	fit := p.pmApproved(t, m, "COMMERCIAL_FIT_OUT", map[string]any{"scope": "Partition walls and new lighting for the ground-floor shop"}, "Tenant fit-out request")
	if fit["kind"] != "FIT_OUT_REQUEST" || fit["status"] != "APPROVED" {
		t.Fatalf("fit-out %v", fit)
	}
	var observations []map[string]any
	p.asUser(m.tok, "GET", "/api/v1/owner/properties/"+m.propertyID.String()+"/observations", nil, "").data(t, &observations)
	if len(observations) != 3 {
		t.Fatalf("the owner sees the manager's observations: %v", observations)
	}

	// A verified professional is found; an unverified one is not.
	const base = "/api/v1/professional-services"
	proTok, proID := p.domainAccount(platform.DomainProfessionalServices, "surveyor-"+ids.New().String()[24:]+"@pro.e2e")
	idleTok, _ := p.domainAccount(platform.DomainProfessionalServices, "idle-"+ids.New().String()[24:]+"@pro.e2e")
	for _, tok := range []string{proTok, idleTok} {
		p.checked(p.asUser(tok, "PUT", base+"/profile", map[string]any{"profession": "SURVEYOR", "license_number": "SV-NG-" + ids.New().String()[30:]}, ids.New().String()), 200)
		p.checked(p.asUser(tok, "PUT", base+"/profile/listing", map[string]any{"display_name": "Surveyor " + ids.New().String()[30:], "regions": []string{"NG"}, "languages": []string{"en"}, "listed": true}, ids.New().String()), 200)
	}
	licence := p.upload(t, proTok, "VERIFICATION_DOCUMENT", "application/pdf", "PROFESSIONAL_LICENSE", pdf("surveyor licence"))
	if r := p.asUser(proTok, "POST", base+"/profile/verification", map[string]any{"media_id": licence}, ids.New().String()); r.status != 202 {
		t.Fatalf("verification %d %s", r.status, r.body)
	}
	testkit.Eventually(t, 60*time.Second, func() bool {
		r := p.asUser(proTok, "POST", base+"/profile/verification/refresh", nil, ids.New().String())
		var out struct {
			Profile struct {
				State string `json:"state"`
			} `json:"profile"`
		}
		r.data(t, &out)
		return out.Profile.State == "VERIFIED"
	}, "professional credential never VERIFIED by Verification")
	var found struct {
		Items []map[string]any `json:"items"`
	}
	p.checked(p.asUser(m.mgrTok, "GET", "/api/v1/property-manager/professionals?mandate_source=OWNER&mandate_id="+m.mandateID+"&profession=SURVEYOR&region=NG-LA", nil, ""), 200)
	p.asUser(m.mgrTok, "GET", "/api/v1/property-manager/professionals?mandate_source=OWNER&mandate_id="+m.mandateID+"&profession=SURVEYOR&region=NG-LA", nil, "").data(t, &found)
	if len(found.Items) != 1 || found.Items[0]["account_id"] != proID.String() {
		t.Fatalf("only the verified professional is found: %v", found.Items)
	}

	// The manager requests the appointment at the owner; the professional quotes.
	appt := committed("PROFESSIONAL_REQUEST", map[string]any{"purpose": "SURVEY", "scope": "Boundary survey after the encroachment report", "professional_ref": proID, "professional_label": "Verified surveyor"}, "")
	apptID := appt["id"].(string)
	var eng map[string]any
	testkit.Eventually(t, 45*time.Second, func() bool {
		eng = firstItem(t, p.asUser(proTok, "GET", base+"/owner-engagements", nil, ""))
		return eng != nil && eng["owner_appointment_id"] == apptID
	}, "the appointment never reached professional-services-service")
	dataMap(t, p.asUser(proTok, "POST", base+"/owner-engagements/"+eng["id"].(string)+"/updates", map[string]any{"type": "QUOTE", "quote_amount_minor": 15000000,
		"quote_valid_until": time.Now().UTC().Add(72 * time.Hour)}, ids.New().String()), 201)
	var cur map[string]any
	testkit.Eventually(t, 45*time.Second, func() bool {
		cur = owner("GET", "/professional-appointments/"+apptID, nil)
		return cur["status"] == "QUOTING"
	}, "the quote never reached the owner")
	p.checked(p.ifMatch(m.tok, "PATCH", "/api/v1/owner/professional-appointments/"+apptID, int64(cur["version"].(float64)), map[string]any{"action": "APPOINT", "fee_collection": "OFF_PLATFORM"}), 200)
	cur = owner("GET", "/professional-appointments/"+apptID, nil)

	if cur["status"] != "APPOINTED" {
		t.Fatalf("appointment %v", cur["status"])
	}
	// Data-room access is the owner's sale due-diligence control: for this
	// land appointment the owner refuses the manager's grant (the sale path is
	// certified by TestDelegatedDataRoomGrantAndRevokeForSaleDueDiligence).
	p.managerStepUp(t, m)
	if rc := p.pmCommand(t, m, "PROFESSIONAL_DATA_ROOM_GRANT", map[string]any{"appointment_id": apptID, "version": cur["version"], "categories": []string{"SURVEY"}, "expires_in_days": 7}, ""); rc["state"] != "DENIED" || rc["reason_code"] != "NO_SALE" {
		t.Fatalf("a data room outside sale due diligence: %v", rc)
	}
}
