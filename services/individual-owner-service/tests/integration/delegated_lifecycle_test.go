package integration

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/individual-owner-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// TestDelegatedListingViewingAndTenancyCommands covers the Owner side of
// PM-07: typed listing, viewing, application and tenancy commands dispatch
// to the owner domain handlers, which apply the owner's own policy to the
// manager on the record's property (another property's records are refused);
// approval-gated actions need the owner's approval first.
func TestDelegatedListingViewingAndTenancyCommands(t *testing.T) {
	h := newHarness(t)
	o := h.register(true)
	h.verifyIdentity(o)
	p, l := h.publishableListing(o, "21 Lifecycle Road")
	h.expect(h.post(o, "/listings/"+l.ID.String()+"/publish", nil), 200, "")
	_, other := h.publishableListing(o, "22 Elsewhere Close")
	mgrID := ids.New()
	mgr := &serviceauth.Delegation{ActorDomain: platform.DomainPropertyManager, ActorID: mgrID}
	r := h.post(o, "/manager-proposals", map[string]any{"property_id": p.ID, "manager_domain": "property-manager", "manager_ref_id": mgrID, "manager_display_name": "Full Managers",
		"role_type": "FULL_MANAGEMENT", "fee_type": "PERCENT_OF_RENT", "fee_bps": 1000,
		"capabilities": []string{"property.view", "listing.manage", "listing.publish", "listing.pause", "viewings.manage", "applications.review", "applications.decide", "tenancy.manage"}})
	h.expect(r, 201, "")
	var pr usecases.ProposalView
	r.data(t, &pr)
	now := h.clock.now()
	r = h.post(o, "/manager-assignments", map[string]any{"proposal_id": pr.ID, "starts_at": now, "ends_at": now.Add(90 * 24 * time.Hour), "spend_limit_minor": 0, "emergency_limit_minor": 0, "currency": "NGN"})
	h.expect(r, 201, "")
	var as usecases.AssignmentView
	r.data(t, &as)
	h.expect(h.do(call{method: "POST", path: "/internal/v1/owner/manager-assignments/" + as.ID.String() + "/respond", as: platform.PropertyManagerService, delegate: mgr, key: key(), body: map[string]any{"decision": "ACCEPT"}}), 200, "")
	send := func(action, capability string, payload map[string]any) result {
		return h.do(call{method: "POST", path: "/internal/v1/owner/delegated-commands", as: platform.PropertyManagerService, delegate: mgr, key: key(), body: map[string]any{
			"command_id": ids.New(), "assignment_id": as.ID, "property_id": p.ID, "action": action, "capability": capability, "payload": payload,
			"digest": digestOf(action, as.ID, payload), "account_id": mgrID}})
	}
	var rc usecases.CommandReceipt

	current := h.listing(o, l.ID)
	r = send("LISTING_EDIT", "listing.manage", map[string]any{"listing_id": l.ID.String(), "version": current.Version, "title": "Bright two-bed with balcony"})
	h.expect(r, 201, "")
	r.data(t, &rc)
	if rc.State != "COMMITTED" || h.listing(o, l.ID).Title != "Bright two-bed with balcony" {
		t.Fatalf("listing edited by the manager %s", rc.Result)
	}
	start := now.Add(48 * time.Hour).Truncate(time.Hour)
	r = send("VIEWING_CREATE", "viewings.manage", map[string]any{"listing_id": l.ID.String(), "starts_at": start, "ends_at": start.Add(time.Hour), "mode": "PHYSICAL", "capacity": 2})
	h.expect(r, 201, "")
	r.data(t, &rc)
	var slot struct {
		ID ids.ID `json:"id"`
	}
	_ = json.Unmarshal(rc.Result, &slot)
	if rc.State != "COMMITTED" || slot.ID.IsZero() {
		t.Fatalf("viewing slot %s", rc.Result)
	}
	// Property-scoped lists: the owner's own records, under the same policy.
	list := func(property ids.ID, kind string) result {
		return h.do(call{method: "GET", path: "/internal/v1/owner/managed/properties/" + property.String() + "/" + kind, as: platform.PropertyManagerService, delegate: mgr})
	}
	r = list(p.ID, "listings")
	h.expect(r, 200, "")
	var listings []usecases.ListingView
	r.data(t, &listings)
	if len(listings) != 1 || listings[0].ID != l.ID {
		t.Fatalf("managed listings %s", r.body)
	}
	for _, kind := range []string{"viewings", "applications", "tenancies"} {
		h.expect(list(p.ID, kind), 200, "")
	}
	h.expect(list(p.ID, "maintenance"), 403, "")
	if r := list(other.PropertyID, "listings"); r.status != 403 && r.status != 404 {
		t.Fatalf("another property's listings: %d %s", r.status, r.body)
	}
	// The owner's policy applies on the record's property.
	h.expect(send("LISTING_EDIT", "listing.manage", map[string]any{"listing_id": other.ID.String(), "version": other.Version, "title": "Not managed by this manager"}), 404, "")
	h.expect(send("APPLICATION_DECIDE", "applications.decide", map[string]any{"application_id": ids.New().String(), "decision": "APPROVE"}), 409, "APPROVAL_REQUIRED")
	h.expect(send("TENANCY_MOVE_IN", "tenancy.manage", map[string]any{"tenancy_id": ids.New().String(), "move_in_at": now}), 404, "")
	h.expect(send("AGREEMENT_PREPARE", "agreements.manage", map[string]any{"agreement_kind": "TENANCY"}), 403, "")
}

