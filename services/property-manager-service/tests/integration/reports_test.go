package integration

import (
	"context"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/identity"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// TestReportsSnapshotsSourceCommentsAndPerformance covers PM-10: report
// drafts snapshot the manager's own records with the mandate's source
// version and freshness; a submitted report is immutable (digest) and only
// then visible to its source; owner comments and escalations are relayed by
// the source; an ended mandate still gets its end-of-assignment report;
// performance metrics show denominators and never inflate missing data.
func TestReportsSnapshotsSourceCommentsAndPerformance(t *testing.T) {
	k, fake := firmKit(t)
	admin, firm := activeFirm(t, k, fake, "reza@firm.test", "RC7070")
	k.stepUp(admin, "reza@firm.test")
	owner := ids.New()
	assignment, property := ids.New(), ids.New()
	ends := time.Now().UTC().Add(60 * 24 * time.Hour)
	if err := k.Deliver(delegationConsumer(), delegationHandler(k.Kit), ownerEvent(t, "manager.assignment.created.v1", assignment, assignmentPayload(assignment, property, admin, "ACTIVE", 1, ends))); err != nil {
		t.Fatal(err)
	}
	mandate := k.scalar(`SELECT id::text FROM owner_mandates WHERE owner_assignment_id=$1`, assignment).(string)
	if _, err := k.RT.Pool.Exec(context.Background(), `UPDATE owner_mandates SET firm_id=$1,version=version+1 WHERE id=$2`, firm, mandate); err != nil {
		t.Fatal(err)
	}
	due := time.Now().UTC().Add(-time.Hour)
	if r := k.Actor(admin, "POST", "/field-tasks", "ft-1", map[string]any{"mandate_source": "OWNER", "mandate_id": mandate, "kind": "GENERAL", "title": "Walk the compound", "due_at": due}); r.Status != 201 {
		t.Fatalf("task %d %s", r.Status, r.Raw)
	}
	window := map[string]any{"mandate_source": "OWNER", "mandate_id": mandate, "kind": "MONTHLY", "window_start": time.Now().UTC().Add(-30 * 24 * time.Hour), "window_end": time.Now().UTC().Add(time.Hour),
		"currency": "NGN", "due_at": time.Now().UTC().Add(24 * time.Hour), "summary": "November summary"}
	rep := k.Actor(admin, "POST", "/reports", "rep-1", window)
	if rep.Status != 201 || rep.Data()["state"] != "DRAFT" || rep.Data()["freshness"] != "FRESH" || rep.Data()["source_version"].(float64) != 1 {
		t.Fatalf("report %d %s", rep.Status, rep.Raw)
	}
	content := rep.Data()["content"].(map[string]any)
	if content["tasks_by_kind_state"].(map[string]any)["GENERAL:PLANNED"].(float64) != 1 || len(content["not_held_by_pm"].([]any)) == 0 {
		t.Fatalf("snapshot %v", content)
	}
	rid := rep.Data()["id"].(string)
	src := func(method, path, key string, body any) map[string]any {
		r := ownerCall(k, owner, method, path, key, body)
		return map[string]any{"status": r.Status, "data": r.Data(), "raw": string(r.Raw)}
	}
	if got := src("GET", "/manager-reports?property_id="+property.String(), "", nil); len(got["data"].(map[string]any)["items"].([]any)) != 0 {
		t.Fatalf("a draft is not visible to the source: %v", got)
	}
	sub := k.Actor(admin, "POST", "/reports/"+rid+"/submit", "rep-s", map[string]any{"version": rep.Data()["version"], "document_media_id": ids.New()})
	if sub.Status != 200 || sub.Data()["state"] != "SUBMITTED" || sub.Data()["content_digest"] == nil {
		t.Fatalf("submit %d %s", sub.Status, sub.Raw)
	}
	if _, err := k.RT.Pool.Exec(context.Background(), `UPDATE manager_reports SET summary='changed' WHERE id=$1`, rid); err == nil {
		t.Fatal("a submitted report is immutable")
	}
	if r := k.Actor(admin, "POST", "/reports/"+rid+"/regenerate", "rep-r", map[string]any{"version": sub.Data()["version"]}); r.Status != 409 {
		t.Fatalf("no regeneration after submit: %d", r.Status)
	}
	if got := src("GET", "/manager-reports?property_id="+property.String(), "", nil); len(got["data"].(map[string]any)["items"].([]any)) != 1 {
		t.Fatalf("source sees the submitted report: %v", got)
	}
	if r := k.Service(platform.BusinessOperationsService, ids.New(), "GET", "/manager-reports/"+rid, "", nil); r.Status != 404 {
		t.Fatalf("another source: %d", r.Status)
	}
	if got := src("POST", "/manager-reports/"+rid+"/comments", "c-1", map[string]any{"kind": "ESCALATION", "body": "Gate lock still broken"}); got["status"] != 201 || got["data"].(map[string]any)["state"] != "ESCALATED" {
		t.Fatalf("escalation %v", got)
	}
	reply := k.Actor(admin, "POST", "/reports/"+rid+"/comments", "c-2", map[string]any{"body": "Locksmith booked for Monday"})
	if reply.Status != 201 || len(reply.Data()["comments"].([]any)) != 2 {
		t.Fatalf("reply %d %s", reply.Status, reply.Raw)
	}

	// Performance: denominators shown; missing data stays UNKNOWN.
	period := "&from=" + time.Now().UTC().Add(-48*time.Hour).Format(time.RFC3339) + "&to=" + time.Now().UTC().Add(48*time.Hour).Format(time.RFC3339)
	perf := k.Actor(admin, "GET", "/performance?firm_id="+firm+period, "", nil)
	if perf.Status != 200 {
		t.Fatalf("performance %d %s", perf.Status, perf.Raw)
	}
	byKey := map[string]map[string]any{}
	for _, mtr := range perf.Data()["metrics"].([]any) {
		mm := mtr.(map[string]any)
		byKey[mm["key"].(string)] = mm
	}
	if byKey["report_timeliness"]["denominator"].(float64) != 1 || byKey["report_timeliness"]["value"].(float64) != 1 ||
		byKey["maintenance_resolution"]["status"] != "UNKNOWN" || byKey["maintenance_resolution"]["value"] != nil || byKey["inspection_completion"]["status"] != "UNKNOWN" {
		t.Fatalf("metrics %v", byKey)
	}
	inv, token := invite(t, k, admin, firm, "ola@staff.test", roleID(t, k, admin, firm, "FIELD_INSPECTOR"), "inv-ola")
	ola := k.accountAs("ola@staff.test", identity.TypeStaff, map[string]any{"invitation_token": token})
	k.Actor(ola, "POST", "/staff-invitations/"+inv+"/accept", "acc-ola", map[string]any{"token": token})
	if r := k.Actor(ola, "GET", "/performance?firm_id="+firm, "", nil); r.Status != 403 {
		t.Fatalf("firm performance needs finance.view: %d", r.Status)
	}

	draft := k.Actor(admin, "POST", "/reports", "second-draft", window)
	if draft.Status != 201 {
		t.Fatalf("draft %d", draft.Status)
	}
	path := "/reports/" + draft.Data()["id"].(string)
	list := k.Actor(admin, "GET", "/reports?limit=1&firm_id="+firm, "", nil)
	if list.Status != 200 || list.Data()["has_more"] != true || len(list.Data()["items"].([]any)) != 1 {
		t.Fatalf("pagination %s", list.Raw)
	}
	if _, err := k.RT.Pool.Exec(context.Background(), `UPDATE manager_reports SET author_id=$1 WHERE id=$2`, ola, draft.Data()["id"]); err != nil {
		t.Fatal(err)
	}
	if res := k.Actor(ola, "GET", "/reports?firm_id="+firm, "", nil); res.Status != 200 || len(res.Data()["items"].([]any)) != 0 {
		t.Fatal("authorship leaked an unassigned firm report")
	}
	if r := k.Actor(admin, "GET", "/reports?offset=-1", "", nil); r.Status != 400 {
		t.Fatalf("invalid offset %d", r.Status)
	}
	// After revocation only the end-of-assignment report is possible.
	if err := k.Deliver(delegationConsumer(), delegationHandler(k.Kit), ownerEvent(t, "manager.assignment.revoked.v1", assignment, assignmentPayload(assignment, property, admin, "REVOKED", 2, ends))); err != nil {
		t.Fatal(err)
	}
	if r := k.Actor(admin, "POST", "/reports", "rep-2", window); r.Status != 403 {
		t.Fatalf("monthly report on an ended mandate: %d", r.Status)
	}
	for _, step := range []string{"regenerate", "submit"} {
		if r := k.Actor(admin, "POST", path+"/"+step, "revoked-"+step, map[string]any{"version": draft.Data()["version"]}); r.Status != 403 {
			t.Fatalf("revoked %s %d", step, r.Status)
		}
	}
	window["kind"] = "END_OF_ASSIGNMENT"
	eoa := k.Actor(admin, "POST", "/reports", "rep-3", window)
	// The revocation cancelled the open task (S08-08): the report shows it as such.
	if c, _ := eoa.Data()["content"].(map[string]any); eoa.Status != 201 || eoa.Data()["freshness"] != "NOT_LIVE" || len(c["open_tasks"].([]any)) != 0 || c["tasks_by_kind_state"].(map[string]any)["GENERAL:CANCELLED"] != 1.0 {
		t.Fatalf("end-of-assignment %d %s", eoa.Status, eoa.Raw)
	}
}
