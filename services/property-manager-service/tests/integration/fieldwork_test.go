package integration

import (
	"context"
	"net/url"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/identity"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// TestFieldworkInspectionPortfolioDashboardAndOffline covers PM-06 (J09 PM
// side): versioned checklist templates; tasks only on live, fresh mandates
// (a stale projection blocks until a live source refresh); assignees within
// effective scope; inspection with consented location, severity and
// required items; separation of duties in review; rework keeps evidence;
// portfolio freshness and dashboard quick actions with reason codes; offline
// replay with receipts, stale versions and revoked mandates reconciled, and
// high-risk operations refused offline.
func TestFieldworkInspectionPortfolioDashboardAndOffline(t *testing.T) {
	k, fake := firmKit(t)
	src := newSourceDouble()
	k.Owner.Reply = src.reply
	admin, firm := activeFirm(t, k, fake, "tayo@firm.test", "RC5150")
	k.stepUp(admin, "tayo@firm.test")
	inv, token := invite(t, k, admin, firm, "ada@field.test", roleID(t, k, admin, firm, "FIELD_INSPECTOR"), "inv-ada")
	ada := k.accountAs("ada@field.test", identity.TypeStaff, map[string]any{"invitation_token": token})
	membership := k.Actor(ada, "POST", "/staff-invitations/"+inv+"/accept", "acc-ada", map[string]any{"token": token}).Data()["membership_id"].(string)
	assignment, property := ids.New(), ids.New()
	ends := time.Now().UTC().Add(60 * 24 * time.Hour)
	if err := k.Deliver(delegationConsumer(), delegationHandler(k.Kit), ownerEvent(t, "manager.assignment.created.v1", assignment, assignmentPayload(assignment, property, admin, "ACTIVE", 1, ends))); err != nil {
		t.Fatal(err)
	}
	mandate := k.scalar(`SELECT id::text FROM owner_mandates WHERE owner_assignment_id=$1`, assignment).(string)
	if _, err := k.RT.Pool.Exec(context.Background(), `UPDATE owner_mandates SET firm_id=$1,version=version+1 WHERE id=$2`, firm, mandate); err != nil {
		t.Fatal(err)
	}
	k.Actor(admin, "POST", "/firms/"+firm+"/scope-grants", "g-ada", map[string]any{"membership_id": membership, "mandate_source": "OWNER", "mandate_id": mandate, "capabilities": []string{"inspection.perform", "report.submit"}})

	tpl := k.Actor(admin, "POST", "/inspection-templates", "tpl-1", map[string]any{"firm_id": firm, "key": "ROUTINE_QUARTERLY", "name": "Quarterly routine", "kind": "ROUTINE",
		"items": []map[string]any{{"key": "roof", "label": "Roof and gutters", "type": "PASS_FAIL", "required": true}, {"key": "meter", "label": "Electricity meter", "type": "READING", "required": true},
			{"key": "notes", "label": "General notes", "type": "TEXT"}}})
	if tpl.Status != 201 || tpl.Data()["version_number"].(float64) != 1 {
		t.Fatalf("template %d %s", tpl.Status, tpl.Raw)
	}
	if r := k.Actor(ada, "POST", "/inspection-templates", "tpl-ada", map[string]any{"firm_id": firm, "key": "ADA_OWN", "name": "Not allowed", "kind": "ROUTINE",
		"items": []map[string]any{{"key": "x", "label": "Item x", "type": "TEXT"}}}); r.Status != 403 {
		t.Fatalf("firm templates need firm.manage: %d", r.Status)
	}
	if list := k.Actor(ada, "GET", "/inspection-templates", "", nil); list.Status != 200 || len(list.Items()) != 1 {
		t.Fatalf("list %s", list.Raw)
	}
	if stale := k.Actor(admin, "POST", "/inspection-templates/"+tpl.Data()["id"].(string)+"/versions", "stale-tpl", map[string]any{"items": tpl.Data()["items"], "base_version_id": ids.New()}); stale.Status != 409 {
		t.Fatalf("stale revision %s", stale.Raw)
	}
	version := tpl.Data()["version_id"].(string)
	task := func(actor ids.ID, key, kind string, extra map[string]any) domaintest.Response {
		body := map[string]any{"mandate_source": "OWNER", "mandate_id": mandate, "kind": kind, "title": "Quarterly inspection", "scheduled_start": time.Now().UTC().Add(2 * time.Hour), "duration_minutes": 60}
		for kk, v := range extra {
			body[kk] = v
		}
		return k.Actor(actor, "POST", "/field-tasks", key, body)
	}

	// A stale projection blocks mutations until verified live at the source.
	if _, err := k.RT.Pool.Exec(context.Background(), `UPDATE owner_mandates SET updated_at=now()-interval '3 days',version=version+1 WHERE id=$1`, mandate); err != nil {
		t.Fatal(err)
	}
	if _, err := k.RT.Pool.Exec(context.Background(), `UPDATE owner_mandates SET updated_at=now()-interval '3 days',version=version+1 WHERE id=$1`, mandate); err != nil {
		t.Fatal(err)
	}
	if r := task(admin, "t-stale", "INSPECTION", map[string]any{"assignee_id": ada, "template_version_id": version}); r.Status != 409 || errCode(r) != "MANDATE_STALE" {
		t.Fatalf("stale mandate: %d %s", r.Status, r.Raw)
	}
	route := "/portfolio/OWNER/" + mandate + "/refresh"
	// The test double attests the same fields as the Owner service.
	decision := map[string]any{"allowed": true, "reason": "GRANTED", "assignment_id": assignment, "permission_version": 1, "state": "ACTIVE", "expires_at": ends}
	k.Owner.Reply = func(c domaintest.Call) (int, any) { return 200, decision }
	for _, bad := range []struct {
		field string
		value any
	}{
		{"assignment_id", ids.New()}, {"expires_at", time.Now().Add(-time.Hour)}, {"permission_version", 2}, {"state", "REVOKED"}, {"reason", "ASSIGNMENT_NOT_LIVE"}, {"allowed", false},
	} {
		before := decision[bad.field]
		decision[bad.field] = bad.value
		r := k.Actor(admin, "POST", route, "bad-"+bad.field, nil)
		decision[bad.field] = before
		if r.Status != 200 || r.Data()["verified"] != false || r.Data()["capability_allowed"] != false {
			t.Fatalf("trusted %s mismatch", bad.field)
		}
	}
	// A revocation arriving between resolution and write must win.
	k.Owner.Reply = func(c domaintest.Call) (int, any) {
		if _, e := k.RT.Pool.Exec(context.Background(), `UPDATE owner_mandates SET owner_status='REVOKED',version=version+1 WHERE id=$1`, mandate); e != nil {
			t.Error(e)
		}
		return 200, decision
	}
	if r := k.Actor(admin, "POST", route, "late-reply", nil); r.Status != 409 || errCode(r) != "MANDATE_STALE" {
		t.Fatalf("late authorisation %d", r.Status)
	}
	if fresh := k.scalar(`SELECT last_verified_at IS NOT NULL FROM owner_mandates WHERE id=$1`, mandate); fresh != false {
		t.Fatal("failed refresh changed verification time")
	}
	if _, e := k.RT.Pool.Exec(context.Background(), `UPDATE owner_mandates SET owner_status='ACTIVE',version=version+1,updated_at=now()-interval '3 days' WHERE id=$1`, mandate); e != nil {
		t.Fatal(e)
	}
	k.Owner.Reply = func(c domaintest.Call) (int, any) { return 200, decision }
	if r := k.Actor(admin, "POST", "/portfolio/OWNER/"+mandate+"/refresh", "rf-1", nil); r.Status != 200 || r.Data()["verified"] != true {
		t.Fatalf("refresh %d %s", r.Status, r.Raw)
	}
	k.Owner.Reply = src.reply
	if r := task(admin, "t-nover", "INSPECTION", map[string]any{"assignee_id": ada}); r.Status != 400 {
		t.Fatalf("inspection needs a checklist version: %d", r.Status)
	}
	if r := task(admin, "t-out", "VIEWING_OPENING", map[string]any{"assignee_id": ada}); r.Status != 422 || errCode(r) != "ASSIGNEE_NOT_IN_SCOPE" {
		t.Fatalf("assignee outside scope: %d %s", r.Status, r.Raw)
	}
	tk := task(admin, "t-1", "INSPECTION", map[string]any{"assignee_id": ada, "template_version_id": version})
	if tk.Status != 201 || tk.Data()["state"] != "ASSIGNED" {
		t.Fatalf("task %d %s", tk.Status, tk.Raw)
	}
	tid := tk.Data()["id"].(string)
	path := "/field-tasks/" + tid
	openPath := "/field-tasks?limit=1&open=only&firm_id=" + firm + "&assignee_id=" + ada.String()
	if r := k.Actor(admin, "GET", openPath, "", nil); r.Status != 200 || len(r.Items()) != 1 || r.Items()[0].(map[string]any)["id"] != tid {
		t.Fatal("open drill-down")
	}
	totals := k.Actor(admin, "GET", "/dashboard?firm_id="+firm, "", nil).Data()
	if totals["workload_labels"].(map[string]any)[ada.String()] != "Firm Person" || totals["workload"].(map[string]any)[ada.String()] != float64(1) {
		t.Fatalf("invalid workload %v", totals["workload_labels"])
	}
	for _, suffix := range []string{"", "?firm_id=" + ids.New().String()} {
		if len(k.Actor(admin, "GET", "/dashboard"+suffix, "", nil).Data()["workload_labels"].(map[string]any)) != 0 {
			t.Fatal("out of workspace member label")
		}
	}
	if tk.Data()["firm_id"] != firm || k.Actor(ada, "GET", path, "", nil).Data()["firm_id"] != firm {
		t.Fatal("a firm visit must carry the authority workspace on creation and download")
	}
	ver := func() float64 { return k.Actor(admin, "GET", path, "", nil).Data()["version"].(float64) }
	if r := k.Actor(ada, "POST", path+"/cancel", "no-dispatch", map[string]any{"version": ver(), "reason": "Cancel without dispatch scope"}); r.Status != 403 {
		t.Fatalf("assignee cannot cancel: %d", r.Status)
	}
	if r := k.Actor(ada, "GET", "/field-tasks?firm_id="+firm+"&assignee_id="+ada.String(), "", nil); r.Status != 200 || len(r.Items()) != 1 {
		t.Fatalf("scoped task page: %d", r.Status)
	}
	for _, filter := range []string{"overdue=only", "firm_id=" + ids.New().String(), "assignee_id=" + admin.String()} {
		if r := k.Actor(ada, "GET", "/field-tasks?"+filter, "", nil); r.Status != 200 || len(r.Items()) != 0 {
			t.Fatalf("unexpected task match %s %d", filter, r.Status)
		}
	}
	if r := k.Actor(admin, "POST", path+"/start", "s-admin", map[string]any{"version": ver()}); r.Status != 403 {
		t.Fatalf("only the assignee starts: %d", r.Status)
	}
	if r := k.Actor(ada, "POST", path+"/start", "s-ada", map[string]any{"version": ver()}); r.Status != 200 || r.Data()["state"] != "IN_PROGRESS" {
		t.Fatalf("start %d %s", r.Status, r.Raw)
	}
	if r := k.Actor(ada, "POST", path+"/inspection", "i-nocons", map[string]any{"latitude": 6.45, "longitude": 3.39}); r.Status != 400 {
		t.Fatalf("location needs consent: %d", r.Status)
	}
	for key, sample := range map[string]map[string]any{
		"i-nopair": {"location_consented": true, "longitude": 3.39},
		"i-lat":    {"location_consented": true, "latitude": 91, "longitude": 3.39},
		"i-lng":    {"location_consented": true, "latitude": 6.45, "longitude": -181},
	} {
		if r := k.Actor(ada, "POST", path+"/inspection", key, sample); r.Status != 400 {
			t.Fatalf("invalid coordinates %s returned %d", key, r.Status)
		}
	}
	if r := k.Actor(ada, "POST", path+"/inspection", "i-1", map[string]any{"location_consented": true, "latitude": 6.45, "longitude": 3.39}); r.Status != 201 {
		t.Fatalf("inspection %d %s", r.Status, r.Raw)
	}
	inspection := k.Actor(ada, "GET", path, "", nil).Data()["inspection"].(map[string]any)
	if inspection["location_consented"] != true || inspection["latitude"] != nil || inspection["longitude"] != nil {
		t.Fatal("task should expose only the consent flag")
	}
	checks := inspection["items"].([]any)
	if len(checks) != 3 || checks[0].(map[string]any)["label"] != "Roof and gutters" || inspection["checklist_version_id"] != tpl.Data()["version_id"] {
		t.Fatal("assigned staff must receive the inspection's exact pinned checklist")
	}
	if r := k.Actor(ada, "POST", path+"/inspection/responses", "r-0", map[string]any{"item_key": "roof", "result": "FAIL"}); r.Status != 400 {
		t.Fatalf("failed item needs severity: %d", r.Status)
	}
	photo := ids.New()
	k.Actor(ada, "POST", path+"/inspection/responses", "r-1", map[string]any{"item_key": "roof", "result": "FAIL", "severity": "HIGH", "note": "Blocked gutter", "evidence_media": []ids.ID{photo}})
	if r := k.Actor(ada, "POST", path+"/submit", "sub-0", map[string]any{"version": ver()}); r.Status != 422 || errCode(r) != "INSPECTION_INCOMPLETE" {
		t.Fatalf("incomplete inspection: %d %s", r.Status, r.Raw)
	}
	if r := k.Actor(ada, "POST", path+"/inspection/finish", "f-incomplete", nil); r.Status != 422 || errCode(r) != "INSPECTION_INCOMPLETE" {
		t.Fatalf("premature finish must leave checklist editable %d %s", r.Status, r.Raw)
	}
	offline := func(key, item, result string) map[string]any {
		return map[string]any{"op": "INSPECTION_RESPONSE", "task_id": tid, "expected_version": ver(), "client_op_id": key, "recorded_at": time.Now().UTC(), "payload": map[string]any{"item_key": item, "result": result}}
	}
	batch := k.Actor(ada, "POST", "/offline-sync", "", map[string]any{"operations": []any{offline("new-finding-1", "roof", "PASS"), offline("invalid-enum-1", "meter", "OTHER"), offline("valid-meter-1", "meter", "OBSERVATION")}})
	if batch.Status != 200 {
		t.Fatalf("inspection sync %d %s", batch.Status, batch.Raw)
	}
	receipts := batch.Data()["receipts"].([]any)
	if len(receipts) != 3 || receipts[0].(map[string]any)["reason_code"] != "ITEM_ALREADY_RECORDED" || receipts[1].(map[string]any)["outcome"] != "RECONCILIATION_REQUIRED" || receipts[2].(map[string]any)["outcome"] != "APPLIED" {
		t.Fatalf("offline findings %v", receipts)
	}
	k.Actor(ada, "POST", path+"/inspection/responses", "r-2", map[string]any{"item_key": "meter", "result": "OBSERVATION", "value": "18234 kWh"})
	if r := k.Actor(ada, "POST", path+"/inspection/finish", "f-1", nil); r.Status != 200 {
		t.Fatalf("finish %d %s", r.Status, r.Raw)
	}
	if s := k.scalar(`SELECT overall_severity FROM inspections WHERE task_id=$1`, tid); s != "HIGH" {
		t.Fatalf("overall severity %v", s)
	}
	if r := k.Actor(ada, "POST", path+"/submit", "sub-1", map[string]any{"version": ver()}); r.Data()["state"] != "EVIDENCE_SUBMITTED" {
		t.Fatalf("submit %s", r.Raw)
	}
	if r := k.Actor(ada, "POST", path+"/review-start", "rv-ada", map[string]any{"version": ver()}); r.Status != 403 {
		t.Fatalf("separation of duties: %d", r.Status)
	}
	k.Actor(admin, "POST", path+"/review-start", "rv-1", map[string]any{"version": ver()})
	if r := k.Actor(ada, "POST", path+"/inspection/responses", "under-review", map[string]any{"item_key": "roof", "result": "PASS"}); r.Status < 400 || r.Status >= 500 {
		t.Fatalf("changing a finding under review must fail %d", r.Status)
	}
	if r := k.Actor(admin, "POST", path+"/review", "rw-0", map[string]any{"version": ver(), "decision": "REWORK"}); r.Status != 400 {
		t.Fatalf("rework needs a note: %d", r.Status)
	}
	if r := k.Actor(admin, "POST", path+"/review", "rw-1", map[string]any{"version": ver(), "decision": "REWORK", "note": "Photograph the gutter"}); r.Data()["state"] != "REWORK" {
		t.Fatalf("rework %s", r.Raw)
	}
	k.Actor(ada, "POST", path+"/start", "s-2", map[string]any{"version": ver()})
	if r := k.Actor(ada, "POST", path+"/inspection/responses", "roof-correction", map[string]any{"item_key": "roof", "result": "FAIL", "severity": "HIGH", "note": "North gutter blocked"}); r.Status != 200 || k.scalar(`SELECT evidence_media[1]::text FROM checklist_responses r JOIN inspections i ON i.id=r.inspection_id WHERE i.task_id=$1 AND item_key='roof'`, tid) != photo.String() {
		t.Fatalf("omitting attachments must keep original evidence %s", r.Raw)
	}
	if r := k.Actor(ada, "POST", path+"/inspection/responses", "r-rework", map[string]any{"item_key": "meter", "result": "FAIL", "severity": "CRITICAL", "note": "Exposed live wire"}); r.Status != 200 {
		t.Fatalf("correct observation %s", r.Raw)
	}
	if s := k.scalar(`SELECT finished_at IS NULL AND overall_severity IS NULL FROM inspections WHERE task_id=$1`, tid); s != true {
		t.Fatal("correction left an out-of-date summary")
	}
	if r := k.Actor(ada, "POST", path+"/inspection/finish", "f-corrected", nil); r.Status != 200 || k.scalar(`SELECT overall_severity FROM inspections WHERE task_id=$1`, tid) != "CRITICAL" {
		t.Fatalf("summary after rework %s", r.Raw)
	}
	if r := k.Actor(ada, "POST", path+"/evidence", "e-future", map[string]any{"media_id": ids.New(), "kind": "PHOTO", "captured_at": time.Now().UTC().Add(time.Hour)}); r.Status != 400 {
		t.Fatalf("no future capture times: %d", r.Status)
	}
	k.Actor(ada, "POST", path+"/evidence", "e-1", map[string]any{"media_id": ids.New(), "kind": "PHOTO", "captured_at": time.Now().UTC().Add(-time.Minute), "note": "Gutter close-up"})
	k.Actor(ada, "POST", path+"/submit", "sub-2", map[string]any{"version": ver()})
	k.Actor(admin, "POST", path+"/review-start", "rv-2", map[string]any{"version": ver()})
	done := k.Actor(admin, "POST", path+"/review", "rw-2", map[string]any{"version": ver(), "decision": "COMPLETE"})
	if done.Data()["state"] != "COMPLETED" || len(done.Data()["history"].([]any)) != 9 || len(done.Data()["evidence"].([]any)) != 1 {
		t.Fatalf("completed %s", done.Raw)
	}

	if r := k.Actor(admin, "GET", openPath, "", nil); r.Status != 200 || len(r.Items()) != 0 {
		t.Fatal("completed task included in open workload")
	}
	if r := k.Actor(admin, "GET", "/dashboard?firm_id="+firm, "", nil).Data(); len(r["workload_labels"].(map[string]any)) != 0 || len(r["workload"].(map[string]any)) != 0 {
		t.Fatal("completed assignee persisted")
	}
	// Midnight UTC is included exactly once. Historical projection and drill-down
	// use current staff visibility, not access remembered from creation.
	yesterday := k.RT.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, -1)
	if _, err := k.RT.Pool.Exec(context.Background(), "UPDATE field_tasks SET created_at=$2,completed_at=$3 WHERE id=$1", tid, yesterday.Add(-time.Second), yesterday); err != nil {
		t.Fatal(err)
	}
	points := k.Actor(ada, "GET", "/dashboard?firm_id="+firm, "", nil).Data()["activity"].([]any)
	if len(points) != 60 || points[58].(map[string]any)["created"] != float64(1) || points[59].(map[string]any)["completed"] != float64(1) || points[59].(map[string]any)["day"] != yesterday.Format(time.DateOnly) {
		t.Fatal("UTC activity")
	}
	drill := "/field-tasks?activity=COMPLETED&activity_day=" + yesterday.Format(time.DateOnly) + "&firm_id="
	if r := k.Actor(ada, "GET", drill+firm, "", nil); r.Status != 200 || len(r.Items()) != 1 || r.Items()[0].(map[string]any)["id"] != tid {
		t.Fatalf("drill %s", r.Raw)
	}
	foreign := ids.New().String()
	if r := k.Actor(ada, "GET", drill+foreign, "", nil); r.Status != 200 || len(r.Items()) != 0 {
		t.Fatal("cross firm activity")
	}
	for _, point := range k.Actor(ada, "GET", "/dashboard?firm_id="+foreign, "", nil).Data()["activity"].([]any) {
		if point.(map[string]any)["created"] != float64(0) || point.(map[string]any)["completed"] != float64(0) {
			t.Fatal("foreign activity leaked")
		}
	}
	for _, q := range []string{"open=", "open=no", "open=only&open=only", "open=only&state=CANCELLED", "assigned=unassigned&assignee_id=" + ada.String(), "activity=CREATED", "activity_day=2026-03-03", "activity=CREATED&activity_day=2026-02-29", "activity=OVERDUE&activity_day=2026-01-01"} {
		if r := k.Actor(ada, "GET", "/field-tasks?"+q, "", nil); r.Status != 400 {
			t.Fatalf("invalid activity %s", q)
		}
	}
	// Portfolio and dashboard.
	pf := k.Actor(ada, "GET", "/portfolio", "", nil).Items()
	if len(pf) != 1 || pf[0].(map[string]any)["freshness"] != "FRESH" || pf[0].(map[string]any)["source_version"].(float64) != 1 {
		t.Fatalf("portfolio %v", pf)
	}
	if wrong := k.Actor(admin, "GET", "/dashboard?firm_id="+ids.New().String(), "", nil); wrong.Status != 200 || wrong.Data()["mandates"].(map[string]any)["total"] != float64(0) || len(wrong.Data()["tasks"].(map[string]any)["by_state"].(map[string]any)) != 0 {
		t.Fatal("cross-firm summary")
	}
	if bad := k.Actor(admin, "GET", "/dashboard?firm_id=invalid", "", nil); bad.Status != 400 {
		t.Fatal("invalid firm")
	}
	staff := k.Actor(ada, "GET", "/dashboard?firm_id="+firm, "", nil).Data()
	for _, raw := range staff["quick_actions"].([]any)[0].(map[string]any)["actions"].([]any) {
		a := raw.(map[string]any)
		if a["action"] == "MAINTENANCE_CREATE" && (a["allowed"] != false || a["reason"] != "STAFF_SCOPE_REQUIRED") {
			t.Fatal("staff scope ignored", a)
		}
	}
	db := k.Actor(admin, "GET", "/dashboard", "", nil).Data()
	actions := map[string]string{}
	for _, a := range db["quick_actions"].([]any)[0].(map[string]any)["actions"].([]any) {
		a := a.(map[string]any)
		actions[a["action"].(string)] = a["reason"].(string)
	}
	if actions["MAINTENANCE_CREATE"] != "OK" || actions["LISTING_PAUSE"] != "CAPABILITY_NOT_GRANTED" || actions["HOTEL_ROOM_ASSIGN"] != "" {
		t.Fatalf("quick actions %v", actions)
	}
	if db["tasks"].(map[string]any)["by_state"].(map[string]any)["COMPLETED"].(float64) != 1 {
		t.Fatalf("dashboard %v", db["tasks"])
	}

	planned := task(admin, "unassigned-reading", "METER_READING", map[string]any{})
	if planned.Status != 201 {
		t.Fatalf("prepare unassigned reading %d", planned.Status)
	}
	// Same start times need a stable secondary key. In Lagos this UTC
	// instant already belongs to the following calendar day.
	when := time.Now().UTC().Truncate(24 * time.Hour).Add(23*time.Hour + 30*time.Minute)
	if _, err := k.RT.Pool.Exec(context.Background(), "UPDATE field_tasks SET scheduled_start=$1 WHERE id=$2 OR id=$3", when, tid, planned.Data()["id"]); err != nil {
		t.Fatal(err)
	}
	schedule := "/dashboard?firm_id=" + firm + "&calendar_limit=1&calendar_zone=Africa%2FLagos"
	page1 := k.Actor(admin, "GET", schedule, "", nil)
	if page1.Status != 200 {
		t.Fatalf("calendar %d %s", page1.Status, page1.Raw)
	}
	first := page1.Data()
	cursor, _ := first["calendar_next"].(string)
	entries := first["calendar"].([]any)
	day := when.Add(time.Hour).Format("2006-01-02")
	if len(entries) != 1 || cursor == "" || first["calendar_days"].(map[string]any)[day] != float64(2) {
		t.Fatal("expected full count and one result on first page", first["calendar_days"])
	}
	second := k.Actor(admin, "GET", schedule+"&calendar_after="+url.QueryEscape(cursor), "", nil).Data()
	next := second["calendar"].([]any)
	if len(next) != 1 || next[0].(map[string]any)["task_id"] == entries[0].(map[string]any)["task_id"] || second["calendar_next"] != nil {
		t.Fatal("invalid visit continuation")
	}
	if r := k.Actor(ada, "GET", schedule, "", nil).Data(); r["calendar_days"].(map[string]any)[day] != float64(1) || r["calendar_next"] != nil {
		t.Fatal("unassigned schedule entry leaked")
	}
	for _, suffix := range []string{"calendar_after=bad", "calendar_limit=0", "calendar_limit=501", "calendar_zone=UNKNOWN_ZONE"} {
		if r := k.Actor(admin, "GET", "/dashboard?"+suffix, "", nil); r.Status != 400 {
			t.Fatal("invalid schedule", suffix, r.Status)
		}
	}
	unassignedPath := "/field-tasks?assigned=unassigned&open=only&firm_id=" + firm
	if r := k.Actor(admin, "GET", unassignedPath, "", nil); r.Status != 200 || len(r.Items()) != 1 || r.Items()[0].(map[string]any)["id"] != planned.Data()["id"] {
		t.Fatal("unassigned list mismatch")
	}
	if k.Actor(admin, "GET", "/dashboard?firm_id="+firm, "", nil).Data()["unassigned_open"] != float64(1) {
		t.Fatal("missing unassigned work")
	}
	if r := k.Actor(ada, "GET", unassignedPath, "", nil); r.Status != 200 || len(r.Items()) != 0 || k.Actor(ada, "GET", "/dashboard?firm_id="+firm, "", nil).Data()["unassigned_open"] != float64(0) {
		t.Fatal("unassigned work leaked to inspector")
	}
	cancelled := k.Actor(admin, "POST", "/field-tasks/"+planned.Data()["id"].(string)+"/cancel", "cancel-reading", map[string]any{"version": planned.Data()["version"], "reason": "Duplicate site visit"})
	if cancelled.Status != 200 || len(k.Actor(admin, "GET", unassignedPath, "", nil).Items()) != 0 || k.Actor(admin, "GET", "/dashboard?firm_id="+firm, "", nil).Data()["unassigned_open"] != float64(0) {
		t.Fatal("cancelled reading still counted")
	}
	// Offline replay.
	meter := task(admin, "t-2", "METER_READING", map[string]any{"assignee_id": ada}).Data()
	mid := meter["id"].(string)
	op := func(id, kind string, expected any, payload map[string]any) map[string]any {
		o := map[string]any{"client_op_id": id, "op": kind, "task_id": mid, "recorded_at": time.Now().UTC().Add(-time.Minute)}
		if expected != nil {
			o["expected_version"] = expected
		}
		if payload != nil {
			o["payload"] = payload
		}
		return o
	}
	sync := func(ops ...map[string]any) []any {
		r := k.Actor(ada, "POST", "/offline-sync", "", map[string]any{"device_id": "tablet-7", "operations": ops})
		if r.Status != 200 {
			t.Fatalf("sync %d %s", r.Status, r.Raw)
		}
		return r.Data()["receipts"].([]any)
	}
	// Six callers race the same initial mutation and must receive one result.
	startOp := op("op-start-01", "TASK_START", meter["version"], nil)
	race := make(chan domaintest.Response, 6)
	for i := 0; i < cap(race); i++ {
		go func() {
			race <- k.Actor(ada, "POST", "/offline-sync", "", map[string]any{"device_id": "tablet-7", "operations": []any{startOp}})
		}()
	}
	for i := 0; i < cap(race); i++ {
		r := <-race
		if r.Status != 200 || r.Data()["receipts"].([]any)[0].(map[string]any)["outcome"] != "APPLIED" {
			t.Errorf("concurrent receipt %d %s", r.Status, r.Raw)
		}
	}
	rs := sync(startOp, op("op-photo-01", "TASK_EVIDENCE", nil, map[string]any{"media_id": ids.New(), "kind": "READING",
		"captured_at": time.Now().UTC().Add(-30 * time.Second)}), op("op-cmd-0001", "DELEGATED_COMMAND", nil, nil), op("op-stale-01", "TASK_START", meter["version"], nil))
	outcome := func(i int) string { return rs[i].(map[string]any)["outcome"].(string) }
	if outcome(0) != "APPLIED" || outcome(1) != "APPLIED" || outcome(2) != "REJECTED" || outcome(3) != "RECONCILIATION_REQUIRED" {
		t.Fatalf("receipts %v", rs)
	}
	for _, kind := range []string{"TASK_EVIDENCE", "INSPECTION_RESPONSE"} {
		stale := sync(op("op-stale-"+kind, kind, meter["version"], map[string]any{}))[0].(map[string]any)
		if stale["outcome"] != "RECONCILIATION_REQUIRED" || stale["reason_code"] != "VERSION_STALE" {
			t.Fatalf("stale %s accepted: %v", kind, stale)
		}
	}
	for _, altered := range []map[string]any{
		op("op-start-01", "TASK_SUBMIT", meter["version"], nil),
		op("op-start-01", "TASK_START", 100, nil),
		op("op-photo-01", "TASK_EVIDENCE", nil, map[string]any{"media_id": ids.New(), "kind": "READING"}),
		{"client_op_id": "op-start-01", "op": "TASK_START", "task_id": ids.New(), "recorded_at": time.Now(), "expected_version": meter["version"]},
	} {
		r := sync(altered)[0].(map[string]any)
		if r["outcome"] != "REJECTED" || r["reason_code"] != "OFFLINE_OPERATION_MISMATCH" {
			t.Fatal("altered operation reused receipt", r)
		}
	}
	if _, err := k.RT.Pool.Exec(context.Background(), `UPDATE offline_operation_receipts SET payload_digest=NULL WHERE actor_id=$1 AND client_op_id='op-photo-01'`, ada); err != nil {
		t.Fatal(err)
	}
	legacy := sync(op("op-photo-01", "TASK_EVIDENCE", nil, map[string]any{"media_id": ids.New(), "kind": "READING"}))[0].(map[string]any)
	if legacy["outcome"] != "REJECTED" || legacy["reason_code"] != "CHECK_ORIGINAL_SUBMISSION" {
		t.Fatal("unbound legacy evidence acknowledged")
	}
	if again := sync(op("op-start-01", "TASK_START", meter["version"], nil)); again[0].(map[string]any)["outcome"] != "APPLIED" {
		t.Fatalf("replay returns the receipt %v", again)
	}
	if s := k.scalar(`SELECT state FROM field_tasks WHERE id=$1`, mid); s != "IN_PROGRESS" {
		t.Fatalf("applied once: %v", s)
	}
	if n := k.scalar(`SELECT count(*) FROM field_task_history WHERE task_id=$1 AND source='OFFLINE_SYNC'`, mid).(int64); n != 1 {
		t.Fatalf("offline history %d", n)
	}
	// More than two default pages with an identical timestamp in the
	// Europe/Rome spring-forward window. A cancelled row must not leak.
	visitKeys := make([]string, 1002)
	for i := range visitKeys {
		visitKeys[i] = ids.New().String()
	}
	if _, err := k.RT.Pool.Exec(context.Background(), `INSERT INTO field_tasks
      (id,mandate_source,mandate_id,manager_owner_type,manager_owner_id,property_id,kind,capability,title,state,scheduled_start,created_by)
      SELECT key::uuid,t.mandate_source,t.mandate_id,t.manager_owner_type,t.manager_owner_id,t.property_id,t.kind,t.capability,
        'Large schedule',CASE WHEN num=1002 THEN 'CANCELLED' ELSE 'PLANNED' END,'2030-03-30 23:30:00+00',t.created_by
      FROM field_tasks t CROSS JOIN unnest($2::text[]) WITH ORDINALITY AS item(key,num) WHERE t.id=$1`, mid, visitKeys); err != nil {
		t.Fatal(err)
	}
	large := "/dashboard?firm_id=" + firm + "&calendar_zone=Europe%2FRome&from=2030-03-30T23:00:00Z&to=2030-03-31T22:00:00Z"
	link := large
	encountered := map[string]bool{}
	for i, size := range []int{500, 500, 1} {
		begin := time.Now()
		got := k.Actor(admin, "GET", link, "", nil)
		if got.Status != 200 {
			t.Fatal("large schedule", got.Status)
		}
		result := got.Data()
		visits := result["calendar"].([]any)
		if len(visits) != size || result["calendar_days"].(map[string]any)["2030-03-31"] != float64(1001) {
			t.Fatalf("page %d count %d days %v", i, len(visits), result["calendar_days"])
		}
		for _, raw := range visits {
			visit := raw.(map[string]any)
			key := visit["task_id"].(string)
			if encountered[key] || visit["state"] == "CANCELLED" {
				t.Fatal("duplicate or cancelled visit")
			}
			encountered[key] = true
		}
		t.Logf("calendar page %d of 1001 visits took %s including decoding", i+1, time.Since(begin))
		cursor, _ := result["calendar_next"].(string)
		if (cursor == "") != (i == 2) {
			t.Fatal("unexpected end of schedule")
		}
		link = large + "&calendar_after=" + url.QueryEscape(cursor)
	}
	// The source revokes while the device is offline.
	if err := k.Deliver(delegationConsumer(), delegationHandler(k.Kit), ownerEvent(t, "manager.assignment.revoked.v1", assignment, assignmentPayload(assignment, property, admin, "REVOKED", 2, ends))); err != nil {
		t.Fatal(err)
	}
	if s := k.scalar(`SELECT state FROM field_tasks WHERE id=$1`, mid); s != "CANCELLED" {
		t.Fatalf("the revocation cancels the open task: %v", s)
	}
	if n := k.scalar(`SELECT count(*) FROM field_task_history WHERE task_id=$1 AND to_state='CANCELLED' AND source='SYSTEM' AND reason='MANDATE_REVOKED'`, mid).(int64); n != 1 {
		t.Fatalf("cancellation history %d", n)
	}
	current := k.scalar(`SELECT version FROM field_tasks WHERE id=$1`, mid).(int64)
	if r := sync(op("op-submit-1", "TASK_SUBMIT", current, nil)); r[0].(map[string]any)["outcome"] != "RECONCILIATION_REQUIRED" {
		t.Fatalf("revoked mandate %v", r)
	}
	open := k.Actor(ada, "GET", "/reconciliation-tasks?state=OPEN", "", nil).Items()
	if len(open) != 6 {
		t.Fatalf("reconciliation tasks %v", open)
	}
	for _, item := range open {
		row := item.(map[string]any)
		if row["task_id"] != nil || len(row["payload"].(map[string]any)) != 0 {
			t.Fatal("revoked task data returned")
		}
	}
	for _, q := range []string{"limit=201", "state=BAD", "cursor=no", "firm_id=invalid"} {
		if r := k.Actor(ada, "GET", "/reconciliation-tasks?"+q, "", nil); r.Status != 400 {
			t.Fatalf("invalid issue query %s status %d", q, r.Status)
		}
	}
	pageQ := "/reconciliation-tasks?state=OPEN&limit=2"
	for i := 0; i < 3; i++ {
		page := k.Actor(ada, "GET", pageQ, "", nil)
		if page.Status != 200 || len(page.Items()) != 2 {
			t.Fatalf("issue page %d status %d", i, page.Status)
		}
		for j, row := range page.Items() {
			if row.(map[string]any)["id"] != open[2*i+j].(map[string]any)["id"] {
				t.Fatal("repeated or missing issue")
			}
		}
		if i < 2 {
			pageQ = "/reconciliation-tasks?state=OPEN&limit=2&cursor=" + url.QueryEscape(page.Data()["next_cursor"].(string))
		} else if page.Data()["next_cursor"] != nil {
			t.Fatal("nonterminal issue page")
		}
	}
	rid := open[0].(map[string]any)["id"].(string)
	if r := k.Actor(ada, "POST", "/reconciliation-tasks/"+rid+"/resolve", "res-1", map[string]any{"resolution": "DISCARDED", "note": "Mandate revoked by the owner"}); r.Status != 200 {
		t.Fatalf("resolve %d %s", r.Status, r.Raw)
	}
	if r := k.Actor(admin, "POST", "/reconciliation-tasks/"+open[1].(map[string]any)["id"].(string)+"/resolve", "res-x", map[string]any{"resolution": "DISCARDED", "note": "Not mine"}); r.Status != 404 {
		t.Fatalf("reconciliation tasks are the actor's own: %d", r.Status)
	}
}
