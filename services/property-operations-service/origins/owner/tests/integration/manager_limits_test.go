package integration

import (
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// TestManagerMonthlyCapAndExplainedEmergencyApprovals covers S08-04 and
// S08-06 at the Owner source: besides the per-job limit, a manager's
// approvals are capped per calendar month (serialised on the assignment),
// and an emergency approval under ACT_WITHIN_LIMIT needs a reason.
func TestManagerMonthlyCapAndExplainedEmergencyApprovals(t *testing.T) {
	h := newHarness(t, withPayment)
	o := h.register(true)
	p := h.createProperty(o, "11 Budget Row")
	mgr := &serviceauth.Delegation{ActorDomain: platform.DomainPropertyManager, ActorID: ids.New()}
	r := h.post(o, "/manager-proposals", map[string]any{"property_id": p.ID, "manager_domain": "property-manager", "manager_ref_id": mgr.ActorID,
		"manager_display_name": "Capped Managers", "role_type": "MAINTENANCE_ONLY", "fee_type": "FIXED_MONTHLY", "fee_amount_minor": 100000, "fee_currency": "NGN",
		"capabilities": []string{"property.view", "maintenance.request", "maintenance.approve"}})
	h.expect(r, 201, "")
	var pr usecases.ProposalView
	r.data(t, &pr)
	now := h.clock.now()
	r = h.post(o, "/manager-assignments", map[string]any{"proposal_id": pr.ID, "starts_at": now, "ends_at": now.Add(90 * 24 * time.Hour), "spend_limit_minor": 6000000,
		"emergency_limit_minor": 6000000, "emergency_rule": "ACT_WITHIN_LIMIT", "currency": "NGN", "period_limit_minor": 6000000})
	h.expect(r, 201, "")
	var as usecases.AssignmentView
	r.data(t, &as)
	if as.Permissions.PeriodLimitMinor == nil || *as.Permissions.PeriodLimitMinor != 6000000 {
		t.Fatalf("period cap recorded %+v", as.Permissions)
	}
	h.expect(h.do(call{method: "POST", path: internal + "/manager-assignments/" + as.ID.String() + "/respond", as: platform.PropertyManagerService,
		delegate: mgr, key: key(), body: map[string]any{"decision": "ACCEPT"}}), 200, "")

	// A request quoted at amount, ready for approval.
	quoted := func(title, priority string, amount int64) (ids.ID, ids.ID) {
		t.Helper()
		r := h.post(o, "/maintenance", map[string]any{"property_id": p.ID, "title": title, "description": "Needs a repair.", "category": "PLUMBING", "priority": priority})
		h.expect(r, 201, "")
		var m usecases.MaintenanceView
		r.data(t, &m)
		mp := "/maintenance/" + m.ID.String()
		h.expect(h.write(o, "PATCH", mp, m.Version, map[string]any{"priority": priority, "responsibility": "OWNER"}), 200, "")
		h.expect(h.post(o, mp+"/request-quotes", map[string]any{"sourcing": "PLATFORM"}), 200, "")
		h.expect(h.asProvider(artisan(), mp+"/provider-quotes", map[string]any{"external_quote_ref": "q-" + title, "provider_display_name": "Pipe Pros", "scope": title,
			"amount_minor": amount, "currency": "NGN", "warranty_days": 30}), 200, "")
		m = h.maintenance(o, m.ID)
		return m.ID, m.Quotes[0].ID
	}
	approve := func(request, quote ids.ID, note string) result {
		body := map[string]any{"decision": "APPROVE", "quote_id": quote, "payment_collection": "PLATFORM"}
		if note != "" {
			body["note"] = note
		}
		return h.do(call{method: "POST", path: internal + "/managed/maintenance/" + request.String() + "/approve", as: platform.PropertyManagerService, delegate: mgr, key: key(), body: body})
	}

	// Emergency: within the emergency limit, but only with a reason.
	er, eq := quoted("Burst main", "EMERGENCY", 5500000)
	h.expect(approve(er, eq, ""), 400, "INVALID_REQUEST")
	if n := h.count(`SELECT count(*) FROM maintenance_approvals WHERE request_id=$1`, er); n != 0 {
		t.Fatal("no approval without a reason")
	}
	// 5.5m is within the job limit (6m) and the monthly cap (6m).
	h.expect(approve(er, eq, "Water flooding the kitchen at night"), 200, "")
	if n := h.count(`SELECT count(*) FROM maintenance_approvals WHERE request_id=$1 AND emergency AND note IS NOT NULL`, er); n != 1 {
		t.Fatal("the emergency approval is recorded with its reason")
	}
	// Within the per-job limit (6m) but over the monthly cap (5.5m + 1m > 6m).
	r1, q1 := quoted("Dripping tap", "NORMAL", 1000000)
	h.expect(approve(r1, q1, ""), 403, "PERIOD_LIMIT_EXCEEDED")
	// The owner raises the cap (a widening: owner side only).
	var current usecases.AssignmentView
	rr := h.get(o, "/manager-assignments/"+as.ID.String())
	rr.data(t, &current)
	h.expect(h.write(o, "PATCH", "/manager-assignments/"+as.ID.String(), current.Version, map[string]any{"period_limit_minor": 8000000}), 200, "")
	h.expect(approve(r1, q1, ""), 200, "")
	// The widened cap includes the two previous approvals. It must not reset
	// the committed total, even when the new approval arrives by command.
	delegated := func(id, q ids.ID, version int) result {
		payload := map[string]any{"request_id": id.String(), "decision": "APPROVE", "quote_id": q.String(), "payment_collection": "PLATFORM"}
		body := map[string]any{"command_id": ids.New(), "assignment_id": as.ID, "property_id": p.ID, "action": "MAINTENANCE_APPROVE", "capability": "maintenance.approve", "payload": payload, "digest": digestOf("MAINTENANCE_APPROVE", as.ID, payload), "permission_version": version, "performed_by": ids.New(), "account_id": mgr.ActorID}
		return h.do(call{method: "POST", path: internal + "/delegated-commands", as: platform.PropertyManagerService, delegate: mgr, key: key(), body: body})
	}
	r2, q2 := quoted("Bathroom tap", "NORMAL", 1500001)
	h.expect(delegated(r2, q2, 1), 409, "PERMISSION_VERSION_CHANGED")
	h.expect(delegated(r2, q2, 2), 403, "PERIOD_LIMIT_EXCEEDED")
	foreign := h.createProperty(o, "7 Outside Mandate")
	request := h.post(o, "/maintenance", map[string]any{"property_id": foreign.ID, "title": "Other property", "description": "Leaking pipe", "category": "PLUMBING", "priority": "NORMAL"})
	h.expect(request, 201, "")
	var other usecases.MaintenanceView
	request.data(t, &other)
	h.expect(delegated(other.ID, q2, 2), 404, "")
	r3, q3 := quoted("Replace tap", "NORMAL", 1500000)
	h.expect(delegated(r3, q3, 2), 201, "")
	h.expect(approve(r2, q2, ""), 403, "PERIOD_LIMIT_EXCEEDED")
	if h.count("SELECT count(*) FROM maintenance_approvals WHERE assignment_id=$1 AND decision='APPROVED'", as.ID) != 3 {
		t.Fatal("amended approval count")
	}

}
