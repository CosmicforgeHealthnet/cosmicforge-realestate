package integration

import (
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/individual-owner-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func TestOwnerManagedSupply(t *testing.T) {
	h := newHarness(t)
	o := h.register(true)
	h.verifyIdentity(o)
	p, _ := h.publishableListing(o, "2 Supply Lane")
	mgr := &serviceauth.Delegation{ActorDomain: platform.DomainPropertyManager, ActorID: ids.New()}
	req := func(path string, data map[string]any) result {
		return h.do(call{method: "POST", path: "/internal/v1/owner/" + path, as: platform.PropertyManagerService, delegate: mgr, key: key(), body: data})
	}
	r := h.post(o, "/manager-proposals", map[string]any{"property_id": p.ID, "manager_domain": "property-manager", "manager_ref_id": mgr.ActorID, "manager_display_name": "Supply Managers", "role_type": "FULL_MANAGEMENT", "fee_type": "PERCENT_OF_RENT", "fee_bps": 1000, "capabilities": []string{"property.view", "maintenance.request", "maintenance.approve"}})
	h.expect(r, 201, "")
	var pr usecases.ProposalView
	r.data(t, &pr)
	now := h.clock.now()
	r = h.post(o, "/manager-assignments", map[string]any{"proposal_id": pr.ID, "starts_at": now, "ends_at": now.Add(90 * 24 * time.Hour), "spend_limit_minor": 100000, "period_limit_minor": 110000, "currency": "NGN"})
	h.expect(r, 201, "")
	var as usecases.AssignmentView
	r.data(t, &as)
	h.expect(req("manager-assignments/"+as.ID.String()+"/respond", map[string]any{"decision": "ACCEPT"}), 200, "")
	approve := func(amount int) map[string]any {
		payload := map[string]any{"source_version": 1, "listing_id": ids.New(), "listing_version": 1, "variant_id": ids.New(), "quantity": "1", "unit": "BAG", "currency": "NGN", "amount_minor": amount, "deadline": now.Add(time.Hour)}
		approval := ids.New()
		digest := digestOf("SUPPLY_PURCHASE", as.ID, payload)
		h.expect(req("manager-approval-requests", map[string]any{"approval_request_id": approval, "assignment_id": as.ID, "property_id": p.ID, "action": "SUPPLY_PURCHASE", "payload": payload, "digest": digest, "amount_minor": amount, "currency": "NGN", "summary": "Replacement materials"}), 201, "")
		h.expect(h.post(o, "/manager-approval-requests/"+approval.String()+"/decision", map[string]any{"decision": "APPROVE", "version": 1}), 200, "")
		return map[string]any{"command_id": ids.New(), "assignment_id": as.ID, "property_id": p.ID, "performed_by": mgr.ActorID, "step_up": true, "capability": "maintenance.approve", "permission_version": 1, "action": "SUPPLY_PURCHASE", "payload": payload, "digest": digest, "approval_request_id": approval}
	}
	h.expect(req("delegated-commands", approve(101000)), 403, "")
	cmd := approve(70000)
	h.expect(req("delegated-commands", cmd), 201, "")
	h.expect(req("delegated-commands", cmd), 201, "")
	read := func(svc platform.Service) result {
		return h.do(call{method: "GET", path: internal + "/managed-supply/" + cmd["command_id"].(ids.ID).String(), as: svc})
	}
	h.expect(read(platform.ArtisanService), 200, "")
	h.expect(read(platform.PropertyManagerService), 403, "")
	h.expect(req("delegated-commands", approve(50000)), 403, "")
	h.expect(h.post(o, "/manager-assignments/"+as.ID.String()+"/revoke", map[string]any{"reason_code": "OWNER_DECISION"}), 200, "")
	h.expect(read(platform.ArtisanService), 403, "")
}
