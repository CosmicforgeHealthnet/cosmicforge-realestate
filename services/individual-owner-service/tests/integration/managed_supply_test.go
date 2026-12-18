package integration

import (
	"bytes"
	"encoding/json"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"net/http"
	"net/http/httptest"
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
	// A second purchase consumes the remaining cap until a signed, unused
	// cancellation is observed. A partial delivery never frees that commitment.
	second := approve(30000)
	h.expect(req("delegated-commands", second), 201, "")
	h.expect(req("delegated-commands", approve(30000)), 403, "")
	statusReceipt := domainkit.SupplyStatus{ManagedResult: domainkit.ManagedResult{ID: ids.New(), Command: second["command_id"].(ids.ID), Version: 2, State: "CANCELLED"}, Digest: second["digest"].(string)}
	third := approve(30000)
	partial := domainkit.SupplyStatus{ManagedResult: domainkit.ManagedResult{ID: ids.New(), Command: third["command_id"].(ids.ID), Version: 3, State: "EXPIRED"}, Digest: third["digest"].(string), Deliveries: []domainkit.SupplyDelivery{{ID: ids.New(), Quantity: "0.5", Decision: "ACCEPT"}}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		response := statusReceipt
		if r.URL.Path == domainkit.SupplyPrefix+"/"+partial.Command.String()+"/status" {
			response = partial
		}
		if r.Method != "GET" || r.URL.Path != domainkit.SupplyPrefix+"/"+response.Command.String()+"/status" || r.Header.Get("Authorization") == "" {
			t.Error("wrong cancellation readback")
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": response})
	}))
	defer srv.Close()
	client, err := httpx.NewClient(httpx.ClientConfig{BaseURL: srv.URL, Tokens: h.app.Cfg.Identity.Signer, Audience: string(platform.ArtisanService)})
	if err != nil {
		t.Fatal(err)
	}
	h.app.Service.Suppliers = client
	h.expect(h.post(o, "/supply/orders/"+statusReceipt.Command.String()+"/reconcile", map[string]any{"version": 1}), 200, "")
	h.expect(req("delegated-commands", third), 201, "")
	h.expect(h.post(o, "/supply/orders/"+partial.Command.String()+"/reconcile", map[string]any{"version": 1}), 200, "")
	h.expect(req("delegated-commands", approve(30000)), 403, "")
	h.expect(h.post(o, "/manager-assignments/"+as.ID.String()+"/revoke", map[string]any{"reason_code": "OWNER_DECISION"}), 200, "")
	h.expect(read(platform.ArtisanService), 403, "")

	originalManager := mgr.ActorID
	mgr.ActorID = ids.New()
	r = h.post(o, "/manager-proposals", map[string]any{"property_id": p.ID, "manager_domain": "property-manager", "manager_ref_id": mgr.ActorID, "manager_display_name": "Replacement Managers", "role_type": "FULL_MANAGEMENT", "fee_type": "PERCENT_OF_RENT", "fee_bps": 1000, "capabilities": []string{"property.view", "maintenance.request", "maintenance.approve"}})
	h.expect(r, 201, "")

	r.data(t, &pr)

	r = h.post(o, "/manager-assignments", map[string]any{"proposal_id": pr.ID, "starts_at": now, "ends_at": now.Add(90 * 24 * time.Hour), "spend_limit_minor": 100000, "period_limit_minor": 110000, "currency": "NGN"})
	h.expect(r, 201, "")

	r.data(t, &as)
	h.expect(req("manager-assignments/"+as.ID.String()+"/respond", map[string]any{"decision": "ACCEPT"}), 200, "")

	target := map[string]any{"manager_id": mgr.ActorID, "assignment_id": as.ID, "permission_version": 1, "expires_at": now.Add(time.Hour)}
	review := map[string]any{"version": 1, "digest": cmd["digest"], "action": "GRANT", "target": target}
	path := "/supply/orders/" + cmd["command_id"].(ids.ID).String() + "/handover"
	list := func() result {
		return h.do(call{method: "GET", path: internal + "/managed/properties/" + p.ID.String() + "/supply-handovers?assignment_id=" + as.ID.String(), as: platform.PropertyManagerService, delegate: mgr})
	}
	h.expect(h.post(o, path, review), 200, "")
	seen := list()
	h.expect(seen, 200, "")
	if !bytes.Contains(seen.body, []byte(cmd["command_id"].(ids.ID).String())) || bytes.Contains(seen.body, []byte(originalManager.String())) || bytes.Contains(seen.body, []byte("amount_minor")) {
		t.Fatal("unexpected successor view")
	}
	h.expect(read(platform.ArtisanService), 403, "")
	h.expect(h.post(o, path, review), 409, "")
	review["version"], review["action"] = 2, "REVOKE"
	h.expect(h.post(o, path, review), 200, "")
	gone := list()
	h.expect(gone, 200, "")
	if bytes.Contains(gone.body, []byte(cmd["command_id"].(ids.ID).String())) {
		t.Fatal("handover remained after revocation")
	}
}
