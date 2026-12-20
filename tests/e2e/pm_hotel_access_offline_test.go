package e2e

import (
	"maps"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

func (b *bizEnv) rehearseHotelOfflineAssignment(t *testing.T, reservation ids.ID, assignment map[string]any) func() {
	t.Helper()
	stale := maps.Clone(assignment)
	stale["room_status_version"] = 1
	operation := map[string]any{
		"property_id": b.property, "client_operation_id": ids.New(), "original_action_at": time.Now().UTC().Add(-time.Hour),
		"action": "ASSIGN_ROOM", "target_id": reservation, "assignment": stale,
		"reason": "Reconcile a queued front-desk command against the current room and reservation",
	}
	const path = "/front-desk/offline-operations"
	type receipt struct {
		ID          ids.ID `json:"id"`
		Task        ids.ID `json:"task_id"`
		State       string `json:"state"`
		FailureCode string `json:"failure_code"`
	}
	result := dataOf[receipt](t, b.must(b.owner, "POST", path, operation, 202))
	if result.ID.IsZero() || result.Task.IsZero() || result.State != "RECONCILIATION_REQUIRED" || result.FailureCode != "PHYSICAL_ROOM_UNAVAILABLE" {
		t.Fatalf("offline operation did not retain the stale arrival decision: %+v", result)
	}
	if replay := dataOf[receipt](t, b.must(b.owner, "POST", path, operation, 202)); replay != result {
		t.Fatal("offline replay changed the original operation or reconciliation task")
	}
	changed := maps.Clone(operation)
	changed["assignment"] = assignment
	b.must(b.owner, "POST", path, changed, 409)
	return func() {
		t.Helper()
		b.must(b.owner, "POST", "/front-desk/reconciliation-tasks/"+result.Task.String()+"/resolve", map[string]any{
			"disposition": "CANCELLED", "evidence_reference": "verified-current-manager-assignment",
			"reason": "Cancel the stale offline update after an authorized current assignment",
		}, 201)
		if replay := dataOf[receipt](t, b.must(b.owner, "POST", path, operation, 202)); replay != result {
			t.Fatal("resolving the task rewrote the original failed operation")
		}
	}
}

func (b *bizEnv) configureManualRoomAccess() {
	command := map[string]any{
		"property_id": b.property, "room_id": b.unit, "expected_version": 0, "method": "MANUAL_KEY",
		"device_reference": "local-hotel-room-key", "expires_at": time.Now().UTC().Add(time.Hour), "reason": "Record an independently reviewed physical key",
	}
	command["approval_id"] = b.propertyApproval("COMMERCIAL_PMS_ACCESS_CONFIGURATION", "pms:approve", "", nil, "",
		map[string]any{"command": withoutApproval(command)})
	b.must(b.owner, "POST", "/hospitality-access-configurations", command, 201)
}

func (b *bizEnv) observeManualRoomAccess(t *testing.T, stay ids.ID, operation string) {
	t.Helper()
	type access struct {
		Reference struct {
			ID        ids.ID `json:"id"`
			Stay      ids.ID `json:"stay_id"`
			Operation string `json:"operation"`
			Version   int64  `json:"version"`
		} `json:"reference"`
		Command *struct {
			Digest string `json:"request_digest"`
			State  string `json:"delivery_state"`
		} `json:"command"`
		EffectiveState      string `json:"effective_state"`
		DeliveryConfirmed   bool   `json:"delivery_confirmed"`
		RevocationConfirmed bool   `json:"revocation_confirmed"`
	}
	list := dataOf[struct {
		Items []access `json:"items"`
	}](t, b.must(b.owner, "GET", "/access-grants?property_id="+b.property.String(), nil, 200))
	for _, v := range list.Items {
		if v.Reference.Stay != stay || v.Reference.Operation != operation {
			continue
		}
		if v.Reference.ID.IsZero() || v.Command == nil || v.Command.Digest == "" || v.Command.State != "WAITING_MANUAL" || v.DeliveryConfirmed || v.RevocationConfirmed {
			t.Fatalf("missing pending physical access observation for %s", operation)
		}
		path := "/access-grants/" + v.Reference.ID.String() + "/acknowledge"
		body := map[string]any{
			"version": v.Reference.Version, "request_digest": v.Command.Digest, "credential_reference": "inventory-key-hotel-suite",
			"evidence_reference": "front-desk-physical-key-log", "reason": "Record the qualified physical key observation",
		}
		if operation == "REVOKE" {
			otherKey := maps.Clone(body)
			otherKey["credential_reference"] = "inventory-key-other-suite"
			b.must(b.owner, "POST", path, otherKey, 409)
		}
		confirmed := dataOf[access](t, b.must(b.owner, "POST", path, body, 200))
		if confirmed.Reference.ID != v.Reference.ID || confirmed.Reference.Stay != stay ||
			operation == "ISSUE" && (!confirmed.DeliveryConfirmed || confirmed.EffectiveState != "RECORDED_ACTIVE") ||
			operation == "REVOKE" && !confirmed.RevocationConfirmed {
			t.Fatalf("physical access observation changed or remained unconfirmed for %s", operation)
		}
		return
	}
	t.Fatalf("missing %s access record for the original stay", operation)
}
