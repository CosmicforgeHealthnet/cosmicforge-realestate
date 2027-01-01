package integration

import (
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// TestHandoverKeysPrivacyClosurePreferencesAndIncidents covers PM-12: the
// handover after termination is worked item by item (open tasks checked),
// with residual work only explicit and time-bound; key custody keeps
// references (codes refused), transfers within scope, reports compromise;
// erasure and closure are blocked while obligations are open; preferences
// are version-checked; insurance incidents never record insurer outcomes.
func TestHandoverKeysPrivacyClosurePreferencesAndIncidents(t *testing.T) {
	k, fake := firmKit(t)
	mgr, profile, book, _ := publishedManager(t, k, fake, "handover@pm.test")
	owner := ids.New()
	p1 := scopedProperty{ids.New(), units(2)}
	agID, _, _ := activeAgreement(t, k, mgr, owner, profile, book, "ho", p1)
	if r := ownerCall(k, owner, "POST", "/manager-agreements/"+agID+"/terminate", "ho-t", map[string]any{"reason": "Selling the building"}); r.Status != 200 {
		t.Fatalf("terminate %d %s", r.Status, r.Raw)
	}
	cases := k.Actor(mgr, "GET", "/handover-cases", "", nil).Items()
	if len(cases) != 1 {
		t.Fatalf("handover cases %v", cases)
	}
	hid := cases[0].(map[string]any)["id"].(string)
	if r := k.Actor(k.Account("other@pm.test"), "GET", "/handover-cases/"+hid, "", nil); r.Status != 404 {
		t.Fatalf("another manager: %d", r.Status)
	}
	if r := k.Actor(mgr, "POST", "/handover-cases/"+hid+"/complete", "ho-c0", nil); r.Status != 409 {
		t.Fatalf("items pending: %d", r.Status)
	}
	for i, it := range []map[string]any{{"item": "KEYS", "state": "DONE", "evidence_media": []ids.ID{ids.New()}}, {"item": "DOCUMENTS", "state": "DONE"}, {"item": "OPEN_TASKS", "state": "DONE"}, {"item": "BALANCES", "state": "NOT_APPLICABLE", "note": "Payment settles the final fee"}} {
		if r := k.Actor(mgr, "POST", "/handover-cases/"+hid+"/items", "ho-i"+string(rune('a'+i)), it); r.Status != 200 {
			t.Fatalf("item %v: %d %s", it["item"], r.Status, r.Raw)
		}
	}
	if r := k.Actor(mgr, "POST", "/handover-cases/"+hid+"/items", "ho-repeat", map[string]any{"item": "DOCUMENTS", "state": "NOT_APPLICABLE", "note": "Out of date screen"}); r.Status != 409 {
		t.Fatalf("rewrote a resolved item: %d", r.Status)
	}
	old := cases[0].(map[string]any)["version"]
	if r := k.Actor(mgr, "POST", "/handover-cases/"+hid+"/residual", "ho-old", map[string]any{"version": old, "until": time.Now().UTC().Add(48 * time.Hour), "reason": "Stale view"}); r.Status != 409 {
		t.Fatalf("changed deadline from old version: %d", r.Status)
	}
	if r := k.Actor(mgr, "POST", "/handover-cases/"+hid+"/residual", "ho-r0", map[string]any{"until": time.Now().UTC().Add(30 * 24 * time.Hour), "reason": "Long tail"}); r.Status != 400 {
		t.Fatalf("residual beyond 14 days: %d", r.Status)
	}
	if r := k.Actor(mgr, "POST", "/handover-cases/"+hid+"/residual", "ho-r1", map[string]any{"until": time.Now().UTC().Add(3 * 24 * time.Hour), "reason": "Meter reading for final bill"}); r.Status != 200 || r.Data()["residual_until"] == nil {
		t.Fatalf("residual %d %s", r.Status, r.Raw)
	}
	if r := k.Actor(mgr, "POST", "/handover-cases/"+hid+"/complete", "ho-c1", nil); r.Status != 200 || r.Data()["state"] != "COMPLETED" || r.Data()["residual_until"] != nil {
		t.Fatalf("complete %d %s", r.Status, r.Raw)
	}

	// Keys on a live owner mandate.
	admin, _ := activeFirm(t, k, fake, "keys@firm.test", "RC9090")
	k.stepUp(admin, "keys@firm.test")
	assignment, property := ids.New(), ids.New()
	ends := time.Now().UTC().Add(60 * 24 * time.Hour)
	if err := k.Deliver(delegationConsumer(), delegationHandler(k.Kit), ownerEvent(t, "manager.assignment.created.v1", assignment, assignmentPayload(assignment, property, admin, "ACTIVE", 1, ends))); err != nil {
		t.Fatal(err)
	}
	mandate := k.scalar(`SELECT id::text FROM owner_mandates WHERE owner_assignment_id=$1`, assignment).(string)
	key := func(keyID, label, ref string) map[string]any {
		r := k.Actor(admin, "POST", "/keys", keyID, map[string]any{"mandate_source": "OWNER", "mandate_id": mandate, "kind": "LOCKBOX", "label": label, "external_ref": ref})
		return map[string]any{"status": r.Status, "data": r.Data()}
	}
	if r := key("k-0", "Front lockbox", "4821"); r["status"] != 400 {
		t.Fatalf("a code is refused: %v", r)
	}
	k1 := key("k-1", "Front lockbox", "lockbox-front-01")["data"].(map[string]any)
	if r := k.Actor(admin, "POST", "/keys/"+k1["id"].(string)+"/transfer", "k-t", map[string]any{"to_account_id": ids.New(), "version": k1["version"]}); r.Status != 422 {
		t.Fatalf("transfer outside scope: %d", r.Status)
	}
	k.scalar(`UPDATE key_references SET custodian_id=$1 WHERE id=$2 RETURNING id::text`, mgr, k1["id"])
	if r := k.Actor(admin, "POST", "/keys/"+k1["id"].(string)+"/return", "k-prev", map[string]any{"version": k1["version"]}); r.Status != 403 {
		t.Fatalf("former custodian %s", r.Raw)
	}
	k.scalar(`UPDATE key_references SET custodian_id=$1 WHERE id=$2 RETURNING id::text`, admin, k1["id"])
	if r := k.Actor(admin, "POST", "/keys/"+k1["id"].(string)+"/transfer", "k-self", map[string]any{"to_account_id": admin, "version": k1["version"]}); r.Status != 400 {
		t.Fatalf("self transfer %s", r.Raw)
	}
	ret := k.Actor(admin, "POST", "/keys/"+k1["id"].(string)+"/return", "k-r", map[string]any{"version": k1["version"], "note": "Returned to the owner"})
	if ret.Data()["state"] != "RETURNED" {
		t.Fatalf("return %s", ret.Raw)
	}
	if r := k.Actor(admin, "POST", "/keys/"+k1["id"].(string)+"/compromised", "k-c0", map[string]any{"version": ret.Data()["version"]}); r.Status != 409 {
		t.Fatalf("a returned key is not in custody: %d", r.Status)
	}
	k2 := key("k-2", "Gate remote", "remote-gate-02")["data"].(map[string]any)
	if r := k.Actor(admin, "POST", "/keys/"+k2["id"].(string)+"/compromised", "k-c1", map[string]any{"version": k2["version"], "note": "Lost on site"}); r.Data()["state"] != "COMPROMISED" {
		t.Fatalf("compromised %s", r.Raw)
	}
	if n := k.scalar(`SELECT count(*) FROM outbox_events WHERE event_type='property_manager.key.compromised.v1'`).(int64); n != 1 {
		t.Fatalf("compromise event %d", n)
	}

	// Insurance incident: references and evidence only.
	if r := k.Actor(admin, "POST", "/insurance-incidents", "in-0", map[string]any{"mandate_source": "OWNER", "mandate_id": mandate, "incident_type": "WATER_DAMAGE", "occurred_at": time.Now().UTC().Add(time.Hour), "description": "Pipe burst"}); r.Status != 400 {
		t.Fatalf("future incident: %d", r.Status)
	}
	inc := k.Actor(admin, "POST", "/insurance-incidents", "in-1", map[string]any{"mandate_source": "OWNER", "mandate_id": mandate, "incident_type": "WATER_DAMAGE", "occurred_at": time.Now().UTC().Add(-time.Hour),
		"description": "Pipe burst in kitchen", "policy_ref": "POL-778"})
	if inc.Status != 201 {
		t.Fatalf("incident %d %s", inc.Status, inc.Raw)
	}
	ev := k.Actor(admin, "POST", "/insurance-incidents/"+inc.Data()["id"].(string)+"/evidence", "in-2", map[string]any{"evidence_media": []ids.ID{ids.New()}, "claim_ref": "CLM-1"})
	if ev.Data()["state"] != "CLAIM_LODGED_EXTERNALLY" || ev.Data()["settlement"] == nil {
		t.Fatalf("incident evidence %s", ev.Raw)
	}

	// Privacy and closure while a mandate is open.
	if r := k.Actor(admin, "POST", "/privacy-requests", "pr-1", map[string]any{"kind": "ERASURE"}); r.Status != 201 || r.Data()["state"] != "BLOCKED_OBLIGATIONS" {
		t.Fatalf("erasure blocked %d %s", r.Status, r.Raw)
	}
	if r := k.Actor(admin, "POST", "/privacy-requests", "pr-2", map[string]any{"kind": "ACCESS"}); r.Data()["state"] != "RECEIVED" {
		t.Fatalf("access request %s", r.Raw)
	}
	if r := k.Actor(admin, "POST", "/account/closure", "cl-1", map[string]any{"reason": "Leaving"}); r.Status != 409 || errCode(r) != "CLOSURE_BLOCKED" {
		t.Fatalf("closure blocked %d %s", r.Status, r.Raw)
	}
	free := k.Account("free@pm.test")
	if r := k.Actor(free, "POST", "/account/closure", "cl-no-step", map[string]any{"reason": "Leaving"}); r.Status != 403 || errCode(r) != "STEP_UP_REQUIRED" {
		t.Fatalf("unconfirmed closure %d %s", r.Status, r.Raw)
	}
	if s := k.scalar("SELECT status FROM domain_accounts WHERE id=$1", free); s != "ACTIVE" {
		t.Fatalf("unconfirmed status %v", s)
	}
	k.stepUp(free, "free@pm.test")
	if r := k.Actor(free, "POST", "/account/closure", "cl-2", map[string]any{"reason": "No longer managing"}); r.Status != 201 || r.Data()["state"] != "CLOSED" {
		t.Fatalf("closure %d %s", r.Status, r.Raw)
	}
	if s := k.scalar(`SELECT status FROM domain_accounts WHERE id=$1`, free); s != "SUSPENDED" {
		t.Fatalf("access ended: %v", s)
	}

	// Preferences.
	if p := k.Actor(admin, "GET", "/preferences", "", nil).Data(); p["version"].(float64) != 0 || p["timezone"] != "Africa/Lagos" {
		t.Fatalf("default preferences %v", p)
	}
	for i, hours := range []map[string]string{{"start": "24:00", "end": "08:00"}, {"start": "06:00", "end": "06:00"}, {"start": "00:00"}} {
		if r := k.Actor(admin, "PUT", "/preferences", []string{"bad-1", "bad-2", "bad-3"}[i], map[string]any{"locale": "en-GB", "timezone": "Europe/London", "channels": []string{"EMAIL"}, "quiet_hours": hours, "version": 0}); r.Status != 400 && r.Status != 422 {
			t.Fatalf("invalid quiet hours %v accepted: %d", hours, r.Status)
		}
	}
	if r := k.Actor(admin, "PUT", "/preferences", "pf-1", map[string]any{"locale": "en-GB", "timezone": "Europe/London", "channels": []string{"EMAIL"}, "version": 0}); r.Status != 200 {
		t.Fatalf("preferences %d %s", r.Status, r.Raw)
	}
	if r := k.Actor(admin, "PUT", "/preferences", "pf-2", map[string]any{"locale": "en-NG", "timezone": "Africa/Lagos", "channels": []string{"EMAIL"}, "version": 0}); r.Status != 409 {
		t.Fatalf("stale preferences: %d", r.Status)
	}
}
