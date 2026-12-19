package scheduling

import (
	"testing"
	"time"
)

func TestRouteCalendarTieAndOccupiedIntervals(t *testing.T) {
	day := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	at := func(hour int) time.Time { return day.Add(time.Duration(hour) * time.Hour) }
	visits := []Visit{
		{Interval: Interval{at(10), at(11)}, Region: "A", Earliest: at(8), Latest: at(14)},
		{Interval: Interval{at(11), at(12)}, Region: "A", Earliest: at(8), Latest: at(14)},
	}
	// Earlier times are also possible, but the original sequence is optimal.
	plan, ok := Suggest(visits, nil, time.Hour)
	if !ok || len(plan.Stops) != 2 || plan.Transfers != 0 || !plan.Stops[0].Start.Equal(at(10)) || !plan.Stops[1].Start.Equal(at(11)) {
		t.Fatal("unnecessary change", plan)
	}
	visits[1].Region = "B"
	busy := []Interval{{at(12), at(14)}, {at(9), at(11)}}
	plan, ok = Suggest(visits, busy, time.Hour)
	if !ok || plan.Transfers != 1 || !plan.Stops[0].Start.Equal(at(8)) || !plan.Stops[1].Start.Equal(at(11)) {
		t.Fatal("wrong transfer or occupied period", plan)
	}
	if _, ok = Suggest(visits, busy, 3*time.Hour); ok {
		t.Fatal("transfer overflow allowed")
	}
	if _, ok = Suggest(make([]Visit, 9), nil, 0); ok {
		t.Fatal("unbounded search")
	}
}
