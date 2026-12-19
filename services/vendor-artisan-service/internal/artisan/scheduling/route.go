package scheduling

import (
	"sort"
	"time"
)

// Interval represents an occupied part of the worker's local day.
type Interval struct{ Start, End time.Time }

type Visit struct {
	Interval
	Region           string
	Earliest, Latest time.Time
}

type Stop struct {
	Index int
	Start time.Time
}

type Plan struct {
	Stops     []Stop
	Transfers int
}

// Suggest minimizes inter-region transfers for at most eight accepted visits.
// For each order, earliest feasible placement leaves maximum space for the
// remaining visits. Prefer the actual calendar on a tie, then the earliest finish.
// The input order is chronological. All times are instants in one selected day.
func Suggest(visits []Visit, busy []Interval, buffer time.Duration) (Plan, bool) {
	n := len(visits)
	if n < 2 || n > 8 || buffer < 0 {
		return Plan{}, false
	}
	sort.Slice(busy, func(i, j int) bool { return busy[i].Start.Before(busy[j].Start) })
	for _, v := range visits {
		if !v.End.After(v.Start) || v.Earliest.After(v.Start) || v.Latest.Before(v.End) || v.Region == "" {
			return Plan{}, false
		}
	}
	var chosen Plan
	var finish time.Time
	fixed := false
	var stops [8]Stop
	var search func(int, int, int, time.Time, bool)
	search = func(level, seen, transfers int, end time.Time, original bool) {
		if len(chosen.Stops) > 0 && (transfers > chosen.Transfers || transfers == chosen.Transfers && fixed) {
			return
		}
		if level == n {
			if len(chosen.Stops) == 0 || transfers < chosen.Transfers || end.Before(finish) {
				chosen = Plan{Stops: append([]Stop(nil), stops[:n]...), Transfers: transfers}
				finish = end
				fixed = original
			}
			return
		}
		for i, v := range visits {
			if seen&(1<<i) != 0 || original && i != level {
				continue
			}
			at := v.Earliest
			if original {
				at = v.Start
			}
			minStart := end
			cost := transfers
			if level > 0 && visits[stops[level-1].Index].Region != v.Region {
				cost++
				minStart = minStart.Add(buffer)
			}
			if at.Before(minStart) {
				at = minStart
			}
			length := v.End.Sub(v.Start)
			for _, other := range busy {
				if !other.Start.Before(at.Add(length)) {
					break
				}
				if other.End.After(at) {
					at = other.End
				}
			}
			next := at.Add(length)
			if next.After(v.Latest) || original && !at.Equal(v.Start) {
				continue
			}
			stops[level] = Stop{Index: i, Start: at}
			search(level+1, seen|1<<i, cost, next, original)
		}
	}
	search(0, 0, 0, time.Time{}, true)
	search(0, 0, 0, time.Time{}, false)
	return chosen, len(chosen.Stops) > 0
}
