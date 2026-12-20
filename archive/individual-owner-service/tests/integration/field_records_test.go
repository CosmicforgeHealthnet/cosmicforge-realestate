package integration

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/individual-owner-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// TestDelegatedChangeOrdersRecommendationsAndObservations covers the owner
// side of PM-08 (S11-04, S12-01, S12-02): a manager recommends a submitted
// quote (advice only); after the job is assigned, its change order applies
// at once within its per-job limit and otherwise waits for the owner, whose
// decision applies it; the accepted quote is never rewritten; a land issue
// report is an observation the owner acknowledges, never a boundary finding;
// actions the mandate does not grant (fit-out, professional appointment) are
// refused.
func TestDelegatedChangeOrdersRecommendationsAndObservations(t *testing.T) {
	h := newHarness(t)
	o := h.register(true)
	p := h.createProperty(o, "14 Fence Road")
	mgr := h.activeManager(o, p.ID, 2000000, 1000000, "NOTIFY_OWNER")
	var list []usecases.AssignmentView
	h.get(o, "/manager-assignments?status=ACTIVE").data(t, &list)
	var as usecases.AssignmentView
	for _, a := range list {
		if a.PropertyID == p.ID {
			as = a
		}
	}
	send := func(action, capability string, payload map[string]any) result {
		return h.do(call{method: "POST", path: "/internal/v1/owner/delegated-commands", as: platform.PropertyManagerService, delegate: mgr, key: key(), body: map[string]any{
			"command_id": ids.New(), "assignment_id": as.ID, "property_id": p.ID, "action": action, "capability": capability, "payload": payload,
			"digest": digestOf(action, as.ID, payload), "account_id": mgr.ActorID}})
	}

	r := h.post(o, "/maintenance", map[string]any{"property_id": p.ID, "title": "Broken gate motor", "description": "The gate does not open.", "category": "GENERAL", "priority": "NORMAL"})
	h.expect(r, 201, "")
	var m usecases.MaintenanceView
	r.data(t, &m)
	mp := "/maintenance/" + m.ID.String()
	h.expect(h.write(o, "PATCH", mp, m.Version, map[string]any{"priority": "NORMAL", "responsibility": "OWNER"}), 200, "")
	h.expect(h.post(o, mp+"/request-quotes", map[string]any{"sourcing": "SELF_SOURCED"}), 200, "")
	for _, amount := range []int{1500000, 1700000} {
		h.expect(h.post(o, mp+"/quotes", map[string]any{"provider_display_name": "Gate fixer", "scope": "Replace the motor", "amount_minor": amount, "warranty_days": 30,
			"evidence_media_ids": []ids.ID{h.media.put(o.id, "DOCUMENT", "READY")}}), 201, "")
	}
	m = h.maintenance(o, m.ID)
	cheaper := m.Quotes[0].ID
	if m.Quotes[1].AmountMinor < m.Quotes[0].AmountMinor {
		cheaper = m.Quotes[1].ID
	}
	h.expect(send("MAINTENANCE_QUOTE_RECOMMEND", "maintenance.request", map[string]any{"request_id": m.ID.String(), "quote_id": cheaper.String(), "note": "Cheaper, same warranty"}), 201, "")
	if n := h.count(`SELECT count(*) FROM maintenance_requests WHERE id=$1 AND manager_recommendation->>'quote_id'=$2 AND status='APPROVAL_PENDING'`, m.ID, cheaper.String()); n != 1 {
		t.Fatal("the recommendation is advice: recorded, nothing approved")
	}
	h.expect(h.post(o, mp+"/approve", map[string]any{"decision": "APPROVE", "quote_id": cheaper, "payment_collection": "OFF_PLATFORM"}), 200, "")

	change := func(amount int, currency string) result {
		return send("MAINTENANCE_CHANGE_ORDER", "maintenance.approve", map[string]any{"request_id": m.ID.String(), "amount_minor": amount, "currency": currency, "reason": "Rusted bracket also needs replacing"})
	}
	h.expect(change(400000, "USD"), 400, "")
	r = change(400000, "NGN")
	h.expect(r, 201, "")
	var rc usecases.CommandReceipt
	r.data(t, &rc)
	if h.count(`SELECT count(*) FROM maintenance_change_orders WHERE request_id=$1 AND status='APPROVED' AND proposed_via='MANAGER'`, m.ID) != 1 ||
		h.count(`SELECT count(*) FROM maintenance_jobs WHERE request_id=$1 AND amount_minor=1900000`, m.ID) != 1 {
		t.Fatal("within the manager's limit the change order applies")
	}
	h.expect(change(500000, "NGN"), 201, "")
	var orders []usecases.ChangeOrderView
	h.get(o, mp+"/change-orders").data(t, &orders)
	if len(orders) != 2 || orders[1].Status != "PROPOSED" {
		t.Fatalf("above the limit it waits for the owner %+v", orders)
	}
	if h.count(`SELECT count(*) FROM maintenance_quotes WHERE id=$1 AND amount_minor=1500000`, cheaper) != 1 {
		t.Fatal("the accepted quote amount is immutable")
	}
	h.expect(h.write(o, "POST", mp+"/change-orders/"+orders[1].ID.String()+"/decision", orders[1].Version, map[string]any{"decision": "APPROVE"}), 200, "")
	if h.count(`SELECT count(*) FROM maintenance_jobs WHERE request_id=$1 AND amount_minor=2400000`, m.ID) != 1 {
		t.Fatal("the owner's approval applies the change order")
	}

	// Observations: reports, acknowledged by the owner.
	h.expect(send("LAND_ISSUE_REPORT", "property.view", map[string]any{"issue_type": "ENCROACHMENT", "description": "Neighbour's fence moved two metres onto the plot"}), 201, "")
	var obs []usecases.ObservationView
	h.get(o, "/properties/"+p.ID.String()+"/observations").data(t, &obs)
	if len(obs) != 1 || obs[0].Kind != "LAND_ISSUE" || obs[0].ReportedVia != "MANAGER" || obs[0].Note == "" {
		t.Fatalf("observation %+v", obs)
	}
	h.expect(h.write(o, "POST", "/properties/"+p.ID.String()+"/observations/"+obs[0].ID.String()+"/status", obs[0].Version, map[string]any{"status": "ACKNOWLEDGED"}), 200, "")

	// Not granted by this maintenance-only mandate.
	if r := send("COMMERCIAL_FIT_OUT", "property.edit", map[string]any{"unit_id": ids.New().String(), "scope": "Partition walls"}); r.status == 201 {
		t.Fatalf("fit-out without the capability or approval: %d", r.status)
	}
	if r := send("PROFESSIONAL_REQUEST", "professionals.appoint", map[string]any{"purpose": "SURVEY", "scope": "Boundary survey", "professional_ref": ids.New(), "professional_label": "Ade Surveys"}); r.status != 403 {
		t.Fatalf("professional appointment without the capability: %d %s", r.status, r.body)
	}
}

