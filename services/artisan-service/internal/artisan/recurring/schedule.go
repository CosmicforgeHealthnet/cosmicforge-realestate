// Package recurring calculates local calendar dates for Artisan service contracts.
package recurring

import (
	"time"
	_ "time/tzdata"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
)

// Schedule keeps each visit at the original wall time. Anchor the day to the
// first visit so a short February never shifts a March appointment. Reject
// nonexistent wall times instead of silently rescheduling a visit.
func Schedule(rule domainkit.RepeatRule, start time.Time, zone string, rate int64) (*domainkit.ServiceSchedule, bool) {
	loc, e := time.LoadLocation(zone)
	if e != nil || zone == "" || zone == "Local" || rule.Count < 2 || rule.Count > 52 || rate <= 0 || rate > 9007199254740991/int64(rule.Count) {
		return nil, false
	}
	months, days := 0, 0
	if rule.Frequency != "CUSTOM" && rule.Days != 0 {
		return nil, false
	}
	switch rule.Frequency {
	case "WEEKLY":
		days = 7
	case "MONTHLY":
		months = 1
	case "QUARTERLY":
		months = 3
	case "ANNUAL":
		months = 12
	case "CUSTOM":
		if rule.Days < 1 || rule.Days > 366 {
			return nil, false
		}
		days = rule.Days
	default:
		return nil, false
	}
	plan := &domainkit.ServiceSchedule{RepeatRule: rule, Total: rate * int64(rule.Count), Dates: []time.Time{start.UTC()}}
	base := start.In(loc)
	y, m, d := base.Date()
	h, minute, s := base.Clock()
	for i := 1; i < rule.Count; i++ {
		day := d + i*days
		month := m + time.Month(i*months)
		if months > 0 {
			day = min(d, time.Date(y, month+1, 0, 12, 0, 0, 0, time.UTC).Day())
		}
		date := time.Date(y, month, day, h, minute, s, base.Nanosecond(), time.UTC)
		at := time.Date(date.Year(), date.Month(), date.Day(), h, minute, s, base.Nanosecond(), loc)
		if at.Hour() != h || at.Minute() != minute || at.Second() != s || at.Day() != date.Day() || !at.After(plan.Dates[i-1]) {
			return nil, false
		}
		plan.Dates = append(plan.Dates, at.UTC())
	}
	return plan, true
}
