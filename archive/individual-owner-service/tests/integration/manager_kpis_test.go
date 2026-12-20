package integration

import (
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/individual-owner-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// TestManagerHospitalityKPIsForOwnAssignment covers the owner side of
// S13-03: a manager reads the short-let figures of the property it is
// assigned (the owner portfolio report's definitions) for a window inside its
// assignment; another manager, an assignment without short-let operations
// and a window outside the term are refused.
func TestManagerHospitalityKPIsForOwnAssignment(t *testing.T) {
	h := newHarness(t)
	o, l := h.shortletListing("12 Harbour View")
	h.expect(h.write(o, "PUT", "/listings/"+l.ID.String()+"/shortlet/settings", 0, shortletSettings("OFF_PLATFORM", true, false)), 200, "")
	now := h.clock.now()
	h.requestBooking(customer(), bookingBody(l, dayN(now, 2), dayN(now, 4), "Ada Guest"))
	appoint := func(role string) (*serviceauth.Delegation, usecases.AssignmentView) {
		t.Helper()
		mgr := &serviceauth.Delegation{ActorDomain: platform.DomainPropertyManager, ActorID: ids.New()}
		r := h.post(o, "/manager-proposals", map[string]any{"property_id": l.PropertyID, "manager_domain": "property-manager", "manager_ref_id": mgr.ActorID,
			"manager_display_name": "Stay Managers", "role_type": role, "fee_type": "NONE", "capabilities": []string{"property.view"}})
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
	kpis := func(mgr *serviceauth.Delegation, as usecases.AssignmentView, from, to string) result {
		return h.do(call{method: "GET", path: "/internal/v1/owner/manager-assignments/" + as.ID.String() + "/hospitality-kpis?from=" + from + "&to=" + to, as: platform.PropertyManagerService, delegate: mgr})
	}
	mgr, as := appoint("SHORTLET_OPERATIONS")
	from, to := now.Format(time.DateOnly), now.AddDate(0, 0, 10).Format(time.DateOnly)
	r := kpis(mgr, as, from, to)
	h.expect(r, 200, "")
	var out map[string]any
	r.data(t, &out)
	for _, k := range []string{"occupancy_bps", "nights_booked", "available_nights", "revenue", "adr", "bookings", "cancellations", "no_shows", "turnovers", "maintenance_spend", "read_at"} {
		if _, ok := out[k]; !ok {
			t.Fatalf("missing %s in %v", k, out)
		}
	}
	if out["definitions"] != "owner-portfolio-report-v1" || out["property_id"] != l.PropertyID.String() {
		t.Fatalf("figures %v", out)
	}
	stranger := &serviceauth.Delegation{ActorDomain: platform.DomainPropertyManager, ActorID: ids.New()}
	h.expect(kpis(stranger, as, from, to), 404, "")
	h.expect(kpis(mgr, as, now.AddDate(0, 0, -40).Format(time.DateOnly), to), 403, "")
	inspector, ias := appoint("INSPECTION_ONLY")
	h.expect(kpis(inspector, ias, from, to), 403, "")
}

// TestDelegatedShortletRateNeedsOwnerApproval covers SHORTLET_RATE (S13-01)
// at the owner: the manager's rate for one future date range applies only
// with the owner's approval of that exact payload, in the listing's own
// currency, without silently rewriting another range; other ranges stay.
func TestDelegatedShortletRateNeedsOwnerApproval(t *testing.T) {
	h := newHarness(t)
	o, l := h.shortletListing("7 Lagoon Court")
	mgr := &serviceauth.Delegation{ActorDomain: platform.DomainPropertyManager, ActorID: ids.New()}
	r := h.post(o, "/manager-proposals", map[string]any{"property_id": l.PropertyID, "manager_domain": "property-manager", "manager_ref_id": mgr.ActorID,
		"manager_display_name": "Rate Managers", "role_type": "SHORTLET_OPERATIONS", "fee_type": "NONE", "capabilities": []string{"property.view", "pricing.manage"}})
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
	h.expect(h.do(call{method: "PUT", path: api + "/listings/" + l.ID.String() + "/shortlet/rates", token: o.access, key: key(),
		body: map[string]any{"rates": []map[string]any{{"start_date": dayN(h.clock.now(), 20), "end_date": dayN(h.clock.now(), 25), "nightly_rate_minor": 6000000}}}}), 200, "")
	send := func(payload map[string]any, approval *ids.ID) result {
		body := map[string]any{"command_id": ids.New(), "assignment_id": as.ID, "property_id": l.PropertyID, "action": "SHORTLET_RATE", "capability": "pricing.manage",
			"payload": payload, "digest": digestOf("SHORTLET_RATE", as.ID, payload), "account_id": mgr.ActorID}
		if approval != nil {
			body["approval_request_id"] = *approval
		}
		return h.do(call{method: "POST", path: "/internal/v1/owner/delegated-commands", as: platform.PropertyManagerService, delegate: mgr, key: key(), body: body})
	}
	approved := func(payload map[string]any) *ids.ID {
		id := ids.New()
		h.expect(h.do(call{method: "POST", path: "/internal/v1/owner/manager-approval-requests", as: platform.PropertyManagerService, delegate: mgr, key: key(), body: map[string]any{
			"approval_request_id": id, "assignment_id": as.ID, "property_id": l.PropertyID, "action": "SHORTLET_RATE", "payload": payload, "digest": digestOf("SHORTLET_RATE", as.ID, payload),
			"summary": "Festive season rate"}}), 201, "")
		var list []usecases.ManagerApprovalView
		h.get(o, "/manager-approval-requests?property_id="+l.PropertyID.String()).data(t, &list)
		for _, a := range list {
			if a.ID == id {
				h.expect(h.post(o, "/manager-approval-requests/"+id.String()+"/decision", map[string]any{"decision": "APPROVE", "version": a.Version}), 200, "")
			}
		}
		return &id
	}
	rate := func(amount int64, currency string, from, to int) map[string]any {
		return map[string]any{"listing_id": l.ID.String(), "amount_minor": amount, "currency": currency, "start_date": dayN(h.clock.now(), from), "end_date": dayN(h.clock.now(), to)}
	}
	festive := rate(7500000, "NGN", 5, 10)
	h.expect(send(festive, nil), 409, "APPROVAL_REQUIRED")
	h.expect(send(festive, approved(festive)), 201, "")
	var rates []usecases.RateView
	h.get(o, "/listings/"+l.ID.String()+"/shortlet/rates").data(t, &rates)
	if len(rates) != 2 {
		t.Fatalf("the manager's range is added, the owner's kept: %+v", rates)
	}
	usd := rate(50000, "USD", 12, 14)
	h.expect(send(usd, approved(usd)), 422, "CURRENCY_MISMATCH")
	overlap := rate(8000000, "NGN", 22, 28)
	h.expect(send(overlap, approved(overlap)), 409, "RATE_RANGE_OVERLAPS")
}

// TestManagerReadsRentAndDepositObligations covers the owner read behind
// J08's payment readback: a manager with rent.view lists a property's rent
// and deposit obligations (amounts and the payment state read back from
// payment-service); one without it is refused.
func TestManagerReadsRentAndDepositObligations(t *testing.T) {
	h := newHarness(t)
	o := h.register(true)
	p := h.createProperty(o, "3 Ledger Close")
	appoint := func(role string) *serviceauth.Delegation {
		mgr := &serviceauth.Delegation{ActorDomain: platform.DomainPropertyManager, ActorID: ids.New()}
		r := h.post(o, "/manager-proposals", map[string]any{"property_id": p.ID, "manager_domain": "property-manager", "manager_ref_id": mgr.ActorID,
			"manager_display_name": "Ledger Managers", "role_type": role, "fee_type": "NONE"})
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
		return mgr
	}
	full := appoint("FULL_MANAGEMENT")
	for _, kind := range []string{"rent-obligations", "deposit-obligations"} {
		h.expect(h.do(call{method: "GET", path: "/internal/v1/owner/managed/properties/" + p.ID.String() + "/" + kind, as: platform.PropertyManagerService, delegate: full}), 200, "")
	}
	inspector := appoint("INSPECTION_ONLY")
	h.expect(h.do(call{method: "GET", path: "/internal/v1/owner/managed/properties/" + p.ID.String() + "/rent-obligations", as: platform.PropertyManagerService, delegate: inspector}), 403, "")

	// Further records (S21-01): professional appointments, commercial, land
	// and sale records, each under its own capability; another property is refused.
	for _, kind := range usecases.ManagedRecordKinds() {
		r := h.do(call{method: "GET", path: "/internal/v1/owner/managed/properties/" + p.ID.String() + "/" + kind, as: platform.PropertyManagerService, delegate: full})
		h.expect(r, 200, "")
		var items []map[string]any
		r.data(t, &items)
		if items == nil {
			t.Fatalf("%s: a list is returned", kind)
		}
	}
	h.expect(h.do(call{method: "GET", path: "/internal/v1/owner/managed/properties/" + p.ID.String() + "/professional-appointments", as: platform.PropertyManagerService, delegate: inspector}), 403, "")
	other := h.createProperty(o, "4 Ledger Close")
	if r := h.do(call{method: "GET", path: "/internal/v1/owner/managed/properties/" + other.ID.String() + "/sales", as: platform.PropertyManagerService, delegate: full}); r.status != 403 && r.status != 404 {
		t.Fatalf("another property's sales: %d", r.status)
	}
}