// TestDelegatedDataRoomGrantAndRevokeForSaleDueDiligence covers S12-05 at
// the owner: on a sale's due-diligence appointment the owner appointed, a
// manager holding professionals.appoint grants purpose-limited (categories),
// time-bound data-room access and revokes it, under the owner's appointment
// rules; a manager without the capability cannot.
func TestDelegatedDataRoomGrantAndRevokeForSaleDueDiligence(t *testing.T) {
	h := newHarness(t, withPayment)
	o, l := h.saleListing("22 Survey Road")
	h.offer(customer(), l, 8000000000)
	var sales struct {
		Data []usecases.SaleView `json:"data"`
	}
	_ = json.Unmarshal(h.get(o, "/transactions/sales?property_id="+l.PropertyID.String()).body, &sales)
	sid := sales.Data[0].ID
	h.expect(h.post(o, "/transactions/sales/"+sid.String()+"/data-room", nil), 200, "")
	pro := professional()
	r := h.post(o, "/professional-appointments", map[string]any{"sale_id": sid, "purpose": "SURVEY", "scope": "Boundary survey", "professional_ref": pro.ActorID, "professional_label": "Surveyors Ltd"})
	h.expect(r, 201, "")
	var a usecases.AppointmentView
	r.data(t, &a)
	ap := "/professional-appointments/" + a.ID.String()
	h.expect(h.asProvider(pro, ap+"/provider-updates", map[string]any{"type": "QUOTE", "quote_amount_minor": 50000000, "licence_ref": "SURCON-9", "external_ref": "ps-9"}), 200, "")
	a = h.appointment(o, a.ID)
	h.expect(h.write(o, "PATCH", ap, a.Version, map[string]any{"action": "APPOINT", "fee_collection": "OFF_PLATFORM"}), 200, "")
	a = h.appointment(o, a.ID)

	appoint := func(caps []string) (*serviceauth.Delegation, usecases.AssignmentView) {
		mgr := &serviceauth.Delegation{ActorDomain: platform.DomainPropertyManager, ActorID: ids.New()}
		r := h.post(o, "/manager-proposals", map[string]any{"property_id": l.PropertyID, "manager_domain": "property-manager", "manager_ref_id": mgr.ActorID,
			"manager_display_name": "Sale Managers", "role_type": "FULL_MANAGEMENT", "fee_type": "NONE", "capabilities": caps})
		h.expect(r, 201, "")
		var pr usecases.ProposalView
		r.data(t, &pr)
		r = h.post(o, "/manager-assignments", map[string]any{"proposal_id": pr.ID, "starts_at": h.clock.now(), "ends_at": h.clock.now().Add(30 * 24 * time.Hour),
			"spend_limit_minor": 0, "emergency_limit_minor": 0, "currency": "NGN"})
		h.expect(r, 201, "")
		var as usecases.AssignmentView
		r.data(t, &as)
		h.expect(h.do(call{method: "POST", path: "/internal/v1/owner/manager-assignments/" + as.ID.String() + "/respond", as: platform.PropertyManagerService,
			delegate: mgr, key: key(), body: map[string]any{"decision": "ACCEPT"}}), 200, "")
		return mgr, as
	}
	send := func(mgr *serviceauth.Delegation, as usecases.AssignmentView, action string, payload map[string]any) result {
		return h.do(call{method: "POST", path: "/internal/v1/owner/delegated-commands", as: platform.PropertyManagerService, delegate: mgr, key: key(), body: map[string]any{
			"command_id": ids.New(), "assignment_id": as.ID, "property_id": l.PropertyID, "action": action, "capability": "professionals.appoint", "payload": payload,
			"digest": digestOf(action, as.ID, payload), "account_id": mgr.ActorID, "step_up": true}})
	}
	viewer, vas := appoint([]string{"property.view"})
	h.expect(send(viewer, vas, "PROFESSIONAL_DATA_ROOM_GRANT", map[string]any{"appointment_id": a.ID.String(), "version": a.Version, "categories": []string{"SURVEY"}}), 403, "")
	mgr, as := appoint([]string{"property.view", "professionals.appoint"})
	h.expect(send(mgr, as, "PROFESSIONAL_DATA_ROOM_GRANT", map[string]any{"appointment_id": a.ID.String(), "version": a.Version, "categories": []string{"SURVEY"}, "expires_in_days": 5}), 201, "")
	a = h.appointment(o, a.ID)
	if a.DataRoomGrantID == nil {
		t.Fatalf("granted %+v", a)
	}
	h.expect(send(mgr, as, "PROFESSIONAL_DATA_ROOM_REVOKE", map[string]any{"appointment_id": a.ID.String(), "version": a.Version}), 201, "")
	if a = h.appointment(o, a.ID); a.DataRoomGrantID != nil {
		t.Fatalf("revoked %+v", a)
	}
}

