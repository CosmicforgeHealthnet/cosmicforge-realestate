package integration

import (
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// TestBusinessSourceSuspensionPartialAndFullEnd drives a two-property
// Business agreement through the Business manager_assignment lifecycle: a
// suspension pauses the agreement and appointment, resumption restores them,
// ending one property keeps the agreement active for the other, and ending
// both terminates it and releases the manager's capacity.
func TestBusinessSourceSuspensionPartialAndFullEnd(t *testing.T) {
	k, fake := firmKit(t)
	mgr, profile, book, _ := publishedManager(t, k, fake, "yaba@pm.test")
	org := ids.New()
	p1, p2 := ids.New(), ids.New()
	q := k.Service(platform.BusinessOperationsService, org, "POST", "/manager-quotes", "sq-1", map[string]any{"profile_id": profile, "price_book_id": book,
		"billing_start": time.Now().UTC().Format("2006-01-02"), "term_months": 12, "scope": []map[string]any{
			{"property_id": p1, "property_category": "RESIDENTIAL", "region_code": "NG-LA", "unit_ids": units(2)},
			{"property_id": p2, "property_category": "RESIDENTIAL", "region_code": "NG-LA", "unit_ids": units(3)}}})
	if q.Status != 201 {
		t.Fatalf("quote %d %s", q.Status, q.Raw)
	}
	ap := k.Service(platform.BusinessOperationsService, org, "POST", "/manager-appointments", "sap-1", map[string]any{"quote_id": q.Data()["id"]})
	if ap.Status != 201 {
		t.Fatalf("appointment %d %s", ap.Status, ap.Raw)
	}
	apID := ap.Data()["id"].(string)
	acc := k.Actor(mgr, "POST", "/appointment-requests/"+apID+"/accept", "sacc-1", map[string]any{"version": ap.Data()["version"]})
	if acc.Status != 200 {
		t.Fatalf("manager accepts %d %s", acc.Status, acc.Raw)
	}
	agID := acc.Data()["agreement_id"].(string)
	digest := k.Actor(mgr, "GET", "/agreements/"+agID, "", nil).Data()["digest"].(string)
	k.Actor(mgr, "POST", "/agreements/"+agID+"/accept", "sma-1", map[string]any{"digest": digest})
	if r := k.Service(platform.BusinessOperationsService, org, "POST", "/manager-agreements/"+agID+"/accept", "sba-1", map[string]any{"digest": digest}); r.Status != 200 || r.Data()["state"] != "SIGNED" {
		t.Fatalf("business accepts %d %s", r.Status, r.Raw)
	}
	a1, a2 := ids.New(), ids.New()
	for i, b := range []struct{ assignment, property ids.ID }{{a1, p1}, {a2, p2}} {
		if r := k.Service(platform.BusinessOperationsService, org, "POST", "/manager-agreements/"+agID+"/bindings", "sb-"+string(rune('a'+i)), map[string]any{"source_assignment_id": b.assignment, "property_id": b.property, "permission_version": 2, "status": "ACTIVE"}); r.Status != 201 {
			t.Fatalf("bind %d %s", r.Status, r.Raw)
		}
	}
	state := func() (string, string) {
		return k.scalar(`SELECT state FROM management_agreements WHERE id=$1`, agID).(string), k.scalar(`SELECT state FROM appointment_requests WHERE id=$1`, apID).(string)
	}
	if g, a := state(); g != "ACTIVE" || a != "ACTIVE" {
		t.Fatalf("activated %s %s", g, a)
	}
	ends := time.Now().UTC().Add(300 * 24 * time.Hour)
	event := func(assignment, property ids.ID, state string, version int64) domainkit.BusinessEvent {
		return domainkit.BusinessEvent{OrganisationID: org, TargetID: assignment, PropertyID: &property, Operation: "TRANSITIONED", State: state, Version: version,
			Snapshot: domainkit.BusinessDetail{Domain: "manager_assignment", Kind: "PROPERTY_MANAGER", Title: "Managed letting", CounterpartyReference: k.RT.PartnerReference(mgr), EndsAt: &ends, Attributes: map[string]any{"capabilities": []any{"maintenance:write"}}}}
	}
	deliver(t, k.Kit, event(a1, p1, "ACTIVE", 2))
	deliver(t, k.Kit, event(a2, p2, "ACTIVE", 2))
	if n := k.scalar(`SELECT count(*) FROM mandates WHERE agreement_id=$1`, agID).(int64); n != 2 {
		t.Fatalf("projections linked %d", n)
	}
	for _, step := range []struct {
		assignment, property ids.ID
		state                string
		version              int64
		agreement, appt      string
	}{
		{a1, p1, "SUSPENDED", 3, "SUSPENDED", "SUSPENDED"},
		{a1, p1, "ACTIVE", 4, "ACTIVE", "ACTIVE"},
		{a1, p1, "TERMINATED", 5, "ACTIVE", "ACTIVE"}, // the other property is still managed
		{a2, p2, "EXPIRED", 3, "TERMINATED", "TERMINATED"},
	} {
		deliver(t, k.Kit, event(step.assignment, step.property, step.state, step.version))
		if g, a := state(); g != step.agreement || a != step.appt {
			t.Fatalf("after %s v%d: agreement %s appointment %s", step.state, step.version, g, a)
		}
	}
	if s := k.scalar(`SELECT state FROM capacity_reservations WHERE ref_id=$1`, apID); s != "RELEASED" {
		t.Fatalf("capacity after the agreement ended %v", s)
	}
}
