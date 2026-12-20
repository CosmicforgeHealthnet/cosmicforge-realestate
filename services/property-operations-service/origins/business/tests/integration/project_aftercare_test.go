package integration

import (
	businesshttp "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"testing"
	"time"
)

func assertBusinessAftercare(t *testing.T, c *commercialHarness, path string, r domainkit.ProjectReceipt) {
	t.Helper()
	c.must(c.owner, "GET", path, nil, 404)
	c.grant(c.approver, "room_status:inspect")
	const cleaning = "/housekeeping/tasks"
	const plans = "/preventive-maintenance"
	task := opsRec(c, c.owner, "POST", cleaning, businesshttp.OpsRecordCreate{ScopeID: &c.property.ID, SubjectID: &c.unit.ID, Kind: "DEEP_CLEAN", Title: "Prepare for move-in", Reason: "Post-construction cleaning"}, 201)
	first := time.Now().UTC().Add(-time.Hour)
	plan := businesshttp.OpsRecordCreate{ScopeID: &c.property.ID, SubjectID: &c.unit.ID, Kind: "SERVICE", Title: "Service water pump", StartsAt: &first, Reason: "Monthly maintenance", Attributes: map[string]any{"interval_days": 0}}
	opsRec(c, c.owner, "POST", plans, plan, 400)
	plan.Attributes = map[string]any{"last_work_order_id": ids.New()}
	opsRec(c, c.owner, "POST", plans, plan, 400)
	plan.Attributes = map[string]any{"interval_days": 30}
	sched := opsRec(c, c.owner, "POST", plans, plan, 201)
	work := domainkit.ProjectAftercareInput{Acceptance: *r.Acceptance, Digest: r.Handover.Digest, Cleaning: task.ID, Schedule: ids.New()}
	c.must(c.owner, "POST", path, work, 409)
	work.Schedule = sched.ID
	work.Acceptance = ids.New()
	c.must(c.owner, "POST", path, work, 409)
	work.Acceptance = *r.Acceptance
	v := commercialData[domainkit.ProjectAftercare](t, c.must(c.owner, "POST", path, work, 201))
	if v.CleaningState != "PLANNED" || v.Occurrence != nil {
		t.Fatal(v)
	}
	c.must(c.owner, "POST", path, work, 409)
	task = opsMove(c, c.owner, cleaning, task, businesshttp.OpsRecordTransition{Action: "ASSIGN", AssigneeID: &c.owner.registered.AccountID}, 200)
	task = opsMove(c, c.owner, cleaning, task, businesshttp.OpsRecordTransition{Action: "START"}, 200)
	task = opsMove(c, c.owner, cleaning, task, businesshttp.OpsRecordTransition{Action: "SUBMIT_INSPECTION", EvidenceRefs: []ids.ID{ids.New()}}, 200)
	opsMove(c, c.owner, cleaning, task, businesshttp.OpsRecordTransition{Action: "PASS"}, 403)
	opsMove(c, c.approver, cleaning, task, businesshttp.OpsRecordTransition{Action: "PASS"}, 200)
	for i := 0; i < 2; i++ {
		if e := c.domain.ProcessOperations(t.Context(), 100); e != nil {
			t.Fatal(e)
		}
	}
	read := func() domainkit.ProjectAftercare {
		return commercialData[domainkit.ProjectAftercare](t, c.must(c.owner, "GET", path, nil, 200))
	}
	v = read()
	if v.Work != work || v.Property != c.property.ID || v.CleaningState != "DONE" || v.ScheduleState != "ACTIVE" || v.DueOn == nil || *v.DueOn != first.Format(time.DateOnly) || v.IntervalDays != 30 || v.NextDue != first.AddDate(0, 0, 30).Format(time.DateOnly) || v.Occurrence == nil || v.OccurrenceState == nil || *v.OccurrenceState != "DRAFT" {
		t.Fatal(v)
	}
	sched.Version++
	opsMove(c, c.owner, plans, sched, businesshttp.OpsRecordTransition{Action: "PAUSE", Attributes: map[string]any{"next_due_on": first.Format(time.DateOnly)}}, 400)
	opsMove(c, c.owner, plans, sched, businesshttp.OpsRecordTransition{Action: "PAUSE"}, 200)
	if after := read(); after.ScheduleState != "PAUSED" || after.Occurrence == nil || *v.Occurrence != *after.Occurrence {
		t.Fatal(after)
	}
}
