package integration

import (
	"encoding/json"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"sync"
	"testing"
)

func TestBusinessConcurrentRoleVersionsAndInvitationCreation(t *testing.T) {
	h := newBusinessHTTP(t, nil)
	owner := h.user()
	h.secure(owner)
	status, raw := h.call(owner, "POST", "/roles", map[string]any{"name": "Concurrent reader", "capabilities": []string{"staff:read"}}, nil)
	if status != 201 {
		t.Fatalf("role %d %s", status, raw)
	}
	var role struct {
		Data struct {
			ID ids.ID `json:"role_id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(raw, &role)
	runTwo := func(fn func(int) int) (int, int) {
		var wg sync.WaitGroup
		results := [2]int{}
		for i := range results {
			wg.Add(1)
			go func(i int) { defer wg.Done(); results[i] = fn(i) }(i)
		}
		wg.Wait()
		return results[0], results[1]
	}
	a, b := runTwo(func(i int) int {
		status, _ := h.call(owner, "PATCH", "/roles/"+role.Data.ID.String(), map[string]any{"version": 1, "name": "Concurrent role version", "capabilities": []string{"staff:read"}}, map[string]string{"Idempotency-Key": ids.New().String()})
		return status
	})
	if !((a == 201 && b == 409) || (a == 409 && b == 201)) {
		t.Fatalf("role version race %d %d", a, b)
	}
	invitation := map[string]any{"email": "race-invite@example.test", "role_id": role.Data.ID, "scope_kind": "COMPANY", "reason": "Concurrent staff invitation", "grants": []map[string]any{{"capability": "staff:read", "scope_kind": "COMPANY", "inherit": true}}}
	a, b = runTwo(func(i int) int {
		status, _ := h.call(owner, "POST", "/staff", invitation, map[string]string{"Idempotency-Key": ids.New().String()})
		return status
	})
	if !((a == 201 && b == 409) || (a == 409 && b == 201)) {
		t.Fatalf("duplicate invite race %d %d", a, b)
	}
}

func TestBusinessConcurrentApprovalDecisionsCommitOnce(t *testing.T) {
	h := newBusinessHTTP(t, nil)
	owner, b, c := h.user(), h.user(), h.user()
	for _, u := range []*businessUser{owner, b, c} {
		h.secure(u)
	}
	for _, u := range []*businessUser{b, c} {
		h.join(u, owner, []string{"approvals:decide", "staff:approve"})
	}
	policy := map[string]any{"action": "STAFF_ROLE_CHANGE", "risk": "HIGH", "scope_kind": "COMPANY", "levels": []map[string]any{{"capability": "staff:approve", "count": 1, "require_mfa": true}}}
	if status, raw := h.call(owner, "POST", "/approval-policies", policy, nil); status != 201 {
		t.Fatalf("policy %d %s", status, raw)
	}
	status, raw := h.call(owner, "POST", "/approvals", map[string]any{"action": "STAFF_ROLE_CHANGE", "scope_kind": "COMPANY", "operation": map[string]any{"resource": "role_template", "name": "Reader", "capabilities": []string{"staff:read"}}, "reason": "Concurrent decision certification"}, nil)
	if status != 201 {
		t.Fatalf("request %d %s", status, raw)
	}
	var response struct {
		Data struct {
			Approval struct {
				ID ids.ID `json:"id"`
			} `json:"approval"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &response); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	results := [2]int{}
	for i, u := range []*businessUser{b, c} {
		wg.Add(1)
		go func(i int, u *businessUser) {
			defer wg.Done()
			results[i], _ = h.call(u, "POST", "/approvals/"+response.Data.Approval.ID.String()+"/decision", map[string]any{"version": 1, "level": 0, "outcome": "APPROVED", "reason": "Evidence confirmed independently"}, nil)
		}(i, u)
	}
	wg.Wait()
	if !((results[0] == 200 && results[1] == 409) || (results[0] == 409 && results[1] == 200)) {
		t.Fatalf("concurrent decisions %v", results)
	}
	var count int
	if err := h.db.Pool.QueryRow(t.Context(), `SELECT count(*) FROM approval_decisions WHERE request_id=$1`, response.Data.Approval.ID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("decision count %d %v", count, err)
	}
}
