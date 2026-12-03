package integration

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// TestHospitalityReportLabelsSourceKPIs covers S13-03: a HOSPITALITY report
// reads the source's KPIs for its own assignment and window and labels every
// value — SOURCE_VERIFIED with the source definitions and read time,
// UNAVAILABLE when the source has none (never estimated), and other
// currencies never added to the report currency. When the source cannot be
// reached the KPIs are UNAVAILABLE, not zero.
func TestHospitalityReportLabelsSourceKPIs(t *testing.T) {
	k, fake := firmKit(t)
	admin, firm := activeFirm(t, k, fake, "tola@firm.test", "RC7171")
	k.stepUp(admin, "tola@firm.test")
	assignment, property := ids.New(), ids.New()
	ends := time.Now().UTC().Add(60 * 24 * time.Hour)
	if err := k.Deliver(delegationConsumer(), delegationHandler(k.Kit), ownerEvent(t, "manager.assignment.created.v1", assignment, assignmentPayload(assignment, property, admin, "ACTIVE", 1, ends))); err != nil {
		t.Fatal(err)
	}
	mandate := k.scalar(`SELECT id::text FROM owner_mandates WHERE owner_assignment_id=$1`, assignment).(string)
	if _, err := k.RT.Pool.Exec(context.Background(), `UPDATE owner_mandates SET firm_id=$1,version=version+1 WHERE id=$2`, firm, mandate); err != nil {
		t.Fatal(err)
	}
	up := true
	k.Owner.Reply = func(c domaintest.Call) (int, any) {
		if !strings.HasSuffix(c.Path, "/manager-assignments/"+assignment.String()+"/hospitality-kpis") {
			return 200, map[string]any{}
		}
		if !up {
			return 503, map[string]any{"code": "UNAVAILABLE", "message": "down"}
		}
		return 200, map[string]any{"read_at": time.Now().UTC(), "definitions": "owner-portfolio-report-v1", "nights_booked": 18, "available_nights": 30, "occupancy_bps": 6000,
			"revenue": map[string]any{"NGN": 900000, "USD": 120}, "adr": map[string]any{"USD": 40}, "bookings": 6, "cancellations": 1, "no_shows": 0,
			"turnovers": 5, "turnovers_completed": 5, "turnaround_seconds": nil, "maintenance_spend": map[string]any{}}
	}
	report := map[string]any{"mandate_source": "OWNER", "mandate_id": mandate, "kind": "HOSPITALITY", "window_start": time.Now().UTC().Add(-30 * 24 * time.Hour), "window_end": time.Now().UTC(), "currency": "NGN"}
	rep := k.Actor(admin, "POST", "/reports", "hosp-1", report)
	if rep.Status != 201 {
		t.Fatalf("report %d %s", rep.Status, rep.Raw)
	}
	kpis := rep.Data()["content"].(map[string]any)["source_kpis"].(map[string]any)
	metric := func(name string) map[string]any { return kpis["metrics"].(map[string]any)[name].(map[string]any) }
	if kpis["status"] != "READ" || kpis["definitions"] != "owner-portfolio-report-v1" || kpis["read_at"] == nil {
		t.Fatalf("source read %v", kpis)
	}
	if m := metric("occupancy_bps"); m["status"] != "SOURCE_VERIFIED" || m["value"].(float64) != 6000 {
		t.Fatalf("occupancy %v", m)
	}
	if m := metric("revenue"); m["status"] != "SOURCE_VERIFIED" || m["value"].(float64) != 900000 || m["currency"] != "NGN" {
		t.Fatalf("revenue in the report currency only %v", m)
	}
	if m := metric("adr"); m["status"] != "UNAVAILABLE" || m["reason"] != "CURRENCY_MISMATCH" {
		t.Fatalf("another currency is never shown as the report's %v", m)
	}
	if m := metric("turnaround_seconds"); m["status"] != "UNAVAILABLE" || m["reason"] != "NO_SOURCE_VALUE" {
		t.Fatalf("a missing value is not estimated %v", m)
	}
	calls := k.Owner.Calls()
	if last := calls[len(calls)-1]; last.Actor.String() != admin.String() && last.Actor.IsZero() {
		t.Fatalf("source read on behalf of the manager %+v", last)
	}

	// The source is down: regeneration labels the KPIs unavailable.
	up = false
	again := k.Actor(admin, "POST", "/reports/"+rep.Data()["id"].(string)+"/regenerate", "hosp-2", map[string]any{"version": rep.Data()["version"]})
	if again.Status != 200 {
		t.Fatalf("regenerate %d %s", again.Status, again.Raw)
	}
	kpis = again.Data()["content"].(map[string]any)["source_kpis"].(map[string]any)
	if kpis["status"] != "UNAVAILABLE" || kpis["reason"] != "SOURCE_UNAVAILABLE" || kpis["metrics"] != nil {
		t.Fatalf("an unreachable source is not zero %v", kpis)
	}
}
