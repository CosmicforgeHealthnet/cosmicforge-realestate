package integration

import (
	"context"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/identity"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// TestAssignmentTypesRevocationAndForgedEvents covers S08-05, S08-08 and
// S08-09: assignment types on staff grants (one PRIMARY per mandate and
// capability, overlap warnings, restricted and time-limited types,
// explained short emergency grants); a source revocation expires PM-held
// approval requests and revokes staff grants at once; events from another
// producer or stale versions cannot create or widen a mandate.
func TestAssignmentTypesRevocationAndForgedEvents(t *testing.T) {
	k, fake := firmKit(t)
	src := newSourceDouble()
	k.Owner.Reply = src.reply
	admin, firm := activeFirm(t, k, fake, "kemi@firm.test", "RC4401")
	k.stepUp(admin, "kemi@firm.test")
	staff := func(email, key string) string {
		inv, token := invite(t, k, admin, firm, email, roleID(t, k, admin, firm, "FIELD_INSPECTOR"), key)
		acct := k.accountAs(email, identity.TypeStaff, map[string]any{"invitation_token": token})
		return k.Actor(acct, "POST", "/staff-invitations/"+inv+"/accept", "acc-"+key, map[string]any{"token": token}).Data()["membership_id"].(string)
	}
	ada, bayo := staff("ada@staff.test", "inv-ada"), staff("bayo@staff.test", "inv-bayo")
	assignment, property := ids.New(), ids.New()
	ends := time.Now().UTC().Add(60 * 24 * time.Hour)
	if err := k.Deliver(delegationConsumer(), delegationHandler(k.Kit), ownerEvent(t, "manager.assignment.created.v1", assignment, assignmentPayload(assignment, property, admin, "ACTIVE", 1, ends))); err != nil {
		t.Fatal(err)
	}
	mandate := k.scalar(`SELECT id::text FROM owner_mandates WHERE owner_assignment_id=$1`, assignment).(string)
	if _, err := k.RT.Pool.Exec(context.Background(), `UPDATE owner_mandates SET firm_id=$1,version=version+1 WHERE id=$2`, firm, mandate); err != nil {
		t.Fatal(err)
	}
	grant := func(key, member, kind string, caps []string, until *time.Time, reason string) domaintest.Response {
		body := map[string]any{"membership_id": member, "mandate_source": "OWNER", "mandate_id": mandate, "capabilities": caps}
		if kind != "" {
			body["assignment_type"] = kind
		}
		if until != nil {
			body["effective_to"] = until
		}
		if reason != "" {
			body["reason"] = reason
		}
		return k.Actor(admin, "POST", "/firms/"+firm+"/scope-grants", key, body)
	}
	if r := grant("g-ada", ada, "", []string{"inspection.perform"}, nil, ""); r.Status != 201 || r.Data()["assignment_type"] != "PRIMARY" {
		t.Fatalf("default PRIMARY %d %s", r.Status, r.Raw)
	}
	if r := grant("g-bayo-p", bayo, "PRIMARY", []string{"inspection.perform", "report.submit"}, nil, ""); r.Status != 409 || errCode(r) != "EXCLUSIVE_ASSIGNMENT_CONFLICT" {
		t.Fatalf("one PRIMARY per capability: %d %s", r.Status, r.Raw)
	}
	r := grant("g-bayo-b", bayo, "BACKUP", []string{"inspection.perform"}, nil, "")
	if r.Status != 201 || len(r.Data()["warnings"].([]any)) != 1 {
		t.Fatalf("backup with overlap warning %d %s", r.Status, r.Raw)
	}
	soon, later := time.Now().UTC().Add(24*time.Hour), time.Now().UTC().Add(5*24*time.Hour)
	for _, c := range []struct {
		key, kind string
		caps      []string
		until     *time.Time
		reason    string
	}{
		{"g-e1", "EMERGENCY", []string{"report.submit"}, &soon, ""},
		{"g-e2", "EMERGENCY", []string{"report.submit"}, &later, "Burst pipe at night"},
		{"g-t1", "TEMPORARY", []string{"report.submit"}, nil, ""},
		{"g-i1", "INSPECTION_ONLY", []string{"maintenance.coordinate"}, nil, ""},
	} {
		if got := grant(c.key, bayo, c.kind, c.caps, c.until, c.reason); got.Status != 400 {
			t.Fatalf("%s rules: %d %s", c.key, got.Status, got.Raw)
		}
	}
	if got := grant("g-e3", bayo, "EMERGENCY", []string{"report.submit"}, &soon, "Burst pipe at night"); got.Status != 201 || got.Data()["reason"] != "Burst pipe at night" {
		t.Fatalf("emergency grant %d %s", got.Status, got.Raw)
	}

	// An approval request in flight for the mandate.
	if ap := k.Actor(admin, "POST", "/approval-requests", "ap-x", map[string]any{"mandate_source": "OWNER", "mandate_id": mandate, "action": "MAINTENANCE_CREATE",
		"payload": map[string]any{"title": "Roof"}, "summary": "Roof repair needs approval"}); ap.Status != 201 {
		t.Fatalf("approval %d %s", ap.Status, ap.Raw)
	}

	// Forged and stale events cannot create or widen a mandate.
	forged := domaintest.Envelope(t, platform.MarketplaceService, "manager.assignment.created.v1", "manager_assignment", ids.New(), assignmentPayload(ids.New(), ids.New(), admin, "ACTIVE", 1, ends))
	if err := k.Deliver(delegationConsumer(), delegationHandler(k.Kit), forged); err == nil {
		t.Fatal("an owner event from another producer must be refused")
	}
	if n := k.scalar(`SELECT count(*) FROM owner_mandates`).(int64); n != 1 {
		t.Fatalf("forged event created a mandate: %d", n)
	}
	wider := assignmentPayload(assignment, property, admin, "ACTIVE", 1, ends)
	wider["capabilities"] = []string{"maintenance.request", "property.view", "payout.manage"}
	if err := k.Deliver(delegationConsumer(), delegationHandler(k.Kit), ownerEvent(t, "manager.assignment.updated.v1", assignment, wider)); err != nil {
		t.Fatal(err)
	}
	if n := k.scalar(`SELECT count(*) FROM owner_mandates WHERE id=$1 AND 'payout.manage'=ANY(capabilities)`, mandate).(int64); n != 0 {
		t.Fatal("a stale event widened the mandate")
	}

	// The source revokes: PM-held approvals expire and staff grants end now.
	if err := k.Deliver(delegationConsumer(), delegationHandler(k.Kit), ownerEvent(t, "manager.assignment.revoked.v1", assignment, assignmentPayload(assignment, property, admin, "REVOKED", 2, ends))); err != nil {
		t.Fatal(err)
	}
	if n := k.scalar(`SELECT count(*) FROM source_approval_refs WHERE mandate_id=$1 AND state='EXPIRED'`, mandate).(int64); n != 1 {
		t.Fatalf("approvals expired %d", n)
	}
	if n := k.scalar(`SELECT count(*) FROM staff_scope_grants WHERE mandate_id=$1 AND state='REVOKED' AND ended_reason='MANDATE_REVOKED'`, mandate).(int64); n != 3 {
		t.Fatalf("grants revoked %d", n)
	}
	if n := k.scalar(`SELECT count(*) FROM staff_scope_grants WHERE mandate_id=$1 AND state='ACTIVE'`, mandate).(int64); n != 0 {
		t.Fatal("no grant survives the revocation")
	}
}
