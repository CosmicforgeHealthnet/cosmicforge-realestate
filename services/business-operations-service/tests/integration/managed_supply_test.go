package integration

import (
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/business-operations-service/internal/approvals"
	businesshttp "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/business-operations-service/internal/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func TestBusinessManagedSupply(t *testing.T) {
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
	approve := func(amount int, unit ids.ID, version int64) map[string]any {
		payload := map[string]any{"source_version": version, "unit_id": unit, "listing_id": ids.New(), "listing_version": 1, "variant_id": ids.New(), "quantity": "1", "unit": "BAG", "currency": "NGN", "amount_minor": amount, "deadline": now.Add(time.Hour)}
		approval := ids.New()
		digest := commandDigest("SUPPLY_PURCHASE", a.ID, payload)
		status, raw := c.rootCall(prefix+"manager-approval-requests", map[string]any{"approval_request_id": approval, "account_id": mgr, "assignment_id": a.ID, "property_id": c.property.ID, "action": "SUPPLY_PURCHASE", "payload": payload, "digest": digest, "amount_minor": amount, "currency": "NGN", "summary": "Replacement materials"}, pm)
		if status != 201 {
			t.Fatalf("request %d %s", status, raw)
		}
		c.must(c.owner, "POST", "/manager-approval-requests/"+approval.String()+"/decision", businesshttp.ManagerApprovalDecision{Decision: "APPROVE", Version: 1}, 200)
		return map[string]any{"command_id": ids.New(), "account_id": mgr, "assignment_id": a.ID, "property_id": c.property.ID, "performed_by": mgr, "step_up": true, "capability": "maintenance:write", "action": "SUPPLY_PURCHASE", "payload": payload, "digest": digest, "approval_request_id": approval}
	}
	send := func(body map[string]any, want int) {
		t.Helper()
		got, raw := c.rootCall(prefix+"delegated-commands", body, pm)
		if got != want {
			t.Fatalf("expected %d got %d %s", want, got, raw)
		}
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
	c.must(c.owner, "POST", "/manager-assignments/"+a.ID.String()+"/revoke", businesshttp.OpsRecordTransition{Version: a.Version, Reason: "Mandate ended"}, 200)
	if status, _ := c.rootGet(path, art); status != 403 {
		t.Fatalf("revoked grant %d", status)
	}
}
