package e2e

import (
	"bytes"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

// TestPMJ10MaintenanceArtisanQuoteApprovalCompletionRealProcess certifies J10
// with real processes (owner, property-manager, artisan-service, one broker):
// the manager reports maintenance by delegated command and the owner triages
// it; the manager requests platform quotes by command and the request reaches
// the real artisan-service; an artisan quotes and the quote reaches the owner;
// the manager approves it within the owner's spend limit by command (a quote
// above the limit would need the owner); the artisan's job events move the
// owner's job, with completion photos the artisan uploaded to Media and
// shared with the owner service; the manager sends it back for rework by
// command, the artisan resubmits, and the manager accepts the completion by
// command: the owner's record is COMPLETED with the quoted warranty. Payment is OFF_PLATFORM here:
// no Payment readback is claimed (Payment port, S15-03/04).
func TestPMJ10MaintenanceArtisanQuoteApprovalCompletionRealProcess(t *testing.T) {
	p := startOwnerPlatformWith(t, nil, true, true)
	m := p.managedListing(t, "j10", []string{"property.view", "maintenance.request", "maintenance.approve"}, 5000000)
	artTok, artID := p.domainAccount(platform.DomainArtisan, "j10-"+ids.New().String()[24:]+"@artisan.e2e")
	committed := func(action string, payload map[string]any) map[string]any {
		t.Helper()
		rc := p.pmCommand(t, m, action, payload, "")
		if rc["state"] != "COMMITTED" {
			t.Fatalf("%s was not committed by the owner: %v", action, rc)
		}
		res, _ := rc["result"].(map[string]any)
		return res
	}

	created := committed("MAINTENANCE_CREATE", map[string]any{"title": "Leaking kitchen pipe", "description": "Water under the sink", "category": "PLUMBING", "priority": "HIGH"})
	rid := created["id"].(string)
	mr := dataMap(t, p.asUser(m.tok, "GET", "/api/v1/owner/maintenance/"+rid, nil, ""), 200)
	dataMap(t, p.ifMatch(m.tok, "PATCH", "/api/v1/owner/maintenance/"+rid, versionOf(mr), map[string]any{"priority": "HIGH", "responsibility": "OWNER", "budget_minor": 5000000}), 200)
	committed("MAINTENANCE_QUOTE_REQUEST", map[string]any{"request_id": rid, "sourcing": "PLATFORM"})

	var work map[string]any
	testkit.Eventually(t, 45*time.Second, func() bool {
		work = firstItem(t, p.asUser(artTok, "GET", "/api/v1/artisan/owner-work-requests", nil, ""))
		return work != nil && work["owner_request_id"] == rid && work["accepting_quotes"] == true
	}, "the request never reached artisan-service")
	wid := work["id"].(string)
	dataMap(t, p.asUser(artTok, "POST", "/api/v1/artisan/owner-work-requests/"+wid+"/quotes", map[string]any{"scope": "Replace trap and seal", "amount_minor": 1500000,
		"currency": "NGN", "warranty_days": 90, "valid_until": time.Now().UTC().Add(72 * time.Hour)}, ids.New().String()), 201)
	var quoteID string
	testkit.Eventually(t, 45*time.Second, func() bool {
		r := dataMap(t, p.asUser(m.tok, "GET", "/api/v1/owner/maintenance/"+rid, nil, ""), 200)
		quotes, _ := r["quotes"].([]any)
		if len(quotes) != 1 {
			return false
		}
		q := quotes[0].(map[string]any)
		quoteID = q["id"].(string)
		return q["provider_ref"] == artID.String() && r["status"] == "APPROVAL_PENDING"
	}, "the artisan's quote never reached the owner")

	// Within the owner's spend limit the manager approves.
	committed("MAINTENANCE_APPROVE", map[string]any{"request_id": rid, "decision": "APPROVE", "quote_id": quoteID, "payment_collection": "OFF_PLATFORM"})
	testkit.Eventually(t, 45*time.Second, func() bool {
		w := dataMap(t, p.asUser(artTok, "GET", "/api/v1/artisan/owner-work-requests/"+wid, nil, ""), 200)["work_request"].(map[string]any)
		return w["assigned_to_me"] == true && w["job_id"] != nil
	}, "the job never reached the artisan")
	event := func(kind string, media ...ids.ID) {
		t.Helper()
		body := map[string]any{"event_type": kind, "note": "J10 " + kind}
		if len(media) > 0 {
			body["evidence_media_ids"] = media
		}
		dataMap(t, p.asUser(artTok, "POST", "/api/v1/artisan/owner-work-requests/"+wid+"/job-events", body, ids.New().String()), 201)
	}
	status := func(want, msg string) {
		t.Helper()
		testkit.Eventually(t, 45*time.Second, func() bool {
			return dataMap(t, p.asUser(m.tok, "GET", "/api/v1/owner/maintenance/"+rid, nil, ""), 200)["status"] == want
		}, "%s", msg)
	}
	jpeg := func(s string) []byte { return append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, bytes.Repeat([]byte(s), 300)...) }
	event("ATTENDED")
	// The artisan's completion photo is its own file at Media, shared with the owner service.
	event("COMPLETION_SUBMITTED", p.upload(t, artTok, "IMAGE", "image/jpeg", "", jpeg("new trap fitted ")))
	status("COMPLETION_REVIEW", "the artisan's completion never reached the owner")

	// The manager sends it back; the artisan fixes it and resubmits.
	committed("MAINTENANCE_REWORK", map[string]any{"request_id": rid, "reason": "Still dripping at the joint"})
	event("PROGRESS")
	status("IN_PROGRESS", "the rework never reached the owner's job")
	event("COMPLETION_SUBMITTED", p.upload(t, artTok, "IMAGE", "image/jpeg", "", jpeg("joint resealed ")))
	status("COMPLETION_REVIEW", "the resubmitted completion never reached the owner")

	committed("MAINTENANCE_COMPLETE", map[string]any{"request_id": rid, "decision": "ACCEPT", "note": "Checked on site"})
	final := dataMap(t, p.asUser(m.tok, "GET", "/api/v1/owner/maintenance/"+rid, nil, ""), 200)
	if final["status"] != "COMPLETED" {
		t.Fatalf("the owner's record after the manager accepted: %v", final["status"])
	}
	if w, _ := final["warranty"].(map[string]any); w == nil || w["status"] != "ACTIVE" {
		t.Fatalf("the quoted warranty is active: %v", final["warranty"])
	}
}
