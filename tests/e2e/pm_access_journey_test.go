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
// when the code leaks, acting on the grant needs an MFA-verified owner
// session, so the manager's delegated revocation is refused and the owner
// records the compromise; PM marks the key compromised so the source is told
// to re-key. The physical smart-access
// provider stays deferred (lockbox, no provider credential).
func TestPMJ18KeyCustodyAccessGrantAndCompromiseRealProcess(t *testing.T) {
	p := startOwnerPlatformWith(t, nil, true, true)
	m := p.managedListing(t, "j18", []string{"property.view", "access.grant"})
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

	// The code leaks. Acting on a grant needs an MFA-verified owner session,
	// so the manager's revocation is refused by the owner; the owner revokes.
	if rc := p.pmCommand(t, m, "ACCESS_REVOKE", map[string]any{"grant_id": grant["id"], "reason_code": "CODE_SHARED", "compromised": true}, ""); rc["state"] == "COMMITTED" {
		t.Fatalf("a manager revoked access without the owner: %v", rc)
	}
	dataMap(t, p.asUser(m.tok, "POST", actions, map[string]any{"action": "REVOKE", "compromised": true, "reason_code": "CODE_SHARED"}, ids.New().String()), 200)
	if n := p.ownerCount(`SELECT count(*) FROM access_grants WHERE id=$1 AND status='COMPROMISED'`, grant["id"]); n != 1 {
		t.Fatalf("the owner's grant is not COMPROMISED")
	}
	// PM records the key compromised; the source is told to re-key.
	if s := dataMap(t, pm("POST", "/keys/"+key["id"].(string)+"/compromised", map[string]any{"version": key["version"], "note": "Lockbox code shared"}), 200)["state"]; s != "COMPROMISED" {
		t.Fatalf("key state %v", s)
	}
}
