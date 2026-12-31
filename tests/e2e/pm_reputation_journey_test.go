package e2e

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// TestPMJ16ReportReviewComplaintAppealRealProcess certifies J16 with real
// processes (gateway, Business, PM, admin-service, verification, media,
// notification, JetStream): a manager with a published profile submits a
// report before its deadline; the organisation reads and escalates it in the
// Business app and the manager sees the escalation; the organisation's
// verified rating counts on the profile; its complaint becomes an admin-service
// case decided by a reviewer and a distinct supervisor (TOTP), which
// restricts the profile in PM; the manager appeals once, admin-service
// overturns, and the profile is reinstated.
func TestPMJ16ReportReviewComplaintAppealRealProcess(t *testing.T) {
	exerciseManagerComplaint(t, false)
}

func TestPropertyManagerAppealBrowserRealProcess(t *testing.T) {
	if os.Getenv("CF_E2E_PM_BROWSER") != "1" || !consolidatePropertyOperations() {
		t.Skip("requires built PM web, local Chromium and consolidated process fixture")
	}
	if only := os.Getenv("CF_E2E_PM_SUITE"); only != "" && only != "appeal-browser.mjs" {
		t.Skip("different browser scenario")
	}
	exerciseManagerComplaint(t, true)
}

func exerciseManagerComplaint(t *testing.T, browser bool) {
	p := startCrossPlatform(t)
	b := onboardBusiness(t, p)
	b.supplyBusiness()
	const email = "j16@manager.cross"
	m := delegateToManager(t, p, b, email, []string{"listings:read", "maintenance:write"})
	pm := func(method, path string, body any) response {
		return p.as(m.tok, method, "/api/v1/property-manager"+path, body)
	}
	data := func(r response, status int) map[string]any {
		t.Helper()
		mustStatus(t, r, status)
		var out map[string]any
		r.data(t, &out)
		return out
	}

	// A published profile (verified identity, package, price book, area).
	doc := p.platformEnv.upload(t, m.tok, "VERIFICATION_DOCUMENT", "application/pdf", "NATIONAL_ID", pdf("manager identity"))
	vc := data(pm("POST", "/verification-cases", map[string]any{"verification_type": "IDENTITY"}), 201)
	vid := vc["id"].(string)
	data(pm("POST", "/verification-cases/"+vid+"/evidence", map[string]any{"media_id": doc, "evidence_type": "ID_DOCUMENT_FRONT"}), 201)
	data(pm("POST", "/verification-cases/"+vid+"/submit", map[string]any{"version": data(pm("GET", "/verification-cases/"+vid, nil), 200)["version"]}), 200)
	eventually(t, 60*time.Second, "manager identity VERIFIED", func() bool {
		return data(pm("GET", "/verification-cases/"+vid, nil), 200)["status"] == "VERIFIED"
	})
	data(pm("PATCH", "/profile", map[string]any{"display_name": "Reputation Managers", "languages": []string{"en"}}), 200)
	pkg := data(pm("POST", "/packages", map[string]any{"key": "LONG_LET", "name": "Long-let management", "service_code": "LONG_LET_MANAGEMENT", "property_category": "RESIDENTIAL"}), 201)["id"].(string)
	data(pm("POST", "/packages/"+pkg+"/publish", nil), 200)
	data(pm("POST", "/capacity-rules", map[string]any{"service_code": "LONG_LET_MANAGEMENT", "property_category": "RESIDENTIAL", "region_code": "NG-LA", "max_units": 20}), 201)
	book := data(pm("POST", "/price-books", map[string]any{"package_id": pkg, "region_code": "NG-LA", "rule": map[string]any{"model": "FIXED_PER_UNIT", "currency": "NGN", "interval": "MONTHLY", "unit_amount_minor": 5000000}}), 201)["id"].(string)
	data(pm("POST", "/price-books/"+book+"/publish", nil), 200)
	data(pm("POST", "/service-areas", map[string]any{"region_code": "NG-LA"}), 201)
	prof := data(pm("GET", "/profile", nil), 200)
	data(pm("POST", "/profile/publish", map[string]any{"consent": true, "version": prof["version"]}), 200)
	profileState := func() string { return data(pm("GET", "/profile", nil), 200)["state"].(string) }
	if s := profileState(); s != "PUBLISHED" {
		t.Fatalf("profile %s", s)
	}

	// A report submitted before its deadline; the organisation escalates it.
	now := time.Now().UTC()
	rep := data(pm("POST", "/reports", map[string]any{"mandate_source": "BUSINESS", "mandate_id": m.mandate, "kind": "MONTHLY", "window_start": now.Add(-30 * 24 * time.Hour),
		"window_end": now, "due_at": now.Add(24 * time.Hour), "summary": "Monthly operations report"}), 201)
	rid := rep["id"].(string)
	data(pm("POST", "/reports/"+rid+"/submit", map[string]any{"version": rep["version"]}), 200)
	if r := b.must(b.owner, "GET", "/manager-reports?property_id="+b.property.String(), nil, 200); !strings.Contains(string(r.body), rid) {
		t.Fatalf("the organisation reads the submitted report: %s", r.body)
	}
	b.must(b.owner, "POST", "/manager-reports/"+rid+"/comments", map[string]any{"property_id": b.property, "kind": "ESCALATION", "body": "The broken gate lock is still not fixed"}, 201)
	if got := data(pm("GET", "/reports/"+rid, nil), 200); got["state"] != "ESCALATED" || len(got["comments"].([]any)) != 1 {
		t.Fatalf("the manager sees the escalation: %v", got)
	}

	// The organisation's verified rating counts.
	b.must(b.owner, "POST", "/manager-assignments/"+m.assignment.ID.String()+"/rating", map[string]any{"score": 2, "comment": "Slow on repairs"}, 201)
	if ratings := data(pm("GET", "/ratings", nil), 200); ratings["published_count"] != float64(1) {
		t.Fatalf("verified rating: %v", ratings)
	}

	// Complaint -> admin-service case -> reviewer proposes, supervisor decides (TOTP).
	b.must(b.owner, "POST", "/manager-assignments/"+m.assignment.ID.String()+"/complaints", map[string]any{"category": "SERVICE_QUALITY", "description": "Repeatedly missed agreed inspections"}, 201)
	reviewer, _ := p.domainUser(platform.DomainAdmin, "reviewer@admin.cross")
	supervisor, _ := p.domainUser(platform.DomainAdmin, "supervisor@admin.cross")
	supMFA := p.adminMFA(supervisor)
	decide := func(kind, outcome string) {
		t.Helper()
		var caseID string
		eventually(t, 60*time.Second, kind+" case raised in admin-service", func() bool {
			var list struct {
				Items []struct {
					ID    string `json:"id"`
					State string `json:"state"`
				} `json:"items"`
			}
			mustStatus(t, adminRequest(t, p.gateway, reviewer, "GET", "/cases?kind="+kind+"&state=OPEN", nil, "", ""), 200).data(t, &list)
			if len(list.Items) > 0 {
				caseID = list.Items[0].ID
			}
			return caseID != ""
		})
		mustStatus(t, adminRequest(t, p.gateway, reviewer, "POST", "/cases/"+caseID+"/claim", map[string]any{}, "", ids.New().String()), 200)
		mustStatus(t, adminRequest(t, p.gateway, reviewer, "POST", "/cases/"+caseID+"/propose", map[string]any{"outcome": outcome, "rationale": "Evidence reviewed: " + outcome}, "", ids.New().String()), 200)
		mustStatus(t, adminRequest(t, p.gateway, supervisor, "POST", "/cases/"+caseID+"/decide", map[string]any{"rationale": "Decided: " + outcome}, supMFA.code(t), ids.New().String()), 200)
	}
	decide("MANAGER_COMPLAINT", "UPHELD_RESTRICT")
	eventually(t, 60*time.Second, "profile restricted by the admin decision", func() bool { return profileState() == "RESTRICTED" })

	// One appeal; admin-service overturns; the profile is reinstated.
	var complaints struct {
		Items []map[string]any `json:"items"`
	}
	mustStatus(t, pm("GET", "/complaints", nil), 200).data(t, &complaints)
	if len(complaints.Items) != 1 || complaints.Items[0]["state"] != "UPHELD" {
		t.Fatalf("complaint %v", complaints.Items)
	}
	decideAppeal := func() string {
		var current struct{ Items []map[string]any }
		mustStatus(t, pm("GET", "/complaints", nil), 200).data(t, &current)
		if len(current.Items) != 1 || current.Items[0]["state"] != "APPEALED" || current.Items[0]["id"] != complaints.Items[0]["id"] {
			t.Fatal("missing appeal against the original complaint")
		}
		if r := pm("POST", "/complaints/"+complaints.Items[0]["id"].(string)+"/appeal", map[string]any{"note": "Again"}); r.status != 409 {
			t.Fatalf("a second appeal: %d %s", r.status, r.body)
		}
		decide("APPEAL", "OVERTURNED")
		// Lifting the restriction pauses the profile; the manager publishes again
		// (consent and verification are re-checked at publication).
		eventually(t, 60*time.Second, "restriction lifted after the overturned appeal", func() bool { return profileState() == "PAUSED" })

		return ""
	}
	if browser {
		runWithCounterparties(t, p.platformEnv, email, freeAddr(t), "appeal-browser.mjs", []counterparty{{"review", decideAppeal}})
	} else {
		data(pm("POST", "/complaints/"+complaints.Items[0]["id"].(string)+"/appeal", map[string]any{"note": "Inspections were rescheduled at the organisation's request"}), 200)

		decideAppeal()
		prof = data(pm("GET", "/profile", nil), 200)
		data(pm("POST", "/profile/publish", map[string]any{"consent": true, "version": prof["version"]}), 200)

	}
	if s := profileState(); s != "PUBLISHED" {
		t.Fatalf("reinstated profile %s", s)
	}
}
