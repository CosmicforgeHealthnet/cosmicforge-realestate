package e2e

import (
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// TestPMJ18KeyCustodyAccessGrantAndCompromiseRealProcess certifies J18 with
// real processes: the manager records the key it holds as a reference in PM
// (never the code); a manager cannot grant itself access, so the owner grants
// the manager time-limited lockbox access for the assignment and issues it;
// when the code leaks the manager, whose mandate explicitly grants
// access.revoke, revokes it as compromised after a step-up (refused without
// one) and the owner is notified; a manager without access.revoke is refused,
// and no manager reaches another owner's grant; PM marks the key compromised
// so the source is told to re-key. The physical smart-access provider stays
// deferred (lockbox, no provider credential): no device outcome is claimed.
func TestPMJ18KeyCustodyAccessGrantAndCompromiseRealProcess(t *testing.T) {
	p := startOwnerPlatformWith(t, nil, true, true)
	m := p.managedListing(t, "j18", []string{"property.view", "access.grant", "access.revoke"})
	pm := func(method, path string, body any) response {
		return p.asUser(m.mgrTok, method, "/api/v1/property-manager"+path, body, ids.New().String())
	}

	// Key custody in PM: a reference, never a code.
	if r := pm("POST", "/keys", map[string]any{"mandate_source": "OWNER", "mandate_id": m.mandateID, "kind": "LOCKBOX", "label": "Side gate lockbox", "external_ref": "1234"}); r.status != 400 {
		t.Fatalf("a code stored as a key reference: %d %s", r.status, r.body)
	}
	key := dataMap(t, pm("POST", "/keys", map[string]any{"mandate_source": "OWNER", "mandate_id": m.mandateID, "kind": "LOCKBOX", "label": "Side gate lockbox"}), 201)

	// The owner's lockbox and a time-limited grant for the manager.
	device := dataMap(t, p.asUser(m.tok, "POST", "/api/v1/owner/access/devices", map[string]any{"property_id": m.propertyID, "device_type": "LOCKBOX", "label": "Side gate lockbox"}, ids.New().String()), 201)
	now := time.Now().UTC()
	window := map[string]any{"device_id": device["id"], "relation_type": "manager_assignment", "relation_id": m.assignmentID,
		"starts_at": now.Add(24 * time.Hour), "ends_at": now.Add(72 * time.Hour)}
	if self := p.pmCommand(t, m, "ACCESS_ISSUE", window, ""); self["state"] == "COMMITTED" {
		t.Fatalf("a manager granted itself access: %v", self)
	}
	grant := dataMap(t, p.asUser(m.tok, "POST", "/api/v1/owner/access/grants", window, ids.New().String()), 201)
	actions := "/api/v1/owner/access/grants/" + grant["id"].(string) + "/actions"
	if grant["status"] == "REQUESTED" {
		dataMap(t, p.asUser(m.tok, "POST", actions, map[string]any{"action": "APPROVE"}, ids.New().String()), 200)
	}
	dataMap(t, p.asUser(m.tok, "POST", actions, map[string]any{"action": "ISSUE", "note": "Code given in person"}, ids.New().String()), 200)

	// The code leaks. The mandate explicitly grants access.revoke, so the
	// manager revokes it as compromised - only after a step-up.
	revoke := map[string]any{"grant_id": grant["id"], "reason_code": "CODE_SHARED", "compromised": true}
	if rc := p.pmCommand(t, m, "ACCESS_REVOKE", revoke, ""); rc["state"] == "COMMITTED" {
		t.Fatalf("a high-risk revocation without a step-up: %v", rc)
	}
	// A manager without access.revoke is refused; nor can it reach another
	// owner's grant through its own mandate.
	other := p.managedListing(t, "j18b", []string{"property.view", "access.grant"})
	otherDevice := dataMap(t, p.asUser(other.tok, "POST", "/api/v1/owner/access/devices", map[string]any{"property_id": other.propertyID, "device_type": "LOCKBOX", "label": "Their lockbox"}, ids.New().String()), 201)
	otherGrant := dataMap(t, p.asUser(other.tok, "POST", "/api/v1/owner/access/grants", map[string]any{"device_id": otherDevice["id"], "relation_type": "manager_assignment", "relation_id": other.assignmentID,
		"starts_at": now.Add(24 * time.Hour), "ends_at": now.Add(72 * time.Hour)}, ids.New().String()), 201)
	p.managerStepUp(t, other)
	if rc := p.pmCommand(t, other, "ACCESS_REVOKE", map[string]any{"grant_id": otherGrant["id"], "reason_code": "CODE_SHARED", "compromised": true}, ""); rc["state"] == "COMMITTED" {
		t.Fatalf("a manager without access.revoke revoked access: %v", rc)
	}
	p.managerStepUp(t, m)
	if rc := p.pmCommand(t, m, "ACCESS_REVOKE", map[string]any{"grant_id": otherGrant["id"], "reason_code": "CODE_SHARED", "compromised": true}, ""); rc["state"] == "COMMITTED" {
		t.Fatalf("a manager revoked another owner's grant: %v", rc)
	}
	if rc := p.pmCommand(t, m, "ACCESS_REVOKE", revoke, ""); rc["state"] != "COMMITTED" {
		t.Fatalf("the authorized manager's revocation: %v", rc)
	}
	if n := p.ownerCount(`SELECT count(*) FROM access_grants WHERE id=$1 AND status='COMPROMISED'`, grant["id"]); n != 1 {
		t.Fatalf("the owner's grant is not COMPROMISED")
	}
	if n := p.ownerCount(`SELECT count(*) FROM access_grants WHERE id=$1 AND status IN ('REQUESTED','APPROVED')`, otherGrant["id"]); n != 1 {
		t.Fatalf("another owner's grant changed")
	}
	if n := p.ownerCount(`SELECT count(*) FROM notification_dispatches WHERE template_key='owner.access_revoked_by_manager'`); n != 1 {
		t.Fatalf("the owner was not told of the manager's revocation: %d", n)
	}
	// PM records the key compromised; the source is told to re-key.
	if s := dataMap(t, pm("POST", "/keys/"+key["id"].(string)+"/compromised", map[string]any{"version": key["version"], "note": "Lockbox code shared"}), 200)["state"]; s != "COMPROMISED" {
		t.Fatalf("key state %v", s)
	}
}
