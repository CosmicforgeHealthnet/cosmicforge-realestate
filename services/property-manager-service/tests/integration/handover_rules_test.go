package integration

import (
	"context"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/fees"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// TestHandoverKeysBalancesAndLegalHolds covers the J21 rules: after
// termination the KEYS item cannot be resolved while a key of the agreement
// is still held (the key can still be returned during handover), BALANCES
// cannot be resolved while one of its fees is unsettled (Payment settles),
// and only admin-service places or releases a legal hold, which blocks
// erasure and closure until it is released.
func TestHandoverKeysBalancesAndLegalHolds(t *testing.T) {
	k, fake := firmKit(t)
	mgr, profile, book, _ := publishedManager(t, k, fake, "rules@pm.test")
	k.stepUp(mgr, "rules@pm.test")
	owner := ids.New()
	p1 := scopedProperty{ids.New(), units(1)}
	agID, _, assignments := activeAgreement(t, k, mgr, owner, profile, book, "hr", p1)

	// The owner's assignment under the agreement reaches PM as a mandate.
	assignment := assignments[p1.id]
	payload := assignmentPayload(assignment, p1.id, mgr, "ACTIVE", 1, time.Now().UTC().Add(90*24*time.Hour))
	payload["agreement_id"] = agID
	if err := k.Deliver(delegationConsumer(), delegationHandler(k.Kit), ownerEvent(t, "manager.assignment.created.v1", assignment, payload)); err != nil {
		t.Fatal(err)
	}
	mandate := k.scalar(`SELECT id::text FROM owner_mandates WHERE owner_assignment_id=$1 AND agreement_id=$2`, assignment, agID).(string)
	key := k.Actor(mgr, "POST", "/keys", "hr-key", map[string]any{"mandate_source": "OWNER", "mandate_id": mandate, "kind": "PHYSICAL_KEY", "label": "Front door set"})
	if key.Status != 201 {
		t.Fatalf("key %d %s", key.Status, key.Raw)
	}
	if err := fees.New(k.RT, nil).Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := k.scalar(`SELECT count(*) FROM fee_obligations WHERE agreement_id=$1 AND state='DUE'`, agID).(int64); n == 0 {
		t.Fatal("a fee obligation is due")
	}

	if r := ownerCall(k, owner, "POST", "/manager-agreements/"+agID+"/terminate", "hr-t", map[string]any{"reason": "Moving to another manager"}); r.Status != 200 {
		t.Fatalf("terminate %d %s", r.Status, r.Raw)
	}
	hid := k.scalar(`SELECT id::text FROM handover_cases WHERE agreement_id=$1`, agID).(string)
	item := func(key, kind, state string) (int, string) {
		r := k.Actor(mgr, "POST", "/handover-cases/"+hid+"/items", key, map[string]any{"item": kind, "state": state})
		return r.Status, errCode(r)
	}
	k.scalar(`INSERT INTO field_tasks(id, mandate_source, mandate_id,manager_owner_type,manager_owner_id,property_id,kind,capability,title,created_by) VALUES($1,'OWNER',$2,'ACCOUNT',$3,$4,'GENERAL','inspection','Pending field visit',$3) RETURNING id::text`, ids.New(), mandate, mgr, p1.id)
	for _, state := range []string{"DONE", "NOT_APPLICABLE"} {
		if s, c := item("hr-task-"+state, "OPEN_TASKS", state); s != 409 || c != "OPEN_TASKS_REMAIN" {
			t.Fatalf("open work bypass: %s %d %s", state, s, c)
		}
		if s, c := item("hr-k-"+state, "KEYS", state); s != 409 || c != "KEYS_IN_CUSTODY" {
			t.Fatalf("KEYS %s while a key is held: %d %s", state, s, c)
		}
		if s, c := item("hr-b-"+state, "BALANCES", state); s != 409 || c != "BALANCES_OPEN" {
			t.Fatalf("BALANCES %s while a fee is due: %d %s", state, s, c)
		}
	}
	ret := k.Actor(mgr, "POST", "/keys/"+key.Data()["id"].(string)+"/return", "hr-ret", map[string]any{"version": key.Data()["version"], "note": "Handed to the owner"})
	if ret.Status != 200 || ret.Data()["state"] != "RETURNED" {
		t.Fatalf("the key is returned during handover: %d %s", ret.Status, ret.Raw)
	}
	if s, c := item("hr-k-done", "KEYS", "DONE"); s != 200 {
		t.Fatalf("KEYS after the return: %d %s", s, c)
	}
	if r := k.Actor(mgr, "POST", "/handover-cases/"+hid+"/complete", "hr-c", nil); r.Status != 409 || errCode(r) != "HANDOVER_ITEMS_PENDING" {
		t.Fatalf("handover cannot complete with balances open: %d %s", r.Status, r.Raw)
	}

	// A previously resolved checklist cannot override current operational records.
	k.scalar(`UPDATE handover_cases SET items=replace(items::text,'PENDING','DONE')::jsonb WHERE id=$1 RETURNING id::text`, hid)
	if r := k.Actor(mgr, "POST", "/handover-cases/"+hid+"/complete", "hr-recheck", nil); r.Status != 409 || errCode(r) != "OPEN_TASKS_REMAIN" {
		t.Fatalf("completion did not recheck tasks: %d %s", r.Status, r.Raw)
	}

	// Legal holds are admin-service's alone.
	admin := serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: ids.New()}
	hold := map[string]any{"account_id": mgr, "reason": "Regulator inquiry 2026-114"}
	if r := ownerCall(k, owner, "POST", "/legal-holds", "lh-owner", hold); r.Status != 403 {
		t.Fatalf("the owner service cannot place a legal hold: %d %s", r.Status, r.Raw)
	}
	if r := k.ServiceAs(platform.AdminService, admin, "POST", "/legal-holds", "lh-bad", map[string]any{"account_id": ids.New(), "reason": "Unknown account"}); r.Status != 404 {
		t.Fatalf("hold on an unknown account: %d %s", r.Status, r.Raw)
	}
	placed := k.ServiceAs(platform.AdminService, admin, "POST", "/legal-holds", "lh-1", hold)
	if placed.Status != 201 || placed.Data()["placed_by"] != "admin-service:"+admin.ActorID.String() {
		t.Fatalf("legal hold %d %s", placed.Status, placed.Raw)
	}
	if r := k.Actor(mgr, "POST", "/privacy-requests", "hr-pr-1", map[string]any{"kind": "ERASURE"}); r.Data()["state"] != "BLOCKED_LEGAL_HOLD" {
		t.Fatalf("erasure under a legal hold: %s", r.Raw)
	}
	if r := k.Actor(mgr, "POST", "/account/closure", "hr-cl-1", map[string]any{"reason": "Leaving"}); r.Status != 409 || errCode(r) != "CLOSURE_BLOCKED" {
		t.Fatalf("closure under a legal hold: %d %s", r.Status, r.Raw)
	}
	holdID := placed.Data()["id"].(string)
	if r := ownerCall(k, owner, "POST", "/legal-holds/"+holdID+"/release", "lh-r-owner", map[string]any{"reason": "Not the owner's call"}); r.Status != 403 {
		t.Fatalf("the owner service cannot release a legal hold: %d", r.Status)
	}
	if r := k.ServiceAs(platform.AdminService, admin, "POST", "/legal-holds/"+holdID+"/release", "lh-r", map[string]any{"reason": "Inquiry closed"}); r.Status != 200 || r.Data()["active"] != false {
		t.Fatalf("release %d %s", r.Status, r.Raw)
	}
	if r := k.ServiceAs(platform.AdminService, admin, "POST", "/legal-holds/"+holdID+"/release", "lh-r2", map[string]any{"reason": "Again"}); r.Status != 404 {
		t.Fatalf("a released hold is not active: %d", r.Status)
	}
	// Released, the remaining obligations (the due fee, the open handover) still block erasure.
	if r := k.Actor(mgr, "POST", "/privacy-requests", "hr-pr-2", map[string]any{"kind": "ERASURE"}); r.Data()["state"] != "BLOCKED_OBLIGATIONS" {
		t.Fatalf("erasure after release: %s", r.Raw)
	}
	if n := k.scalar(`SELECT count(*) FROM legal_holds WHERE account_id=$1`, mgr).(int64); n != 1 {
		t.Fatalf("the hold history is retained: %d", n)
	}
}
