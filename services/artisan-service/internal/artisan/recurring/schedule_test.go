package recurring

import (
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
)

func TestScheduleCalendarAnchors(t *testing.T) {
	for _, tc := range []struct {
		frequency string
		start     time.Time
		days      []int
	}{
		{"MONTHLY", time.Date(2028, 1, 31, 9, 15, 0, 0, time.UTC), []int{31, 29, 31}},
		{"QUARTERLY", time.Date(2026, 11, 30, 9, 15, 0, 0, time.UTC), []int{30, 28, 30}},
		{"ANNUAL", time.Date(2028, 2, 29, 9, 15, 0, 0, time.UTC), []int{29, 28, 28, 28, 29}},
	} {
		t.Run(tc.frequency, func(t *testing.T) {
			rule := domainkit.RepeatRule{Frequency: tc.frequency, Count: len(tc.days)}
			plan, ok := Schedule(rule, tc.start, "UTC", 1200)
			if !ok || len(plan.Dates) != rule.Count || plan.Total != 1200*int64(rule.Count) {
				t.Fatal("incorrect visit count or contract total", plan)
			}
			for i, day := range tc.days {
				if at := plan.Dates[i]; at.Day() != day || at.Hour() != 9 || at.Minute() != 15 || at.Location() != time.UTC {
					t.Fatalf("visit %d lost original anchor: %v", i, at)
				}
			}
		})
	}
}

func TestScheduleDaylightSaving(t *testing.T) {
	loc, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		t.Fatal(err)
	}
	rule := domainkit.RepeatRule{Frequency: "WEEKLY", Count: 2}
	// The local clock repeats an hour in October. This appointment stays at 10:30.
	start := time.Date(2026, 10, 18, 10, 30, 0, 0, loc)
	plan, ok := Schedule(rule, start, loc.String(), 250)
	if !ok || plan.Dates[1].Sub(start) != 169*time.Hour || plan.Dates[1].In(loc).Hour() != 10 {
		t.Fatal("autumn clock change moved appointment", plan)
	}
	// A week after this visit, 02:30 falls in the spring gap.
	start = time.Date(2026, 3, 22, 2, 30, 0, 0, loc)
	if plan, ok = Schedule(rule, start, loc.String(), 250); ok || plan != nil {
		t.Fatal("nonexistent local visit accepted")
	}
}

func TestScheduleBoundaries(t *testing.T) {
	start := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	rule := domainkit.RepeatRule{Frequency: "CUSTOM", Count: 52, Days: 366}
	const rate int64 = 9007199254740991 / 52
	plan, ok := Schedule(rule, start, "UTC", rate)
	if !ok || len(plan.Dates) != 52 || plan.Total != 52*rate || !plan.Dates[51].Equal(start.AddDate(0, 0, 51*366)) {
		t.Fatal("valid boundary rejected", plan)
	}
	for _, tc := range []struct {
		frequency, zone string
		count, days     int
		price           int64
	}{
		{"CUSTOM", "UTC", 52, 366, rate + 1},
		{"CUSTOM", "UTC", 52, 367, 1},
		{"CUSTOM", "UTC", 2, 0, 1},
		{"WEEKLY", "UTC", 1, 0, 1},
		{"WEEKLY", "UTC", 53, 0, 1},
		{"WEEKLY", "UTC", 2, 1, 1},
		{"WEEKLY", "UTC", 2, 0, 0},
		{"WEEKLY", "Local", 2, 0, 1},
		{"WEEKLY", "", 2, 0, 1},
		{"UNKNOWN", "UTC", 2, 0, 1},
	} {
		r := domainkit.RepeatRule{Frequency: tc.frequency, Count: tc.count, Days: tc.days}
		if bad, ok := Schedule(r, start, tc.zone, tc.price); ok || bad != nil {
			t.Fatalf("accepted invalid schedule: %+v", tc)
		}
	}
}
