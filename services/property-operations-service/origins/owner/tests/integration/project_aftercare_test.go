package integration

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"testing"
	"time"
)

func assertOwnerAftercare(t *testing.T, h *harness, o, other *owner, property ids.ID, path string, r domainkit.ProjectReceipt) {
	t.Helper()
	h.expect(h.get(o, path), 404, "")
	open := func(category string) ids.ID {
		res := h.post(o, "/maintenance", map[string]any{"property_id": property, "title": "Clean and prepare site", "description": "Prepare for occupation", "category": category, "priority": "NORMAL"})
		h.expect(res, 201, "")
		var v usecases.MaintenanceView
		res.data(t, &v)
		return v.ID
	}
	first := h.clock.now().AddDate(0, 0, 4)
	base := "/properties/" + property.String() + "/preventive-schedules"
	res := h.post(o, base, map[string]any{"title": "Inspect site drainage", "category": "PLUMBING", "interval_days": 30, "first_due_on": first.Format(time.DateOnly)})
	h.expect(res, 201, "")
	var s usecases.PreventiveView
	res.data(t, &s)
	work := domainkit.ProjectAftercareInput{Acceptance: *r.Acceptance, Digest: r.Handover.Digest, Cleaning: open("PLUMBING"), Schedule: s.ID}
	h.expect(h.post(o, path, work), 409, "")
	work.Cleaning = open("CLEANING")
	work.Acceptance = ids.New()
	h.expect(h.post(o, path, work), 409, "")
	work.Acceptance = *r.Acceptance
	h.expect(h.post(o, path, work), 201, "")
	h.expect(h.post(o, path, work), 409, "")
	h.expect(h.get(other, path), 404, "")
	for i := 0; i < 2; i++ {
		h.runJobs("maintenance-preventive-and-payments")
	}
	read := func() domainkit.ProjectAftercare {
		var v domainkit.ProjectAftercare
		res := h.get(o, path)
		h.expect(res, 200, "")
		res.data(t, &v)
		return v
	}
	v := read()
	if v.Work != work || v.Property != property || v.CleaningState != "OPEN" || v.Occurrence == nil || v.OccurrenceState == nil || *v.OccurrenceState != "TRIAGED" || v.DueOn == nil || *v.DueOn != first.Format(time.DateOnly) || v.NextDue != first.AddDate(0, 0, 30).Format(time.DateOnly) || v.ScheduleState != "ACTIVE" {
		t.Fatal(v)
	}
	if h.count(`SELECT count(*) FROM maintenance_requests WHERE preventive_schedule_id=$1`, s.ID) != 1 {
		t.Fatal("duplicate generated request")
	}
	var list []usecases.PreventiveView
	h.get(o, base).data(t, &list)
	h.expect(h.write(o, "PATCH", "/preventive-schedules/"+s.ID.String(), list[0].Version, map[string]any{"title": "Inspect site drainage", "interval_days": 30, "lead_days": 7, "next_due_on": v.NextDue, "priority": "NORMAL", "status": "PAUSED"}), 200, "")
	if next := read(); next.ScheduleState != "PAUSED" || next.Occurrence == nil || *v.Occurrence != *next.Occurrence {
		t.Fatal(next)
	}
}