// TestDelegatedMaintenanceSaleAndShortletCommands covers Owner PM-08/09
// dispatch: a manager-reported maintenance request moves to quoting through
// a command; sale decisions are approval-gated (and sale authority stays
// the owner's); short-let booking actions reach the booking handler.
func TestDelegatedMaintenanceSaleAndShortletCommands(t *testing.T) {
	h := newHarness(t, withPayment)
	o := h.register(true)
	p := h.createProperty(o, "30 Repair Street")
	mgr := h.activeManager(o, p.ID, 5000000, 1000000, "NOTIFY_OWNER")
	var as usecases.AssignmentView
	rr := h.get(o, "/manager-assignments?status=ACTIVE")
	var list []usecases.AssignmentView
	rr.data(t, &list)
	for _, a := range list {
		if a.PropertyID == p.ID {
			as = a
		}
	}
	if as.ID.IsZero() {
		t.Fatalf("assignment not found: %s", rr.body)
	}
	send := func(action, capability string, payload map[string]any) result {
		return h.do(call{method: "POST", path: "/internal/v1/owner/delegated-commands", as: platform.PropertyManagerService, delegate: mgr, key: key(), body: map[string]any{
			"command_id": ids.New(), "assignment_id": as.ID, "property_id": p.ID, "action": action, "capability": capability, "payload": payload,
			"digest": digestOf(action, as.ID, payload), "account_id": mgr.ActorID}})
	}
	r := send("MAINTENANCE_CREATE", "maintenance.request", map[string]any{"title": "Leaking roof", "description": "Water through the ceiling", "category": "ROOFING", "priority": "HIGH"})
	h.expect(r, 201, "")
	var rc usecases.CommandReceipt
	r.data(t, &rc)
	var created struct {
		ID ids.ID `json:"id"`
	}
	_ = json.Unmarshal(rc.Result, &created)
	m := h.maintenance(o, created.ID)
	h.expect(h.write(o, "PATCH", "/maintenance/"+created.ID.String(), m.Version, map[string]any{"priority": "HIGH", "responsibility": "OWNER"}), 200, "")
	h.expect(send("MAINTENANCE_QUOTE_REQUEST", "maintenance.request", map[string]any{"request_id": created.ID.String(), "sourcing": "PLATFORM"}), 201, "")
	if s := h.maintenance(o, created.ID).Status; s == "OPEN" {
		t.Fatalf("quotes requested through the command, status %s", s)
	}
	// Rework is the owner's completion review with a reason; before a
	// completion is submitted the owner's state rules refuse it.
	h.expect(send("MAINTENANCE_REWORK", "maintenance.request", map[string]any{"request_id": created.ID.String()}), 400, "")
	if r := send("MAINTENANCE_REWORK", "maintenance.request", map[string]any{"request_id": created.ID.String(), "reason": "Still leaking"}); r.status != 409 && r.status != 422 {
		t.Fatalf("rework before completion: %d %s", r.status, r.body)
	}
	h.expect(send("SALE_OFFER", "offers.manage", map[string]any{"sale_id": ids.New().String(), "offer_id": ids.New().String(), "decision": "ACCEPT"}), 403, "")
	h.expect(send("SHORTLET_CHECK_IN", "shortlet.manage", map[string]any{"booking_id": ids.New().String(), "version": 1}), 403, "")
	h.expect(send("SHORTLET_TURNOVER", "shortlet.manage", map[string]any{"booking_id": ids.New().String(), "job_type": "CLEANING", "scheduled_for": h.clock.now().Add(time.Hour), "assignee_type": "MANAGER"}), 403, "")
}

