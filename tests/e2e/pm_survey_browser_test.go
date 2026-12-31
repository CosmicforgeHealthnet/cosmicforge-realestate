package e2e

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

func TestPropertyManagerSurveyBrowserRealProcess(t *testing.T) {
	if os.Getenv("CF_E2E_PM_BROWSER") != "1" || !consolidatePropertyOperations() {
		t.Skip("requires built PM web, local Chromium and consolidated process fixture")
	}
	if only := os.Getenv("CF_E2E_PM_SUITE"); only != "" && only != "survey-browser.mjs" {
		t.Skip("different browser scenario")
	}
	p := startOwnerPlatformWith(t, nil, true, true)
	m := p.managedListing(t, "pmvisit", []string{"property.view", "property.edit", "professionals.appoint", "maintenance.request"})
	owner := func(method, path string, body any) map[string]any {
		return p.checked(p.asUser(m.tok, method, "/api/v1/owner"+path, body, ids.New().String()), 200)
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

	fit := func() string {
		const action = "COMMERCIAL_FIT_OUT"
		const stage = "fit-out"
		var pending map[string]any
		testkit.Eventually(t, 30*time.Second, func() bool {
			var list []map[string]any
			p.asUser(m.tok, "GET", "/api/v1/owner/manager-approval-requests?property_id="+m.propertyID.String(), nil, "").data(t, &list)
			for _, a := range list {
				if a["action"] == action && a["state"] == "PENDING" {
					pending = a
				}
			}
			return pending != nil
		}, "owner approval missing for %s", stage)
		terms := pending["payload"].(map[string]any)

		if terms["scope"] != "Partition walls and new lighting" {
			t.Fatal("incorrect fit-out scope")
		}
		id := idOf(pending)
		p.checked(p.asUser(m.tok, "POST", "/api/v1/owner/manager-approval-requests/"+id+"/decision", map[string]any{"decision": "APPROVE", "version": pending["version"]}, ids.New().String()), 200)
		testkit.Eventually(t, 30*time.Second, func() bool {
			return dataMap(t, p.asUser(m.mgrTok, "GET", "/api/v1/property-manager/approval-requests/"+id, nil, ""), 200)["state"] == "APPROVED"
		}, "missing approval readback")
		return ""
	}

	var apptID string
	var eng, cur map[string]any
	read := func(state string) string {
		var result struct {
			Items []map[string]any `json:"items"`
		}
		p.asUser(m.mgrTok, "GET", "/api/v1/property-manager/professional-appointments?mandate_source=OWNER&mandate_id="+m.mandateID, nil, "").data(t, &result)
		if len(result.Items) != 1 || result.Items[0]["status"] != state || result.Items[0]["scope"] != "Boundary survey after the encroachment report" {
			t.Fatal("missing or mismatched survey in", state)
		}
		a := result.Items[0]
		if a["access_granted"] != false || a["room_open"] != false {
			t.Fatal("land visit has sale room access")
		}
		for _, key := range []string{"findings", "report_media_id", "professional_ref", "owner_account_id", "conflict_note", "payment_intent_ref"} {
			if _, ok := a[key]; ok {
				t.Fatal("private survey detail shared", key)
			}
		}
		if state == "ACCEPTED" {
			raw, _ := json.Marshal(a)
			if a["report_submitted_at"] == nil || strings.Contains(string(raw), "Eastern fence crosses") {
				t.Fatal("report projection")
			}
		}
		return idOf(a)
	}
	quote := func() string {
		var obs []map[string]any
		p.asUser(m.tok, "GET", "/api/v1/owner/properties/"+m.propertyID.String()+"/observations", nil, "").data(t, &obs)
		if len(obs) != 3 {
			t.Fatal("expected land observation, issue and approved fit out")
		}
		apptID = read("REQUESTED")
		testkit.Eventually(t, 45*time.Second, func() bool {
			eng = firstItem(t, p.asUser(proTok, "GET", base+"/owner-engagements", nil, ""))
			return eng != nil && eng["owner_appointment_id"] == apptID
		}, "the appointment never reached professional-services-service")
		dataMap(t, p.asUser(proTok, "POST", base+"/owner-engagements/"+eng["id"].(string)+"/updates", map[string]any{"type": "QUOTE", "quote_amount_minor": 15000000,
			"quote_valid_until": time.Now().UTC().Add(72 * time.Hour)}, ids.New().String()), 201)

		testkit.Eventually(t, 45*time.Second, func() bool {
			cur = owner("GET", "/professional-appointments/"+apptID, nil)
			return cur["status"] == "QUOTING"
		}, "the quote never reached the owner")

		read("QUOTING")
		return ""
	}
	appoint := func() string {
		p.checked(p.ifMatch(m.tok, "PATCH", "/api/v1/owner/professional-appointments/"+apptID, int64(cur["version"].(float64)), map[string]any{"action": "APPOINT", "fee_collection": "OFF_PLATFORM"}), 200)
		cur = owner("GET", "/professional-appointments/"+apptID, nil)

		if cur["status"] != "APPOINTED" {
			t.Fatalf("appointment %v", cur["status"])
		}

		read("APPOINTED")
		return ""
	}
	report := func() string {
		p.personalSurveyReport(t, m.tok, surveySubject{property: m.propertyID.String()}, apptID, eng["id"].(string), proTok, idleTok, proID)
		read("ACCEPTED")
		return ""
	}
	runWithCounterparties(t, p, m.mgrEmail, freeAddr(t), "survey-browser.mjs", []counterparty{{"fit", fit}, {"quote", quote}, {"appoint", appoint}, {"report", report}}, "PM_TEST_PROPERTY="+m.propertyID.String())
}
