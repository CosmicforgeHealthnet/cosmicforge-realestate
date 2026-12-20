package e2e

import (
	"database/sql"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

func verifyBusinessScopedApprovals(t *testing.T, p *crossEnv) {
	t.Helper()
	b, role := prepareBusinessWithApprover(t, p, "Harbour Offices",
		"staff:approve", "roles:approve", "break_glass:review", "delegations:write")
	checker, checkerMembership := b.inviteStaff(role, "checker", "Cam Checker",
		[]string{"approvals:decide", "staff:approve", "roles:approve", "delegations:write"})
	b.verifyCompany("Harbour Offices", "RC7206136")

	t.Run("independent_approval_levels", func(t *testing.T) { b.verifyIndependentApproval(t, checker) })
	t.Run("delegation_and_emergency_scope", func(t *testing.T) { b.verifyTemporaryAuthority(t, checker, checkerMembership) })
}

func (b *bizEnv) verifyIndependentApproval(t *testing.T, checker *bizUser) {
	t.Helper()
	parent := b.t
	b.t = t
	defer func() { b.t = parent }()
	const action = "STAFF_ROLE_CHANGE"
	policy := map[string]any{
		"action": action, "scope_kind": "COMPANY", "risk": "HIGH",
		"levels": []map[string]any{
			{"capability": "staff:approve", "count": 1, "require_mfa": true},
			{"capability": "roles:approve", "count": 1, "require_mfa": true},
		},
	}
	b.must(b.owner, "POST", "/approval-policies", policy, 201)
	type approval struct {
		Version int64 `json:"version"`
		Request struct {
			ID        ids.ID `json:"id"`
			Level     int    `json:"level"`
			State     string `json:"state"`
			Decisions []any  `json:"decisions"`
		} `json:"approval"`
	}
	created := dataOf[approval](t, b.must(b.owner, "POST", "/approvals", map[string]any{
		"action": action, "risk": "HIGH", "scope_kind": "COMPANY",
		"operation": map[string]any{"resource": "role_template", "name": "Reviewed Reception Role", "capabilities": []string{"staff:read"}, "senior_emergency_eligible": false},
		"reason":    "Independent review of a scoped front-desk role",
	}, 201))
	path := "/approvals/" + created.Request.ID.String()
	input := map[string]any{"version": created.Version, "level": 0, "outcome": "APPROVED", "reason": "Reviewed the exact role proposal"}
	b.must(b.owner, "POST", path+"/decision", input, 403)
	b.stepUp(b.approver)
	key := ids.New().String()
	decision := func() approval {
		return dataOf[approval](t, mustStatus(t, send(t, "POST", b.p.gateway+"/api/v1/business"+path+"/decision",
			b.approver.access, "", input, key), 200))
	}
	first, replay := decision(), decision()
	if first.Request.ID != created.Request.ID || first.Request.Level != 1 || first.Request.State != "PENDING" ||
		len(first.Request.Decisions) != 1 || replay.Version != first.Version || len(replay.Request.Decisions) != 1 {
		t.Fatal("first approval or replay changed the independent decision sequence")
	}
	input["version"], input["level"] = first.Version, 1
	b.must(b.approver, "POST", path+"/decision", input, 403)
	last := dataOf[approval](t, b.must(checker, "POST", path+"/decision", input, 200))
	if last.Request.ID != created.Request.ID || last.Request.State != "APPROVED" || len(last.Request.Decisions) != 2 {
		t.Fatal("separate checker did not record the second decision")
	}
}

func (b *bizEnv) verifyTemporaryAuthority(t *testing.T, checker *bizUser, checkerMembership ids.ID) {
	t.Helper()
	parent := b.t
	b.t = t
	defer func() { b.t = parent }()
	type branch struct {
		ID ids.ID `json:"id"`
	}
	target := dataOf[branch](t, b.must(b.owner, "POST", "/branches", map[string]string{"name": "Night reception"}, 201))
	other := dataOf[branch](t, b.must(b.owner, "POST", "/branches", map[string]string{"name": "Other reception"}, 201))
	endpoint := "/branches/" + target.ID.String()
	now := time.Now().UTC()
	grant := map[string]any{"capability": "hierarchy:read", "scope_kind": "BRANCH", "scope_id": target.ID,
		"expires_at": now.Add(time.Hour), "inherit": true}
	delegate := map[string]any{"delegate_membership_id": checkerMembership, "grant": grant, "reason": "Temporary coverage of this reception"}
	b.must(b.owner, "POST", "/delegations", delegate, 201)
	b.must(checker, "GET", endpoint, nil, 200)
	b.must(checker, "GET", "/branches/"+other.ID.String(), nil, 403)
	next := dataOf[struct {
		StaffID ids.ID `json:"staff_id"`
	}](t, b.must(b.approver, "GET", "/staff/me", nil, 200))
	if next.StaffID.IsZero() {
		t.Fatal("missing active employee membership")
	}
	attempt := map[string]any{"delegate_membership_id": next.StaffID, "grant": grant, "reason": "Attempt to chain the borrowed authority"}
	b.must(checker, "POST", "/delegations", attempt, 403)

	emergencyInput := map[string]any{
		"scope_kind": "BRANCH", "scope_id": target.ID, "capabilities": []string{"hierarchy:read"},
		"reason": "Urgent incident review at the affected reception", "duration_seconds": 60,
	}
	b.must(b.owner, "POST", "/break-glass", emergencyInput, 403)
	emergencyInput["approval_id"] = b.approval("BREAK_GLASS_ACCESS", "break_glass:review", "", nil, "",
		withoutApproval(emergencyInput), "BRANCH", target.ID)

	// Withdraw the disposable grant to exercise the existing signed session
	// with only emergency authority. Membership and tokens stay intact.
	db, err := sql.Open("pgx", b.p.businessDB)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	result, err := db.ExecContext(t.Context(), `UPDATE po_business.staff_scope_grants SET revoked_at=now()
		WHERE organisation_id=$1 AND membership_id=(SELECT id FROM po_business.staff_memberships WHERE organisation_id=$1 AND account_id=$2)
		 AND capability='hierarchy:read' AND revoked_at IS NULL AND current_database()='property_operations_db'`, b.owner.org, b.owner.account)
	if err != nil {
		t.Fatal(err)
	}
	if changed, err := result.RowsAffected(); err != nil || changed != 1 {
		t.Fatalf("expected one disposable direct grant to be withdrawn, got %d: %v", changed, err)
	}
	b.must(checker, "GET", endpoint, nil, 403)
	b.must(b.owner, "GET", endpoint, nil, 403)
	emergency := dataOf[struct {
		ID ids.ID `json:"break_glass_id"`
	}](t, b.must(b.owner, "POST", "/break-glass", emergencyInput, 201))
	b.must(b.owner, "GET", endpoint, nil, 200)
	b.must(b.owner, "GET", "/branches/"+other.ID.String(), nil, 403)
	review := "/break-glass/" + emergency.ID.String() + "/review"
	body := map[string]string{"reason": "Independent incident review and emergency access withdrawal"}
	b.must(b.owner, "POST", review, body, 409)
	b.must(b.approver, "POST", review, body, 200)
	b.must(b.owner, "GET", endpoint, nil, 403)
}
