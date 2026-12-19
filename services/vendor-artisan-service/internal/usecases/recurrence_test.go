package usecases

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"testing"
	"time"
)

func TestRepeatSchedule(t *testing.T) {
	zone := "Europe/Rome"
	loc, _ := time.LoadLocation(zone)
	rule := domainkit.RepeatRule{Count: 3, Frequency: "WEEKLY", Checklist: "Inspect pump", SLA: "Within two hours"}
	start := time.Date(2026, 3, 22, 10, 0, 0, 0, loc)
	plan, e := repeatSchedule(rule, start, zone, 1250)
	if e != nil || plan.Total != 3750 || plan.Dates[1].Sub(start) != 167*time.Hour || plan.Dates[1].In(loc).Hour() != 10 {
		t.Fatal(plan, e)
	}
	if _, e = repeatSchedule(rule, time.Date(2026, 3, 22, 2, 30, 0, 0, loc), zone, 1250); e == nil {
		t.Fatal("nonexistent wall time")
	}
	rule.Frequency = "MONTHLY"
	plan, e = repeatSchedule(rule, time.Date(2026, 1, 31, 10, 0, 0, 0, loc), zone, 1250)
	if e != nil || plan.Dates[1].Day() != 28 || plan.Dates[2].Day() != 31 {
		t.Fatal(plan, e)
	}
	for _, freq := range []string{"QUARTERLY", "ANNUAL", "CUSTOM"} {
		rule.Frequency = freq
		if freq == "CUSTOM" {
			rule.Days = 10
		}
		plan, e = repeatSchedule(rule, start, zone, 1250)
		if e != nil || len(plan.Dates) != 3 {
			t.Fatal(freq, e)
		}
	}
}