// TestDelegatedInsuranceIncidentAndKeyTransfer covers the owner handlers of
// INSURANCE_INCIDENT (a claim under the owner's policy with the manager's
// Media evidence re-checked) and ACCESS_KEY_TRANSFER (recorded only with the
// owner's approval of that exact transfer).
func TestDelegatedInsuranceIncidentAndKeyTransfer(t *testing.T) {
	h := newHarness(t)
	o := h.register(true)
	p := h.createProperty(o, "5 Cover Street")
	today := h.clock.now()
	r := h.post(o, "/insurance/policies", map[string]any{"property_id": p.ID, "product_type": "BUILDING", "insurer_name": "Safe Assurance", "policy_ref": "POL-77",
		"coverage_minor": 500000000, "currency": "NGN", "starts_on": dayN(today, -100), "ends_on": dayN(today, 40), "document_media_id": h.media.put(o.id, "DOCUMENT", "READY")})
	h.expect(r, 201, "")
	var pol usecases.PolicyView
	r.data(t, &pol)
	mgr := &serviceauth.Delegation{ActorDomain: platform.DomainPropertyManager, ActorID: ids.New()}
	r = h.post(o, "/manager-proposals", map[string]any{"property_id": p.ID, "manager_domain": "property-manager", "manager_ref_id": mgr.ActorID,
		"manager_display_name": "Cover Managers", "role_type": "FULL_MANAGEMENT", "fee_type": "NONE", "capabilities": []string{"property.view", "property.edit", "access.grant", "maintenance.request"}})
	h.expect(r, 201, "")
	var pr usecases.ProposalView
	r.data(t, &pr)
	r = h.post(o, "/manager-assignments", map[string]any{"proposal_id": pr.ID, "starts_at": h.clock.now(), "ends_at": h.clock.now().Add(30 * 24 * time.Hour),
		"spend_limit_minor": 0, "emergency_limit_minor": 0, "currency": "NGN"})
	h.expect(r, 201, "")
	var as usecases.AssignmentView
	r.data(t, &as)
	h.expect(h.do(call{method: "POST", path: "/internal/v1/owner/manager-assignments/" + as.ID.String() + "/respond", as: platform.PropertyManagerService,
		delegate: mgr, key: key(), body: map[string]any{"decision": "ACCEPT"}}), 200, "")
	send := func(action, capability string, payload map[string]any, approval *ids.ID) result {
		body := map[string]any{"command_id": ids.New(), "assignment_id": as.ID, "property_id": p.ID, "action": action, "capability": capability, "payload": payload,
			"digest": digestOf(action, as.ID, payload), "account_id": mgr.ActorID}
		if approval != nil {
			body["approval_request_id"] = *approval
		}
		return h.do(call{method: "POST", path: "/internal/v1/owner/delegated-commands", as: platform.PropertyManagerService, delegate: mgr, key: key(), body: body})
	}
	photo := h.providerMedia(mgr, "IMAGE")
	incident := map[string]any{"policy_id": pol.ID.String(), "incident_type": "WATER_DAMAGE", "occurred_at": dayN(today, -1) + "T08:00:00Z", "description": "Burst pipe flooded the kitchen",
		"claimed_minor": 1500000, "evidence_refs": []string{photo.String()}}
	r = send("INSURANCE_INCIDENT", "property.edit", incident, nil)
	h.expect(r, 201, "")
	if n := h.count(`SELECT count(*) FROM insurance_claims WHERE policy_id=$1`, pol.ID); n != 1 {
		t.Fatalf("claim filed under the owner's policy: %d", n)
	}
	// The manager's photo travels with the maintenance request; the owner's
	// own file cannot be cited as the manager's evidence.
	leak := map[string]any{"title": "Burst pipe under the sink", "description": "Water on the kitchen floor", "category": "PLUMBING", "priority": "HIGH", "evidence_media_ids": []string{photo.String()}}
	h.expect(send("MAINTENANCE_CREATE", "maintenance.request", leak, nil), 201, "")
	if n := h.count(`SELECT count(*) FROM maintenance_requests WHERE property_id=$1 AND $2::uuid = ANY(evidence_media_ids)`, p.ID, photo); n != 1 {
		t.Fatalf("the manager's photo is on the owner's maintenance request: %d", n)
	}
	foreign := map[string]any{"title": "Another leak", "description": "With the owner's own photo", "category": "PLUMBING", "priority": "LOW",
		"evidence_media_ids": []string{h.media.put(o.id, "IMAGE", "READY").String()}}
	h.expect(send("MAINTENANCE_CREATE", "maintenance.request", foreign, nil), 422, "MEDIA_NOT_OWNED")
	transfer := map[string]any{"key_id": ids.New().String(), "to": "locksmith:ade"}
	h.expect(send("ACCESS_KEY_TRANSFER", "access.grant", transfer, nil), 409, "APPROVAL_REQUIRED")
	approval := ids.New()
	h.expect(h.do(call{method: "POST", path: "/internal/v1/owner/manager-approval-requests", as: platform.PropertyManagerService, delegate: mgr, key: key(), body: map[string]any{
		"approval_request_id": approval, "assignment_id": as.ID, "property_id": p.ID, "action": "ACCESS_KEY_TRANSFER", "payload": transfer, "digest": digestOf("ACCESS_KEY_TRANSFER", as.ID, transfer),
		"summary": "Hand the gate key to the locksmith"}}), 201, "")
	var list []usecases.ManagerApprovalView
	h.get(o, "/manager-approval-requests?property_id="+p.ID.String()).data(t, &list)
	h.expect(h.post(o, "/manager-approval-requests/"+approval.String()+"/decision", map[string]any{"decision": "APPROVE", "version": list[0].Version}), 200, "")
	// The manager withdraws its own pending request; the owner can no longer decide it.
	withdrawn := ids.New()
	h.expect(h.do(call{method: "POST", path: "/internal/v1/owner/manager-approval-requests", as: platform.PropertyManagerService, delegate: mgr, key: key(), body: map[string]any{
		"approval_request_id": withdrawn, "assignment_id": as.ID, "property_id": p.ID, "action": "ACCESS_KEY_TRANSFER", "payload": map[string]any{"key_id": ids.New().String(), "to": "locksmith:bola"},
		"digest": "", "summary": "A transfer no longer needed"}}), 400, "")
	alt := map[string]any{"key_id": ids.New().String(), "to": "locksmith:bola"}
	h.expect(h.do(call{method: "POST", path: "/internal/v1/owner/manager-approval-requests", as: platform.PropertyManagerService, delegate: mgr, key: key(), body: map[string]any{
		"approval_request_id": withdrawn, "assignment_id": as.ID, "property_id": p.ID, "action": "ACCESS_KEY_TRANSFER", "payload": alt, "digest": digestOf("ACCESS_KEY_TRANSFER", as.ID, alt),
		"summary": "A transfer no longer needed"}}), 201, "")
	withdraw := func(id ids.ID) result {
		return h.do(call{method: "POST", path: "/internal/v1/owner/manager-approval-requests/" + id.String() + "/withdraw", as: platform.PropertyManagerService, delegate: mgr, key: key(), body: map[string]any{"reason": "Not needed"}})
	}
	h.expect(withdraw(withdrawn), 200, "")
	h.expect(withdraw(withdrawn), 200, "")
	h.expect(h.post(o, "/manager-approval-requests/"+withdrawn.String()+"/decision", map[string]any{"decision": "APPROVE", "version": 2}), 409, "APPROVAL_DECIDED")
	h.expect(withdraw(approval), 409, "APPROVAL_DECIDED")
	r = send("ACCESS_KEY_TRANSFER", "access.grant", transfer, &approval)
	h.expect(r, 201, "")
	if n := h.count(`SELECT count(*) FROM audit_events WHERE action='access.key_transfer_approved'`); n != 1 {
		t.Fatalf("approved transfer recorded at the owner: %d", n)
	}
}
