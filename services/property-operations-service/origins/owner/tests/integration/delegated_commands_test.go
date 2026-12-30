package integration

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// digestOf mirrors property-manager-service's command digest.
func digestOf(action string, assignment ids.ID, payload map[string]any) string {
	raw, _ := json.Marshal(map[string]any{"action": action, "assignment_id": assignment.String(), "payload": payload})
	var generic any
	_ = json.Unmarshal(raw, &generic)
	canonical, _ := json.Marshal(generic)
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:])
}

// TestDelegatedCommandsReAuthorizedAtTheOwnerSource covers the Owner side of
// PM-05: the signed receiver re-authorizes every command against the live
// assignment, its permission version and capability and the owner policy of
// the domain handler; one receipt per command id (replay, reuse refused,
// refusals read back); unimplemented actions refused explicitly; live
// authorization; digest-bound approval requests only the owner side decides,
// consumed by exactly one matching command; revocation stops commands at once.
func TestDelegatedCommandsReAuthorizedAtTheOwnerSource(t *testing.T) {
	h := newHarness(t)
	o := h.register(true)
	h.verifyIdentity(o)
	p, l := h.publishableListing(o, "7 Command Close")
	h.expect(h.post(o, "/listings/"+l.ID.String()+"/publish", nil), 200, "")
	mgrID := ids.New()
	mgr := &serviceauth.Delegation{ActorDomain: platform.DomainPropertyManager, ActorID: mgrID}
	other := &serviceauth.Delegation{ActorDomain: platform.DomainPropertyManager, ActorID: ids.New()}
	r := h.post(o, "/manager-proposals", map[string]any{"property_id": p.ID, "manager_domain": "property-manager", "manager_ref_id": mgrID, "manager_display_name": "Prime Managers",
		"role_type": "FULL_MANAGEMENT", "fee_type": "PERCENT_OF_RENT", "fee_bps": 1000, "capabilities": []string{"property.view", "listing.manage", "listing.pause", "listing.publish", "maintenance.request", "notices.issue"}})
	h.expect(r, 201, "")
	var pr usecases.ProposalView
	r.data(t, &pr)
	now := h.clock.now()
	r = h.post(o, "/manager-assignments", map[string]any{"proposal_id": pr.ID, "starts_at": now, "ends_at": now.Add(90 * 24 * time.Hour), "spend_limit_minor": 5000000, "emergency_limit_minor": 1000000, "currency": "NGN"})
	h.expect(r, 201, "")
	var as usecases.AssignmentView
	r.data(t, &as)
	h.expect(h.do(call{method: "POST", path: "/internal/v1/owner/manager-assignments/" + as.ID.String() + "/respond", as: platform.PropertyManagerService, delegate: mgr, key: key(), body: map[string]any{"decision": "ACCEPT"}}), 200, "")

	envelope := func(action, capability string, payload map[string]any) map[string]any {
		return map[string]any{"command_id": ids.New(), "assignment_id": as.ID, "property_id": p.ID, "action": action, "capability": capability, "payload": payload,
			"digest": digestOf(action, as.ID, payload), "permission_version": 1, "performed_by": ids.New(), "account_id": mgrID}
	}
	send := func(d *serviceauth.Delegation, body map[string]any) result {
		return h.do(call{method: "POST", path: "/internal/v1/owner/delegated-commands", as: platform.PropertyManagerService, delegate: d, key: key(), body: body})
	}

	// The mandate property must match the record even when the actor
	// has an independent, live mandate on that other property.
	foreign, otherListing := h.publishableListing(o, "11 Command Close")
	r = h.post(o, "/manager-proposals", map[string]any{"property_id": foreign.ID, "manager_domain": "property-manager", "manager_ref_id": mgrID, "manager_display_name": "Prime Managers", "role_type": "FULL_MANAGEMENT", "fee_type": "PERCENT_OF_RENT", "fee_bps": 1000, "capabilities": []string{"property.view", "listing.manage"}})
	h.expect(r, 201, "")
	var pr2 usecases.ProposalView
	r.data(t, &pr2)
	r = h.post(o, "/manager-assignments", map[string]any{"proposal_id": pr2.ID, "starts_at": now, "ends_at": now.Add(90 * 24 * time.Hour), "spend_limit_minor": 5000000, "emergency_limit_minor": 1000000, "currency": "NGN"})
	h.expect(r, 201, "")
	var as2 usecases.AssignmentView
	r.data(t, &as2)
	h.expect(h.do(call{method: "POST", path: internal + "/manager-assignments/" + as2.ID.String() + "/respond", as: platform.PropertyManagerService, delegate: mgr, key: key(), body: map[string]any{"decision": "ACCEPT"}}), 200, "")
	edit := map[string]any{"listing_id": otherListing.ID.String(), "version": otherListing.Version, "title": "Updated listing on Command Close"}
	h.expect(send(mgr, envelope("LISTING_EDIT", "listing.manage", edit)), 404, "")
	correct := envelope("LISTING_EDIT", "listing.manage", edit)
	correct["assignment_id"], correct["property_id"], correct["digest"] = as2.ID, foreign.ID, digestOf("LISTING_EDIT", as2.ID, edit)
	h.expect(send(mgr, correct), 201, "")
	newPrice := envelope("LISTING_PUBLISH", "listing.publish", map[string]any{"listing_id": l.ID.String(), "version": h.listing(o, l.ID).Version, "pricing_version_id": ids.New().String()})
	h.expect(send(mgr, newPrice), 409, "VERSION_CONFLICT")
	// A prior read must not pause newer content. The original, unversioned
	// request below remains supported for existing callers.
	oldListing := envelope("LISTING_PAUSE", "listing.pause", map[string]any{"listing_id": l.ID.String(), "version": h.listing(o, l.ID).Version + 1, "reason_code": "VIEWINGS_FULL"})
	h.expect(send(mgr, oldListing), 409, "VERSION_CONFLICT")
	if h.listing(o, l.ID).Status != "PUBLISHED" {
		t.Fatal("stale pause changed listing")
	}
	pause := envelope("LISTING_PAUSE", "listing.pause", map[string]any{"listing_id": l.ID.String(), "reason_code": "VIEWINGS_FULL"})
	r = send(mgr, pause)
	h.expect(r, 201, "")
	var rc usecases.CommandReceipt
	r.data(t, &rc)
	if rc.State != "COMMITTED" || h.listing(o, l.ID).Status != "PAUSED" {
		t.Fatalf("pause committed %+v", rc)
	}
	if again := send(mgr, pause); again.status != 201 {
		t.Fatalf("a resend replays the receipt: %d %s", again.status, again.body)
	}
	reused := envelope("LISTING_PAUSE", "listing.pause", map[string]any{"listing_id": l.ID.String(), "reason_code": "OTHER"})
	reused["command_id"] = pause["command_id"]
	h.expect(send(mgr, reused), 409, "COMMAND_ID_REUSED")
	forged := envelope("LISTING_PAUSE", "listing.pause", map[string]any{"listing_id": l.ID.String()})
	forged["digest"] = digestOf("LISTING_PAUSE", as.ID, map[string]any{"listing_id": ids.New().String()})
	h.expect(send(mgr, forged), 400, "INVALID_REQUEST")
	mismatch := envelope("MAINTENANCE_CREATE", "maintenance.request", map[string]any{"title": "x"})
	h.expect(send(other, mismatch), 403, "") // names another manager than the delegated actor
	mismatch["account_id"] = other.ActorID
	h.expect(send(other, mismatch), 404, "") // another manager's view of this assignment
	h.expect(h.do(call{method: "POST", path: "/internal/v1/owner/delegated-commands", as: platform.MarketplaceService, key: key(), body: pause}), 403, "")

	denied := envelope("LISTING_AVAILABILITY_CONFIRM", "availability.manage", map[string]any{"listing_id": l.ID.String()})
	h.expect(send(mgr, denied), 403, "")
	rb := h.do(call{method: "GET", path: "/internal/v1/owner/delegated-commands/" + denied["command_id"].(ids.ID).String(), as: platform.PropertyManagerService, delegate: mgr})
	h.expect(rb, 200, "")
	rb.data(t, &rc)
	if rc.State != "DENIED" {
		t.Fatalf("a refusal is read back: %+v", rc)
	}
	h.expect(h.do(call{method: "GET", path: "/internal/v1/owner/delegated-commands/" + denied["command_id"].(ids.ID).String(), as: platform.PropertyManagerService, delegate: other}), 404, "")
	h.expect(send(mgr, envelope("HOTEL_ROOM_ASSIGN", "property.view", map[string]any{"room_id": ids.New().String()})), 422, "ACTION_NOT_SUPPORTED_BY_SOURCE")
	stale := envelope("MAINTENANCE_CREATE", "maintenance.request", map[string]any{"title": "Leak"})
	stale["permission_version"] = 7
	h.expect(send(mgr, stale), 409, "PERMISSION_VERSION_CHANGED")
	leak := envelope("MAINTENANCE_CREATE", "maintenance.request", map[string]any{"title": "Kitchen leak", "description": "Water under the sink", "category": "PLUMBING", "priority": "HIGH"})
	r = send(mgr, leak)
	h.expect(r, 201, "")
	r.data(t, &rc)
	var created struct {
		ID         ids.ID `json:"id"`
		PropertyID ids.ID `json:"property_id"`
	}
	_ = json.Unmarshal(rc.Result, &created)
	if rc.State != "COMMITTED" || created.PropertyID != p.ID || h.count(`SELECT count(*) FROM maintenance_requests WHERE id=$1`, created.ID) != 1 {
		t.Fatalf("maintenance created %s", rc.Result)
	}

	authzPath := "/internal/v1/owner/manager-authorizations/" + as.ID.String() + "?property_id=" + p.ID.String() + "&capability="
	var decision usecases.ManagerAuthorizationView
	r = h.do(call{method: "GET", path: authzPath + "listing.pause", as: platform.PropertyManagerService, delegate: mgr})
	h.expect(r, 200, "")
	r.data(t, &decision)
	if !decision.Allowed || decision.PermissionVersion != 1 {
		t.Fatalf("authorization %+v", decision)
	}
	r = h.do(call{method: "GET", path: authzPath + "availability.manage", as: platform.PropertyManagerService, delegate: mgr})
	r.data(t, &decision)
	if decision.Allowed {
		t.Fatal("availability.manage is not granted")
	}

	// Approval-gated action: the owner side decides the exact digest.
	notice := map[string]any{"tenancy_id": ids.New().String(), "notice_type": "ARREARS", "summary": "Two months unpaid", "delivery_channel": "EMAIL"}
	h.expect(send(mgr, envelope("TENANCY_NOTICE", "notices.issue", notice)), 409, "APPROVAL_REQUIRED")
	approvalID := ids.New()
	h.expect(h.do(call{method: "POST", path: "/internal/v1/owner/manager-approval-requests", as: platform.PropertyManagerService, delegate: mgr, key: key(), body: map[string]any{
		"approval_request_id": approvalID, "assignment_id": as.ID, "property_id": p.ID, "action": "TENANCY_NOTICE", "payload": notice, "digest": digestOf("TENANCY_NOTICE", as.ID, notice),
		"summary": "Serve an arrears notice"}}), 201, "")
	cite := func(payload map[string]any) map[string]any {
		e := envelope("TENANCY_NOTICE", "notices.issue", payload)
		e["approval_request_id"] = approvalID
		return e
	}
	h.expect(send(mgr, cite(notice)), 409, "APPROVAL_NOT_APPROVED")
	var list []usecases.ManagerApprovalView
	r = h.get(o, "/manager-approval-requests?property_id="+p.ID.String())
	h.expect(r, 200, "")
	r.data(t, &list)
	if len(list) != 1 || list[0].State != "PENDING" {
		t.Fatalf("owner sees the request %+v", list)
	}
	h.expect(h.post(o, "/manager-approval-requests/"+approvalID.String()+"/decision", map[string]any{"decision": "APPROVE", "version": list[0].Version}), 200, "")
	var ap usecases.ManagerApprovalView
	r = h.do(call{method: "GET", path: "/internal/v1/owner/manager-approval-requests/" + approvalID.String(), as: platform.PropertyManagerService, delegate: mgr})
	r.data(t, &ap)
	if ap.State != "APPROVED" {
		t.Fatalf("manager readback %+v", ap)
	}
	changed := map[string]any{"tenancy_id": notice["tenancy_id"], "notice_type": "TERMINATION", "summary": "Two months unpaid", "delivery_channel": "EMAIL"}
	h.expect(send(mgr, cite(changed)), 409, "APPROVAL_DIGEST_MISMATCH")
	// The approval passes; the tenancy handler then applies the owner's own
	// rules (this tenancy does not exist) and nothing is consumed.
	h.expect(send(mgr, cite(notice)), 404, "")
	if n := h.count(`SELECT count(*) FROM manager_approval_requests WHERE id=$1 AND state='APPROVED'`, approvalID); n != 1 {
		t.Fatal("a refused command does not consume the approval")
	}

	// After the approval window, even a previously approved digest cannot be used.
	h.clock.advance(8 * 24 * time.Hour)
	h.expect(send(mgr, cite(notice)), 409, "APPROVAL_NOT_APPROVED")
	login, renewed := h.login(o, o.device)
	h.expect(login, 200, "")
	o.apply(renewed)
	// Revocation stops commands at once.
	h.expect(h.post(o, "/manager-assignments/"+as.ID.String()+"/revoke", map[string]any{"reason_code": "OWNER_DECISION"}), 200, "")
	h.expect(send(mgr, envelope("MAINTENANCE_CREATE", "maintenance.request", map[string]any{"title": "Late", "description": "x", "category": "PLUMBING", "priority": "LOW"})), 403, "")
}
