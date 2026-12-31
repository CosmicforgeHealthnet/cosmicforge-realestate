package e2e

import (
	"bytes"
	"os"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

// TestPMJ13ShortletStayTurnoverDamageReportRealProcess certifies J13 with
// real processes (Owner source): a Marketplace guest books the owner's
// short-let; the manager checks the guest in and out and schedules the
// turnover by delegated command under the owner's short-let policy; the
// manager records the damage found at turnover as an incident with photo
// evidence checked at the real Media service; the manager's booking report
// is submitted and the owner reads it in the owner app. Payment is
// OFF_PLATFORM here (no Payment readback is claimed).
func TestPMJ13ShortletStayTurnoverDamageReportRealProcess(t *testing.T) {
	exercisePMStay(t, false)
}

func TestPropertyManagerStayBrowserRealProcess(t *testing.T) {
	if os.Getenv("CF_E2E_PM_BROWSER") != "1" || !consolidatePropertyOperations() {
		t.Skip("requires built PM web, local Chromium and consolidated process fixture")
	}
	if only := os.Getenv("CF_E2E_PM_SUITE"); only != "" && only != "stay-browser.mjs" {
		t.Skip("different browser scenario")
	}
	exercisePMStay(t, true)
}

func exercisePMStay(t *testing.T, browser bool) {
	addr, origin := "", ""
	if browser {
		addr = freeAddr(t)
		origin = "http://" + addr
	}
	p := startOwnerWithBrowser(t, nil, true, true, false, false, origin)
	m := p.managedListingOf(t, "j13", "SHORT_LET", []string{"property.view", "shortlet.manage", "shortlet.bookings"}, 0)
	tok := m.tok
	committed := func(action string, payload map[string]any) map[string]any {
		t.Helper()
		rc := p.pmCommand(t, m, action, payload, "")
		if rc["state"] != "COMMITTED" {
			t.Fatalf("%s was not committed by the owner: %v", action, rc)
		}
		res, _ := rc["result"].(map[string]any)
		return res
	}
	listing := m.listingID.String()
	p.checked(p.ifMatch(tok, "PUT", "/api/v1/owner/listings/"+listing+"/shortlet/settings", 0, map[string]any{"max_guests": 2, "min_nights": 1, "max_nights": 30,
		"check_in_time": "00:00", "check_out_time": "11:00", "instant_book": true, "guest_verification_required": false, "payment_collection": "OFF_PLATFORM",
		"cancellation_policy": "MODERATE", "turnover_buffer_days": 1}), 200)

	// A Marketplace guest books (dates follow the property's calendar).
	guest := serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: ids.New()}
	now := p.propertyLocalNow(tok, m.propertyID)
	booking := p.checked(p.actor(platform.MarketplaceService, guest, "POST", "/customer-shortlet-bookings", map[string]any{"listing_id": m.listingID,
		"check_in": now.Format(time.DateOnly), "check_out": now.AddDate(0, 0, 1).Format(time.DateOnly), "guests": 1,
		"guest_list": []map[string]any{{"display_name": "TEST guest", "primary": true}}}), 201)
	bid := idOf(booking)

	// The manager runs the stay by command (check-out schedules the standard
	// turnover jobs; the manager adds a restock job).
	if browser {
		attempt := func(version any, ref string) map[string]any {
			return p.pmCommand(t, m, "SHORTLET_TURNOVER", map[string]any{"booking_id": bid, "job_type": "RESTOCK", "assignee_type": "MANAGER", "assignee_ref_id": ref, "version": version, "scheduled_for": time.Now().UTC().Add(time.Hour)}, "")
		}
		if wrong := attempt(versionOf(booking), ids.New().String()); wrong["state"] != "DENIED" {
			t.Fatal("unrelated assignment accepted", wrong["state"], wrong["reason_code"])
		}
		if stale := attempt(versionOf(booking)+1, m.assignmentID); stale["state"] != "CONFLICT" || stale["reason_code"] != "VERSION_CONFLICT" {
			t.Fatal("changed booking accepted", stale["state"], stale["reason_code"])
		}
		runWithCounterparties(t, p, m.mgrEmail, addr, "stay-browser.mjs", nil, "PM_TEST_PROPERTY="+m.propertyID.String())
		for _, action := range []string{"SHORTLET_CHECK_IN", "SHORTLET_CHECK_OUT", "SHORTLET_TURNOVER"} {
			history := firstItem(t, p.asUser(m.mgrTok, "GET", "/api/v1/property-manager/delegated-commands?action="+action+"&workspace=PERSONAL", nil, ""))
			if history == nil || history["state"] != "COMMITTED" || history["property_id"] != m.propertyID.String() {
				t.Fatal("missing stay confirmation", action)
			}
		}
	} else {
		in := committed("SHORTLET_CHECK_IN", map[string]any{"booking_id": bid, "version": versionOf(booking)})
		out := committed("SHORTLET_CHECK_OUT", map[string]any{"booking_id": bid, "version": in["version"]})
		if out["status"] != "CHECKED_OUT" && out["status"] != "COMPLETED" {
			t.Fatalf("stay after the manager checked the guest out: %v", out["status"])
		}
		committed("SHORTLET_TURNOVER", map[string]any{"booking_id": bid, "job_type": "RESTOCK", "scheduled_for": time.Now().UTC().Add(time.Hour), "assignee_type": "MANAGER",
			"checklist": []string{"Replace towels", "Restock toiletries"}})
	}
	var jobs []map[string]any
	testkit.Eventually(t, 15*time.Second, func() bool {
		r := p.asUser(tok, "GET", "/api/v1/owner/listings/"+listing+"/shortlet/turnover", nil, "")
		if r.status != 200 {
			return false
		}
		r.data(t, &jobs)
		for _, j := range jobs {
			if j["job_type"] == "RESTOCK" {
				return j["booking_id"] == bid && j["assignee_type"] == "MANAGER" && j["assignee_ref_id"] == m.assignmentID
			}
		}
		return false
	}, "the manager's restock job never reached the owner")

	// Damage found at turnover: an incident with Media-checked evidence.
	var rid string
	if browser {
		incident := firstItem(t, p.asUser(m.mgrTok, "GET", "/api/v1/property-manager/insurance-incidents", nil, ""))
		if incident == nil || incident["mandate_id"] != m.mandateID || incident["incident_type"] != "ACCIDENTAL_DAMAGE" || len(incident["evidence_media"].([]any)) != 1 {
			t.Fatal("missing incident photo")
		}
		report := firstItem(t, p.asUser(m.mgrTok, "GET", "/api/v1/property-manager/reports?mandate_id="+m.mandateID, nil, ""))
		if report == nil || report["kind"] != "BOOKING" || report["state"] != "SUBMITTED" {
			t.Fatal("missing stay report")
		}
		rid = report["id"].(string)
	} else {
		jpeg := func(s string) []byte { return append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, bytes.Repeat([]byte(s), 300)...) }
		photo := p.upload(t, m.mgrTok, "IMAGE", "image/jpeg", "", jpeg("broken lamp "))
		incident := dataMap(t, p.asUser(m.mgrTok, "POST", "/api/v1/property-manager/insurance-incidents", map[string]any{"mandate_source": "OWNER", "mandate_id": m.mandateID,
			"incident_type": "ACCIDENTAL_DAMAGE", "occurred_at": time.Now().UTC().Add(-time.Hour), "description": "Broken floor lamp found at turnover", "evidence_media": []any{photo}}, ids.New().String()), 201)
		if incident["state"] != "REPORTED" {
			t.Fatalf("incident %v", incident)
		}

		// The booking report reaches the owner.
		rep := dataMap(t, p.asUser(m.mgrTok, "POST", "/api/v1/property-manager/reports", map[string]any{"mandate_source": "OWNER", "mandate_id": m.mandateID, "kind": "BOOKING",
			"window_start": time.Now().UTC().Add(-48 * time.Hour), "window_end": time.Now().UTC(), "summary": "One stay; damage recorded at turnover"}, ids.New().String()), 201)
		rid = rep["id"].(string)
		dataMap(t, p.asUser(m.mgrTok, "POST", "/api/v1/property-manager/reports/"+rid+"/submit", map[string]any{"version": rep["version"]}, ids.New().String()), 200)
	}
	if got := p.checked(p.asUser(tok, "GET", "/api/v1/owner/properties/"+m.propertyID.String()+"/manager-reports/"+rid, nil, ""), 200); got["state"] != "SUBMITTED" {
		t.Fatalf("booking report read by the owner: %v", got["state"])
	}
}
