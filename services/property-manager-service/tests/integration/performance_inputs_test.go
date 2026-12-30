package integration

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// TestPerformanceFromSourceDecidedCommands covers S14-03 inputs:
// maintenance resolution (create -> accepted completion, by priority),
// budget compliance (spend decisions inside the source caps vs escalated)
// and listing accuracy (source-confirmed valid listings of those reviewed),
// each with denominator and sample size from source-decided commands.
func TestPerformanceFromSourceDecidedCommands(t *testing.T) {
	k := newKit(t)
	mgr := k.Account("perf@pm.test")
	mandate, property, assignment := ids.New(), ids.New(), ids.New()
	now := time.Now().UTC()
	insert := func(action, state, reason, payload, result string, settled time.Time) {
		t.Helper()
		if _, err := k.RT.Pool.Exec(context.Background(), `INSERT INTO delegated_commands(id,command_key,actor_account_id,manager_account_id,mandate_source,mandate_id,source_assignment_id,property_id,action,source_capability,payload,digest,state,reason_code,result,created_at,settled_at)
			VALUES($1,$2,$3,$3,'OWNER',$4,$5,$6,$7,'x',$8,$9,$10,$11,$12,$13,$13)`, ids.New(), ids.New().String(), mgr, mandate, assignment, property, action, payload, strings.Repeat("a", 64),
			state, nilIfEmpty(reason), nilIfEmpty(result), settled); err != nil {
			t.Fatal(err)
		}
	}
	req1, req2 := ids.New().String(), ids.New().String()
	insert("MAINTENANCE_CREATE", "COMMITTED", "", `{"priority":"HIGH"}`, `{"id":"`+req1+`"}`, now.Add(-30*time.Hour))
	insert("MAINTENANCE_COMPLETE", "COMMITTED", "", `{"request_id":"`+req1+`"}`, `{}`, now.Add(-6*time.Hour))
	insert("MAINTENANCE_CREATE", "COMMITTED", "", `{"priority":"NORMAL"}`, `{"id":"`+req2+`"}`, now.Add(-50*time.Hour))
	insert("MAINTENANCE_COMPLETE", "COMMITTED", "", `{"request_id":"`+req2+`"}`, `{}`, now.Add(-2*time.Hour))
	insert("MAINTENANCE_APPROVE", "COMMITTED", "", `{}`, `{}`, now.Add(-time.Hour))
	insert("MAINTENANCE_CHANGE_ORDER", "COMMITTED", "", `{}`, `{"status":"APPROVED"}`, now.Add(-time.Hour))
	insert("MAINTENANCE_CHANGE_ORDER", "COMMITTED", "", `{}`, `{"status":"PROPOSED"}`, now.Add(-time.Hour))
	insert("MAINTENANCE_APPROVE", "DENIED", "APPROVAL_LIMIT_EXCEEDED", `{}`, "", now.Add(-time.Hour))
	insert("LISTING_AVAILABILITY_CONFIRM", "COMMITTED", "", `{}`, `{"content_ready":true}`, now.Add(-time.Hour))
	insert("LISTING_AVAILABILITY_CONFIRM", "COMMITTED", "", `{}`, `{"content_ready":false}`, now.Add(-time.Hour))
	insert("LISTING_AVAILABILITY_CONFIRM", "COMMITTED", "", `{}`, `{"status":"PUBLISHED"}`, now.Add(-time.Hour))

	insert("LISTING_AVAILABILITY_CONFIRM", "COMMITTED", "", `{}`, `{}`, now.Add(-time.Hour))
	for _, from := range []string{"2000-01-01T00:00:00Z", "2200-01-01T00:00:00Z"} {
		if bad := k.Actor(mgr, "GET", "/performance?from="+from, "", nil); bad.Status != 400 {
			t.Fatalf("unbounded period returned %d", bad.Status)
		}
	}
	r := k.Actor(mgr, "GET", "/performance", "", nil)
	if r.Status != 200 {
		t.Fatalf("performance %d %s", r.Status, r.Raw)
	}
	byKey := map[string]map[string]any{}
	for _, x := range r.Data()["metrics"].([]any) {
		m := x.(map[string]any)
		byKey[m["key"].(string)] = m
	}
	mr := byKey["maintenance_resolution"]
	if mr["status"] != "MEASURED" || mr["value"].(float64) != 36 || mr["sample_size"].(float64) != 2 || mr["breakdown"].(map[string]any)["HIGH"].(map[string]any)["median_hours"].(float64) != 24 {
		t.Fatalf("maintenance resolution %v", mr)
	}
	if bc := byKey["budget_compliance"]; bc["numerator"].(float64) != 2 || bc["denominator"].(float64) != 4 {
		t.Fatalf("budget compliance %v", bc)
	}
	if la := byKey["listing_accuracy"]; la["numerator"].(float64) != 2 || la["denominator"].(float64) != 3 {
		t.Fatalf("listing accuracy %v", la)
	}
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}
