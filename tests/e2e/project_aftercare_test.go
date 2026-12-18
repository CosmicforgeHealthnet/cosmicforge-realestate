package e2e

import (
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func exerciseProjectAftercare(t *testing.T, b *bizEnv, source string, r domainkit.ProjectReceipt) {
	t.Helper()
	const cleaning = "/housekeeping/tasks"
	const plans = "/preventive-maintenance"
	path := source + "/handover/aftercare"
	b.must(b.owner, "GET", path, nil, 404)
	clean := b.opsCreate(b.owner, cleaning, map[string]any{"scope_id": b.property, "subject_id": b.unit, "kind": "DEEP_CLEAN", "title": "Post-construction deep cleaning"})
	first := time.Now().UTC().Add(-time.Hour)
	schedule := b.opsCreate(b.owner, plans, map[string]any{"scope_id": b.property, "subject_id": b.unit, "kind": "SERVICE", "title": "Monthly water pump service", "starts_at": first, "attributes": map[string]any{"interval_days": 30}})
	in := domainkit.ProjectAftercareInput{Acceptance: ids.New(), Digest: r.Handover.Digest, Cleaning: clean.ID, Schedule: schedule.ID}
	b.must(b.owner, "POST", path, in, 409)
	in.Acceptance = *r.Acceptance
	linked := dataOf[domainkit.ProjectAftercare](t, b.must(b.owner, "POST", path, in, 201))
	if linked.Work != in || linked.CleaningState != "PLANNED" || linked.Property != b.property {
		t.Fatalf("invalid handover linkage %+v", linked)
	}
	b.must(b.owner, "POST", path, in, 409)
	clean = b.opsMove(b.owner, cleaning, clean, map[string]any{"action": "ASSIGN", "assignee_id": b.owner.account})
	clean = b.opsMove(b.owner, cleaning, clean, map[string]any{"action": "START"})
	proof := b.p.upload(b.owner.access, "DOCUMENT", "cleaning.pdf", "application/pdf", pdf("Post-construction deep cleaning and site inspection checklist"), map[string]any{"document_type": "SURVEY_REPORT"})
	clean = b.opsMove(b.owner, cleaning, clean, map[string]any{"action": "SUBMIT_INSPECTION", "evidence_refs": []ids.ID{proof}})
	b.must(b.owner, "POST", cleaning+"/"+clean.ID.String()+"/transitions", map[string]any{"version": clean.Version, "action": "PASS", "reason": "Self inspection not permitted"}, 403)
	b.opsMove(b.approver, cleaning, clean, map[string]any{"action": "PASS"})
	read := func() domainkit.ProjectAftercare {
		return dataOf[domainkit.ProjectAftercare](t, b.must(b.owner, "GET", path, nil, 200))
	}
	// Exercise crash recovery too. A restart can pick up the due plan but
	// cannot create a second work order for the same date.
	b.p.restartWorker(platform.BusinessOperationsService)
	eventually(t, 90*time.Second, "preventive service after handover", func() bool {
		if read().Occurrence != nil {
			return true
		}
		time.Sleep(time.Second)
		return false
	})
	current := read()
	if current.Work != in || current.CleaningState != "DONE" || current.Occurrence == nil || current.OccurrenceState == nil || *current.OccurrenceState != "DRAFT" || current.DueOn == nil || *current.DueOn != first.Format(time.DateOnly) || current.IntervalDays != 30 || current.NextDue != first.AddDate(0, 0, 30).Format(time.DateOnly) {
		t.Fatalf("missing cleaning or preventive evidence %+v", current)
	}
	if order := b.opsGet("/work-orders/" + current.Occurrence.String()); order.ID != *current.Occurrence || order.State != "DRAFT" {
		t.Fatal(order)
	}
	schedule = b.opsGet(plans + "/" + schedule.ID.String())
	b.opsMove(b.owner, plans, schedule, map[string]any{"action": "PAUSE"})
	if paused := read(); paused.ScheduleState != "PAUSED" || paused.Occurrence == nil || *paused.Occurrence != *current.Occurrence {
		t.Fatal(paused)
	}
}
