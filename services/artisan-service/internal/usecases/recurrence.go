package usecases

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"time"
)

// Anchor every date to the original local day so February never shifts March.
func repeatSchedule(rule domainkit.RepeatRule, start time.Time, zone string, rate int64) (*domainkit.ServiceSchedule, error) {
	invalid := apperrors.InvalidRequest("Choose 2 to 52 visits, a valid local time, checklist and response terms.")
	loc, e := time.LoadLocation(zone)
	if e != nil || zone == "" || zone == "Local" || rule.Count < 2 || rule.Count > 52 || rate <= 0 || rate > 9007199254740991/int64(rule.Count) || !jobText(rule.Checklist) || !jobText(rule.SLA) {
		return nil, invalid
	}
	months, days := 0, 0
	if rule.Frequency != "CUSTOM" && rule.Days != 0 {
		return nil, invalid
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
			return nil, invalid
		}
		days = rule.Days
	default:
		return nil, invalid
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
			return nil, invalid
		}
		plan.Dates = append(plan.Dates, at.UTC())
	}
	return plan, nil
}
