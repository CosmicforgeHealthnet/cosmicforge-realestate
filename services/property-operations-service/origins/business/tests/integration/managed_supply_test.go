package integration

import (
	"bytes"
	"encoding/json"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"net/http"
	"net/http/httptest"

	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/approvals"
	businesshttp "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func TestBusinessManagedSupply(t *testing.T)   { businessManagedSupply(t, false) }
func TestBusinessManagerWarranty(t *testing.T) { businessManagedSupply(t, true) }
func businessManagedSupply(t *testing.T, warranty bool) {
	c := newCommercialHTTP(t)
	mgr := ids.New()
	now := time.Now().UTC()
	ends := now.Add(72 * time.Hour)
	a := opsRec(c, c.owner, "POST", "/manager-assignments", businesshttp.OpsRecordCreate{ScopeID: &c.property.ID, Kind: "PROPERTY_MANAGER", Title: "Managed property", CounterpartyReference: businesshttp.PartnerReference(platform.PropertyManagerService, mgr), EndsAt: &ends, Attributes: map[string]any{"capabilities": []string{"maintenance:write"}, "mandate_reference": "pm-supply", "supply_limit_minor": 100000}, Reason: "Appoint the manager"}, 201)
	approval := c.approval(approvals.ActionExternalManagerAccess, "approvals:decide", "", nil, "", map[string]any{"domain": "manager_assignment", "record_id": a.ID, "action": "ACTIVATE", "version": a.Version})
	a = opsMove(c, c.owner, "/manager-assignments", a, businesshttp.OpsRecordTransition{Action: "ACTIVATE", ApprovalID: approval, EvidenceRefs: []ids.ID{ids.New()}}, 200)
	signed := func(svc platform.Service) map[string]string {
		token, e := c.supplySigner(svc).TokenFor(string(platform.BusinessOperationsService), serviceauth.Delegation{OrganizationID: c.owner.registered.OrganisationID})
		if e != nil {
			t.Fatal(e)
		}
		return map[string]string{"Authorization": "Bearer " + token}
	}
	pm, art := signed(platform.PropertyManagerService), signed(platform.ArtisanService)
	const prefix = "/internal/v1/business-supply/"
	authorize := func(action string, payload map[string]any) map[string]any {
		amount := payload["amount_minor"]

		approval := ids.New()
		digest := commandDigest(action, a.ID, payload)
		status, raw := c.rootCall(prefix+"manager-approval-requests", map[string]any{"approval_request_id": approval, "account_id": mgr, "assignment_id": a.ID, "property_id": c.property.ID, "action": action, "payload": payload, "digest": digest, "amount_minor": amount, "currency": "NGN", "summary": "Replacement materials"}, pm)
		if status != 201 {
			t.Fatalf("request %d %s", status, raw)
		}
		c.must(c.owner, "POST", "/manager-approval-requests/"+approval.String()+"/decision", businesshttp.ManagerApprovalDecision{Decision: "APPROVE", Version: 1}, 200)
		return map[string]any{"command_id": ids.New(), "account_id": mgr, "assignment_id": a.ID, "property_id": c.property.ID, "performed_by": mgr, "step_up": true, "capability": "maintenance:write", "action": action, "payload": payload, "digest": digest, "approval_request_id": approval}
	}
	approve := func(amount int, unit ids.ID, version int64) map[string]any {
		payload := map[string]any{"source_version": version, "unit_id": unit, "listing_id": ids.New(), "listing_version": 1, "variant_id": ids.New(), "quantity": "1", "unit": "BAG", "currency": "NGN", "amount_minor": amount, "deadline": now.Add(time.Hour)}
		return authorize("SUPPLY_PURCHASE", payload)
	}
	send := func(body map[string]any, want int) {
		t.Helper()
		got, raw := c.rootCall(prefix+"delegated-commands", body, pm)
		if got != want {
			t.Fatalf("expected %d got %d %s", want, got, raw)
		}
	}
	if warranty {
		payload := map[string]any{"source_version": a.Version, "listing_id": ids.New(), "listing_version": 1, "variant_id": ids.New(), "quantity": "1", "unit": "BAG", "currency": "NGN", "amount_minor": 100000, "deadline": now.Add(time.Hour)}
		parent := authorize(domainkit.ManagedPurchase, payload)
		send(parent, 201)
		id := parent["command_id"].(ids.ID)
		delivery := domainkit.SupplyDelivery{ID: ids.New(), Digest: strings.Repeat("c", 64), Quantity: "1", Decision: "ACCEPT"}
		out := domainkit.SupplyStatus{ManagedResult: domainkit.ManagedResult{Command: id, ID: ids.New(), State: "ACCEPTED", Version: 4}, Digest: parent["digest"].(string), Deliveries: []domainkit.SupplyDelivery{delivery}}
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "GET" || r.URL.Path != domainkit.SupplyPrefix+"/"+id.String()+"/status" || r.Header.Get("Authorization") == "" {
				t.Error("wrong supplier status request")
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"data": out})
		}))
		defer srv.Close()
		var err error
		c.domain.Suppliers, err = httpx.NewClient(httpx.ClientConfig{BaseURL: srv.URL, Tokens: c.supplySigner(platform.BusinessOperationsService), Audience: string(platform.ArtisanService)})
		if err != nil {
			t.Fatal(err)
		}
		c.must(c.owner, "POST", "/supply/orders/"+id.String()+"/reconcile", map[string]any{"version": 1}, 200)
		claim := map[string]any{"source_version": a.Version, "listing_id": payload["listing_id"], "listing_version": 4, "original_command_id": id, "claim_kind": "WARRANTY", "delivery_digest": delivery.Digest, "scope": "Material found damaged on opening", "currency": "NGN", "amount_minor": 0, "deadline": now.Add(10 * time.Minute)}
		// Crossing the seven-day expiry threshold changes the assignment
		// version. Existing delivery evidence survives but old approval terms do not.
		if err = c.domain.ProcessOperations(t.Context(), 20); err != nil {
			t.Fatal(err)
		}
		fresh := commercialData[businesshttp.OpsRecordDetail](t, c.must(c.owner, "GET", "/manager-assignments/"+a.ID.String(), nil, 200)).Record
		if fresh.Version <= a.Version || fresh.State != "EXPIRING" {
			t.Fatal("assignment was not revalidated")
		}
		send(authorize(domainkit.ManagedReturn, claim), 403)
		claim["source_version"] = fresh.Version
		cmd := authorize(domainkit.ManagedReturn, claim)
		send(cmd, 201)
		got, raw := c.rootGet(prefix+"managed-supply/"+cmd["command_id"].(ids.ID).String(), art)
		if got != 200 || commercialData[domainkit.ManagedGrant](t, raw).Origin == nil {
			t.Fatalf("claim %d %s", got, raw)
		}
		send(authorize(domainkit.ManagedReturn, claim), 409)
		for view, want := range map[string]int{"warranties": 1, "returns": 0, "rentals": 0, "service-bookings": 0, "orders": 2} {
			page := commercialData[struct{ Items []domainkit.SupplyOrder }](t, c.must(c.owner, "GET", "/supply/"+view+"?property_id="+c.property.ID.String()+"&branch_id="+c.property.BranchID.String(), nil, 200))
			if len(page.Items) != want || view == "warranties" && page.Items[0].ID != cmd["command_id"].(ids.ID) {
				t.Fatalf("wrong %s projection", view)
			}
		}
		return
	}
	send(approve(50000, ids.New(), a.Version), 403)
	send(approve(50000, c.unit.ID, a.Version-1), 403)
	cmd := approve(70000, c.unit.ID, a.Version)
	send(cmd, 201)
	send(cmd, 201)
	path := prefix + "managed-supply/" + cmd["command_id"].(ids.ID).String()
	if status, raw := c.rootGet(path, art); status != 200 || commercialData[domainkit.ManagedGrant](t, raw).Terms.Amount != 70000 {
		t.Fatalf("grant %d %s", status, raw)
	}
	if status, _ := c.rootGet(path, pm); status != 403 {
		t.Fatalf("PM read grant %d", status)
	}
	send(approve(50000, c.unit.ID, a.Version), 403)
	// A second purchase consumes the remaining cap until a signed, unused
	// cancellation is observed. A partial delivery never frees that commitment.
	second := approve(30000, c.unit.ID, a.Version)
	send(second, 201)
	send(approve(30000, c.unit.ID, a.Version), 403)
	statusReceipt := domainkit.SupplyStatus{ManagedResult: domainkit.ManagedResult{ID: ids.New(), Command: second["command_id"].(ids.ID), Version: 2, State: "CANCELLED"}, Digest: second["digest"].(string)}
	third := approve(30000, c.unit.ID, a.Version)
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
	client, err := httpx.NewClient(httpx.ClientConfig{BaseURL: srv.URL, Tokens: c.supplySigner(platform.BusinessOperationsService), Audience: string(platform.ArtisanService)})
	if err != nil {
		t.Fatal(err)
	}
	c.domain.Suppliers = client
	c.must(c.owner, "POST", "/supply/orders/"+statusReceipt.Command.String()+"/reconcile", map[string]any{"version": 1}, 200)
	send(third, 201)
	c.must(c.owner, "POST", "/supply/orders/"+partial.Command.String()+"/reconcile", map[string]any{"version": 1}, 200)
	send(approve(30000, c.unit.ID, a.Version), 403)
	c.must(c.owner, "POST", "/manager-assignments/"+a.ID.String()+"/revoke", businesshttp.OpsRecordTransition{Version: a.Version, Reason: "Mandate ended"}, 200)
	if status, _ := c.rootGet(path, art); status != 403 {
		t.Fatalf("revoked grant %d", status)
	}

	originalManager := mgr
	mgr = ids.New()
	a = opsRec(c, c.owner, "POST", "/manager-assignments", businesshttp.OpsRecordCreate{ScopeID: &c.property.ID, Kind: "PROPERTY_MANAGER", Title: "Managed property", CounterpartyReference: businesshttp.PartnerReference(platform.PropertyManagerService, mgr), EndsAt: &ends, Attributes: map[string]any{"capabilities": []string{"maintenance:write"}, "mandate_reference": "pm-replacement", "supply_limit_minor": 100000}, Reason: "Appoint the manager"}, 201)
	approval = c.approval(approvals.ActionExternalManagerAccess, "approvals:decide", "", nil, "", map[string]any{"domain": "manager_assignment", "record_id": a.ID, "action": "ACTIVATE", "version": a.Version})
	a = opsMove(c, c.owner, "/manager-assignments", a, businesshttp.OpsRecordTransition{Action: "ACTIVATE", ApprovalID: approval, EvidenceRefs: []ids.ID{ids.New()}}, 200)

	target := map[string]any{"manager_id": mgr, "assignment_id": a.ID, "permission_version": a.Version, "expires_at": now.Add(time.Hour)}
	review := map[string]any{"version": 1, "digest": cmd["digest"], "action": "GRANT", "target": target}
	grant := "/supply/orders/" + cmd["command_id"].(ids.ID).String() + "/handover"
	list := prefix + "manager-records/" + a.ID.String() + "?account_id=" + mgr.String() + "&kind=supply-handovers"
	c.must(c.owner, "POST", grant, review, 200)
	status, raw := c.rootGet(list, pm)
	if status != 200 || !bytes.Contains(raw, []byte(cmd["command_id"].(ids.ID).String())) || bytes.Contains(raw, []byte(originalManager.String())) || bytes.Contains(raw, []byte("amount_minor")) {
		t.Fatalf("unexpected successor view %d %s", status, raw)
	}
	if status, _ = c.rootGet(path, art); status != 403 {
		t.Fatalf("revived original grant %d", status)
	}
	c.must(c.owner, "POST", grant, review, 409)
	review["version"], review["action"] = 2, "REVOKE"
	c.must(c.owner, "POST", grant, review, 200)
	status, raw = c.rootGet(list, pm)
	if status != 200 || bytes.Contains(raw, []byte(cmd["command_id"].(ids.ID).String())) {
		t.Fatalf("handover remained after revocation %d %s", status, raw)
	}
}
