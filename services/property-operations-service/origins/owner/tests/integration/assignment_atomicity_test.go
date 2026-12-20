package integration

import (
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func TestOriginSupplyAtomicity(t *testing.T) {
	h := newHarness(t)
	owner := h.register(true)
	h.verifyIdentity(owner)
	property, _ := h.publishableListing(owner, "7 Mandate Way")
	manager := &serviceauth.Delegation{ActorDomain: platform.DomainPropertyManager, ActorID: ids.New()}
	post := func(route string, body map[string]any) result {
		return h.do(call{method: "POST", path: internal + "/" + route, as: platform.PropertyManagerService, delegate: manager, key: key(), body: body})
	}
	r := h.post(owner, "/manager-proposals", map[string]any{
		"property_id": property.ID, "manager_domain": manager.ActorDomain, "manager_ref_id": manager.ActorID,
		"manager_display_name": "Mandate Managers", "role_type": "FULL_MANAGEMENT", "fee_type": "PERCENT_OF_RENT",
		"fee_bps": 1000, "capabilities": []string{"property.view", "maintenance.request", "maintenance.approve"},
	})
	h.expect(r, 201, "")
	var proposal usecases.ProposalView
	r.data(t, &proposal)
	now := h.clock.now()
	r = h.post(owner, "/manager-assignments", map[string]any{
		"proposal_id": proposal.ID, "starts_at": now, "ends_at": now.Add(90 * 24 * time.Hour),
		"spend_limit_minor": 100000, "period_limit_minor": 110000, "currency": "NGN",
	})
	h.expect(r, 201, "")
	var assignment usecases.AssignmentView
	r.data(t, &assignment)
	h.expect(post("manager-assignments/"+assignment.ID.String()+"/respond", map[string]any{"decision": "ACCEPT"}), 200, "")
	approve := func(amount int) map[string]any {
		payload := map[string]any{"source_version": 1, "listing_id": ids.New(), "listing_version": 1, "variant_id": ids.New(), "quantity": "1", "unit": "BAG", "currency": "NGN", "amount_minor": amount, "deadline": now.Add(time.Hour)}
		approval := ids.New()
		digest := digestOf("SUPPLY_PURCHASE", assignment.ID, payload)
		h.expect(post("manager-approval-requests", map[string]any{"approval_request_id": approval, "assignment_id": assignment.ID,
			"property_id": property.ID, "action": "SUPPLY_PURCHASE", "payload": payload, "digest": digest, "amount_minor": amount, "currency": "NGN", "summary": "Replacement materials"}), 201, "")
		h.expect(h.post(owner, "/manager-approval-requests/"+approval.String()+"/decision", map[string]any{"decision": "APPROVE", "version": 1}), 200, "")
		return map[string]any{"command_id": ids.New(), "assignment_id": assignment.ID, "property_id": property.ID, "performed_by": manager.ActorID,
			"step_up": true, "capability": "maintenance.approve", "permission_version": 1, "action": "SUPPLY_PURCHASE", "payload": payload, "digest": digest, "approval_request_id": approval}
	}
	// The receipt is written on an independent connection. It must survive
	// the failed transaction, which must restore the unused approval.
	denied := approve(101000)
	id := denied["command_id"].(ids.ID)
	for range 2 {
		h.expect(post("delegated-commands", denied), 403, "PERMISSION_DENIED")
		read := h.do(call{method: "GET", path: internal + "/delegated-commands/" + id.String(), as: platform.PropertyManagerService, delegate: manager})
		h.expect(read, 200, "")
		var receipt usecases.CommandReceipt
		read.data(t, &receipt)
		if receipt.State != "DENIED" || receipt.CommandID != id {
			t.Fatal("missing durable denial")
		}
	}
	if h.count("SELECT count(*) FROM manager_approval_requests WHERE id=$1 AND state='APPROVED'", denied["approval_request_id"]) != 1 ||
		h.count("SELECT count(*) FROM property_supply_orders WHERE id=$1", id) != 0 {
		t.Fatal("denial consumed approval or created an order")
	}

	// Either order can fit alone. Their total exceeds the monthly limit.
	start := make(chan struct{})
	done := make(chan int, 2)
	for _, command := range []map[string]any{approve(70000), approve(70000)} {
		go func() {
			<-start
			done <- post("delegated-commands", command).status
		}()
	}
	close(start)
	statuses := map[int]int{}
	for range 2 {
		select {
		case code := <-done:
			statuses[code]++
		case <-time.After(15 * time.Second):
			t.Fatal("spend serialization stalled")
		}
	}
	if statuses[201] != 1 || statuses[403] != 1 {
		t.Fatalf("concurrent approvals: %v", statuses)
	}
	if h.count("SELECT count(*) FROM delegated_command_receipts WHERE assignment_id=$1 AND state='DENIED'", assignment.ID) != 2 ||
		h.count("SELECT count(*) FROM manager_approval_requests WHERE assignment_id=$1 AND state='APPROVED'", assignment.ID) != 2 ||
		h.count(`SELECT count(*) FROM delegated_command_receipts d JOIN manager_approval_requests a ON a.id=d.approval_id
			JOIN property_supply_orders o ON o.id=d.command_id WHERE d.assignment_id=$1 AND d.state='COMMITTED' AND a.state='USED'`, assignment.ID) != 1 {
		t.Fatal("receipt, approval and order evidence diverged")
	}
}