// TestDelegatedAccessIssueAndRevoke covers the access part of J18 at the
// owner. A manager cannot grant access to itself. Revocation by a manager
// needs access.revoke granted explicitly by the mandate (a role's defaults
// never include it). Within that authority it may withdraw a guest's access
// before the stay, with a reason, and the owner is told; it can never revoke
// access held under another mandate, an occupant's access during the stay
// (unless the credential is compromised), or anything on another owner's
// property, and its authority ends with the mandate. Approving, issuing and
// granting stay with the MFA-verified owner.
func TestDelegatedAccessIssueAndRevoke(t *testing.T) {
	h := newHarness(t)
	o, l := h.shortletListing("40 Lockbox Road")
	h.expect(h.write(o, "PUT", "/listings/"+l.ID.String()+"/shortlet/settings", 0, shortletSettings("OFF_PLATFORM", true, false)), 200, "")
	now := h.clock.now()
	booking := h.requestBooking(customer(), bookingBody(l, dayN(now, 2), dayN(now, 4), "Ada Guest"))
	checkIn, _ := time.Parse(time.DateOnly, dayN(now, 2))
	checkOut, _ := time.Parse(time.DateOnly, dayN(now, 4))

	appoint := func(role string, caps []string) (*serviceauth.Delegation, usecases.AssignmentView) {
		t.Helper()
		mgr := &serviceauth.Delegation{ActorDomain: platform.DomainPropertyManager, ActorID: ids.New()}
		r := h.post(o, "/manager-proposals", map[string]any{"property_id": l.PropertyID, "manager_domain": "property-manager", "manager_ref_id": mgr.ActorID,
			"manager_display_name": "Access Managers", "role_type": role, "fee_type": "NONE", "capabilities": caps})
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
	// A role's defaults never include access.revoke.
	r := h.post(o, "/manager-proposals", map[string]any{"property_id": l.PropertyID, "manager_domain": "property-manager", "manager_ref_id": ids.New(),
		"manager_display_name": "Defaults", "role_type": "SHORTLET_OPERATIONS", "fee_type": "NONE"})
	h.expect(r, 201, "")
	var defaults usecases.ProposalView
	r.data(t, &defaults)
	if slices.Contains(defaults.Capabilities, "access.revoke") {
		t.Fatalf("access.revoke granted by default: %v", defaults.Capabilities)
	}
	keeper, keeperAs := appoint("FULL_MANAGEMENT", []string{"property.view", "access.grant"})
	ops, opsAs := appoint("SHORTLET_OPERATIONS", []string{"property.view", "access.revoke"})

	h.secure(o) // access devices need the owner's MFA
	r = h.post(o, "/access/devices", map[string]any{"property_id": l.PropertyID, "device_type": "LOCKBOX", "label": "Side gate lockbox"})
	h.expect(r, 201, "")
	var box usecases.AccessDeviceView
	r.data(t, &box)
	send := func(mgr *serviceauth.Delegation, as usecases.AssignmentView, action, capability string, payload map[string]any) result {
		return h.do(call{method: "POST", path: "/internal/v1/owner/delegated-commands", as: platform.PropertyManagerService, delegate: mgr, key: key(), body: map[string]any{
			"command_id": ids.New(), "assignment_id": as.ID, "property_id": l.PropertyID, "action": action, "capability": capability, "payload": payload,
			"digest": digestOf(action, as.ID, payload), "account_id": mgr.ActorID}})
	}
	ownerGrant := func(body map[string]any, issue bool) usecases.GrantView {
		t.Helper()
		r := h.post(o, "/access/grants", body)
		h.expect(r, 201, "")
		var g usecases.GrantView
		r.data(t, &g)
		gp := "/access/grants/" + g.ID.String() + "/actions"
		if g.Status == "REQUESTED" {
			h.expect(h.post(o, gp, map[string]any{"action": "APPROVE"}), 200, "")
		}
		if issue {
			r = h.post(o, gp, map[string]any{"action": "ISSUE", "note": "Lockbox code given in person"})
			h.expect(r, 200, "")
			r.data(t, &g)
		}
		return g
	}
	revoke := func(mgr *serviceauth.Delegation, as usecases.AssignmentView, g usecases.GrantView, extra map[string]any) result {
		payload := map[string]any{"grant_id": g.ID.String(), "reason_code": "BOOKING_CHANGED"}
		for k, v := range extra {
			payload[k] = v
		}
		return send(mgr, as, "ACCESS_REVOKE", "access.revoke", payload)
	}

	window := map[string]any{"device_id": box.ID.String(), "relation_type": "manager_assignment", "relation_id": keeperAs.ID.String(),
		"starts_at": now.Add(24 * time.Hour), "ends_at": now.Add(72 * time.Hour)}
	// A manager cannot grant access to itself through a command either.
	h.expect(send(keeper, keeperAs, "ACCESS_ISSUE", "access.grant", window), 403, "")
	keeperGrant := ownerGrant(window, true)
	guest := map[string]any{"device_id": box.ID.String(), "relation_type": "shortlet_booking", "relation_id": booking.ID.String(),
		"starts_at": checkIn.Add(14 * time.Hour), "ends_at": checkOut}
	guestGrant := ownerGrant(guest, false)

	// Without access.revoke in the mandate the manager is refused.
	h.expect(revoke(keeper, keeperAs, guestGrant, nil), 403, "")
	// Never access held under another mandate.
	h.expect(revoke(ops, opsAs, keeperGrant, map[string]any{"compromised": true}), 403, "OTHER_MANDATE_PROTECTED")
	// Before the stay, temporary guest access may be withdrawn, and the owner is told.
	r = revoke(ops, opsAs, guestGrant, nil)
	h.expect(r, 201, "")
	if st := h.count(`SELECT count(*) FROM access_grants WHERE id=$1 AND status='REVOKED'`, guestGrant.ID); st != 1 {
		t.Fatalf("guest grant not revoked")
	}
	if n := h.count(`SELECT count(*) FROM notification_dispatches WHERE account_id=$1 AND template_key='owner.access_revoked_by_manager'`, o.id); n != 1 {
		t.Fatalf("owner told of the manager's revocation: %d", n)
	}

	// During the stay the guest is an occupant: only a compromised
	// credential may be replaced.
	stay := ownerGrant(guest, true)
	h.clock.advance(checkIn.Add(15 * time.Hour).Sub(h.clock.now()))
	h.relogin(o)
	h.expect(revoke(ops, opsAs, stay, nil), 409, "OCCUPANT_ACCESS_PROTECTED")
	r = revoke(ops, opsAs, stay, map[string]any{"compromised": true, "reason_code": "CODE_SHARED"})
	h.expect(r, 201, "")
	if st := h.count(`SELECT count(*) FROM access_grants WHERE id=$1 AND status='COMPROMISED'`, stay.ID); st != 1 {
		t.Fatalf("compromised credential not replaced")
	}

	// Another owner's property is out of reach (not even disclosed).
	other, ol := h.shortletListing("41 Other Road")
	h.secure(other)
	r = h.post(other, "/access/devices", map[string]any{"property_id": ol.PropertyID, "device_type": "LOCKBOX", "label": "Their lockbox"})
	h.expect(r, 201, "")
	var theirs usecases.AccessDeviceView
	r.data(t, &theirs)
	h.expect(h.write(other, "PUT", "/listings/"+ol.ID.String()+"/shortlet/settings", 0, shortletSettings("OFF_PLATFORM", true, false)), 200, "")
	theirBooking := h.requestBooking(customer(), bookingBody(ol, dayN(h.clock.now(), 5), dayN(h.clock.now(), 7), "Their Guest"))
	theirIn, _ := time.Parse(time.DateOnly, dayN(h.clock.now(), 5))
	theirOut, _ := time.Parse(time.DateOnly, dayN(h.clock.now(), 7))
	r = h.post(other, "/access/grants", map[string]any{"device_id": theirs.ID, "relation_type": "shortlet_booking", "relation_id": theirBooking.ID,
		"starts_at": theirIn.Add(14 * time.Hour), "ends_at": theirOut})
	h.expect(r, 201, "")
	var theirGrant usecases.GrantView
	r.data(t, &theirGrant)
	if res := revoke(ops, opsAs, theirGrant, nil); res.status < 400 {
		t.Fatalf("a manager revoked access on another owner's property: %d %s", res.status, res.body)
	}
	if st := h.count(`SELECT count(*) FROM access_grants WHERE id=$1 AND status IN ('APPROVED','REQUESTED')`, theirGrant.ID); st != 1 {
		t.Fatalf("another owner's grant changed")
	}

	// Approving and issuing stay with the owner.
	h.expect(send(ops, opsAs, "ACCESS_ISSUE", "access.grant", guest), 403, "")
	// Authority ends with the mandate.
	late := ownerGrant(map[string]any{"device_id": box.ID.String(), "relation_type": "manager_assignment", "relation_id": opsAs.ID.String(),
		"starts_at": h.clock.now().Add(time.Hour), "ends_at": h.clock.now().Add(24 * time.Hour)}, false)
	h.expect(h.post(o, "/manager-assignments/"+opsAs.ID.String()+"/revoke", map[string]any{"reason_code": "OWNER_DECISION"}), 200, "")
	if res := revoke(ops, opsAs, late, nil); res.status < 300 {
		t.Fatalf("a revoked manager kept revoking access")
	}
	// The owner still acts on grants with MFA.
	h.expect(h.post(o, "/access/grants/"+keeperGrant.ID.String()+"/actions", map[string]any{"action": "REVOKE", "compromised": true, "reason_code": "CODE_SHARED"}), 200, "")
}
