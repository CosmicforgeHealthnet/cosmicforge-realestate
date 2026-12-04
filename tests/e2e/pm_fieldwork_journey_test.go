package e2e

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

// TestPMJ09InspectionEvidenceEmergencyAndOfflineRealProcess certifies J09
// with real processes (gateway, owner, property-manager, media with its dev
// scanner, verification, notification, one JetStream broker): the manager
// uploads photos to the real media-document-service and PM checks each
// reference there before citing it (the owner's private file is refused);
// a physical inspection on the manager's checklist records a failed item with
// that photo and is submitted for review; the emergency is raised at the
// owner as an EMERGENCY maintenance request through a delegated command and
// recorded as an insurance incident with verified evidence (no insurer
// outcome); offline field operations replay idempotently with receipts and a
// stale one becomes a reconciliation task the manager resolves.
func TestPMJ09InspectionEvidenceEmergencyAndOfflineRealProcess(t *testing.T) {
	p := startOwnerPlatformWith(t, nil, true, true)
	m := p.managedListing(t, "j09", []string{"property.view", "maintenance.request"})
	pm := func(method, path string, body any) response {
		return p.asUser(m.mgrTok, method, "/api/v1/property-manager"+path, body, ids.New().String())
	}
	jpeg := func(s string) []byte { return append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, bytes.Repeat([]byte(s), 300)...) }
	photo := p.upload(t, m.mgrTok, "IMAGE", "image/jpeg", "", jpeg("ceiling stain "))
	ownersPhoto := p.upload(t, m.tok, "IMAGE", "image/jpeg", "", jpeg("owner private "))

	// A physical inspection on the manager's own checklist.
	tpl := dataMap(t, pm("POST", "/inspection-templates", map[string]any{"key": "J09_ROUTINE", "name": "Routine inspection", "kind": "ROUTINE",
		"items": []map[string]any{{"key": "ceiling", "label": "Ceilings and roof leaks", "type": "PASS_FAIL", "required": true}}}), 201)
	task := dataMap(t, pm("POST", "/field-tasks", map[string]any{"mandate_source": "OWNER", "mandate_id": m.mandateID, "kind": "INSPECTION", "title": "Quarterly inspection",
		"template_version_id": tpl["version_id"], "assignee_id": dataMap(t, pm("GET", "/me", nil), 200)["id"]}), 201)
	path := "/field-tasks/" + task["id"].(string)
	dataMap(t, pm("POST", path+"/start", map[string]any{"version": task["version"]}), 200)
	dataMap(t, pm("POST", path+"/inspection", map[string]any{"location_consented": false}), 201)

	// Evidence is checked with Media: the owner's private file is refused.
	captured := time.Now().UTC().Add(-time.Minute)
	if r := pm("POST", path+"/evidence", map[string]any{"media_id": ownersPhoto, "kind": "PHOTO", "captured_at": captured}); r.status != 422 || !strings.Contains(string(r.body), "EVIDENCE_NOT_FOUND") {
		t.Fatalf("another party's file cited as evidence: %d %s", r.status, r.body)
	}
	if r := pm("POST", path+"/evidence", map[string]any{"media_id": ids.New(), "kind": "PHOTO", "captured_at": captured}); r.status != 422 {
		t.Fatalf("an unknown media id cited as evidence: %d %s", r.status, r.body)
	}
	dataMap(t, pm("POST", path+"/evidence", map[string]any{"media_id": photo, "kind": "PHOTO", "captured_at": captured, "note": "Stain above the kitchen"}), 201)
	dataMap(t, pm("POST", path+"/inspection/responses", map[string]any{"item_key": "ceiling", "result": "FAIL", "severity": "HIGH", "note": "Active leak", "evidence_media": []any{photo}}), 200)
	dataMap(t, pm("POST", path+"/inspection/finish", nil), 200)
	cur := dataMap(t, pm("GET", path, nil), 200)
	if s := dataMap(t, pm("POST", path+"/submit", map[string]any{"version": cur["version"]}), 200)["state"]; s != "EVIDENCE_SUBMITTED" {
		t.Fatalf("inspection submitted for review: %v", s)
	}

	// The emergency: raised at the owner by delegated command; incident recorded in PM.
	rc := p.pmCommand(t, m, "MAINTENANCE_CREATE", map[string]any{"title": "Roof leak into the kitchen", "description": "Found during inspection; water is coming through the ceiling",
		"category": "ROOFING", "priority": "EMERGENCY", "evidence_media_ids": []any{photo}}, "")
	if rc["state"] != "COMMITTED" || p.ownerCount(`SELECT count(*) FROM maintenance_requests WHERE property_id=$1 AND priority='EMERGENCY'`, m.propertyID) != 1 {
		t.Fatalf("emergency maintenance at the owner: %v", rc)
	}
	// The manager's photo travels with the request: PM shared it with the
	// owner service at Media, which checked it again; the owner app shows it.
	requestID := rc["result"].(map[string]any)["id"].(string)
	if r := p.asUser(m.tok, "GET", "/api/v1/owner/maintenance/"+requestID, nil, ""); r.status != 200 || !strings.Contains(string(r.body), photo.String()) {
		t.Fatalf("the owner sees the manager's photo on the request: %d %s", r.status, r.body)
	}
	if r := p.asUser(m.mgrTok, "POST", "/api/v1/property-manager/delegated-commands", map[string]any{"mandate_source": "OWNER", "mandate_id": m.mandateID, "action": "MAINTENANCE_CREATE",
		"payload": map[string]any{"title": "Second leak", "description": "With the owner's own photo", "category": "ROOFING", "priority": "LOW", "evidence_media_ids": []any{ownersPhoto}}},
		ids.New().String()); r.status != 422 || !strings.Contains(string(r.body), "EVIDENCE_NOT_FOUND") {
		t.Fatalf("another party's file travelled as the manager's evidence: %d %s", r.status, r.body)
	}
	incident := dataMap(t, pm("POST", "/insurance-incidents", map[string]any{"mandate_source": "OWNER", "mandate_id": m.mandateID, "incident_type": "WATER_DAMAGE",
		"occurred_at": captured, "description": "Roof leak damaged the kitchen ceiling", "evidence_media": []any{photo}}), 201)
	if incident["state"] != "REPORTED" || !strings.Contains(incident["settlement"].(string), "never by PM") {
		t.Fatalf("incident %v", incident)
	}
	if r := pm("POST", "/insurance-incidents", map[string]any{"mandate_source": "OWNER", "mandate_id": m.mandateID, "incident_type": "WATER_DAMAGE",
		"occurred_at": captured, "description": "With someone else's photo", "evidence_media": []any{ownersPhoto}}); r.status != 422 {
		t.Fatalf("incident evidence must be checked too: %d %s", r.status, r.body)
	}

	// Offline: a follow-up task worked on a device without signal.
	follow := dataMap(t, pm("POST", "/field-tasks", map[string]any{"mandate_source": "OWNER", "mandate_id": m.mandateID, "kind": "MAINTENANCE_FOLLOW_UP", "title": "Check the temporary repair",
		"assignee_id": dataMap(t, pm("GET", "/me", nil), 200)["id"]}), 201)
	second := p.upload(t, m.mgrTok, "IMAGE", "image/jpeg", "", jpeg("temporary patch "))
	at := time.Now().UTC().Add(-30 * time.Second)
	op := func(id, kind string, expected any, payload map[string]any) map[string]any {
		o := map[string]any{"client_op_id": id, "op": kind, "task_id": follow["id"], "recorded_at": at}
		if expected != nil {
			o["expected_version"] = expected
		}
		if payload != nil {
			o["payload"] = payload
		}
		return o
	}
	ops := []map[string]any{op("j09-start-0001", "TASK_START", follow["version"], nil),
		op("j09-photo-0001", "TASK_EVIDENCE", nil, map[string]any{"media_id": second, "kind": "PHOTO", "captured_at": at}),
		op("j09-stale-0001", "TASK_START", follow["version"], nil)}
	sync := func() []any {
		r := dataMap(t, pm("POST", "/offline-sync", map[string]any{"device_id": "j09-phone", "operations": ops}), 200)
		return r["receipts"].([]any)
	}
	outcome := func(rs []any, i int) any { return rs[i].(map[string]any)["outcome"] }
	first := sync()
	if outcome(first, 0) != "APPLIED" || outcome(first, 1) != "APPLIED" || outcome(first, 2) != "RECONCILIATION_REQUIRED" {
		t.Fatalf("offline receipts %v", first)
	}
	if again := sync(); outcome(again, 0) != "APPLIED" || outcome(again, 1) != "APPLIED" || outcome(again, 2) != "RECONCILIATION_REQUIRED" {
		t.Fatalf("replay returns the same receipts %v", again)
	}
	if n := len(dataMap(t, pm("GET", "/field-tasks/"+follow["id"].(string), nil), 200)["evidence"].([]any)); n != 1 {
		t.Fatalf("the replayed evidence is stored once: %d", n)
	}
	var open []any
	testkit.Eventually(t, 10*time.Second, func() bool {
		open = dataMap(t, pm("GET", "/reconciliation-tasks?state=OPEN", nil), 200)["items"].([]any)
		return len(open) == 1
	}, "the stale offline operation never became a reconciliation task")
	rid := open[0].(map[string]any)["id"].(string)
	if s := dataMap(t, pm("POST", "/reconciliation-tasks/"+rid+"/resolve", map[string]any{"resolution": "DISCARDED", "note": "Already started online"}), 200)["state"]; s != "RESOLVED" && s != "DISCARDED" {
		t.Fatalf("reconciliation resolved: %v", s)
	}
}
