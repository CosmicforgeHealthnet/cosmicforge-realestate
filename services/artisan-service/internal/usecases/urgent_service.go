package usecases

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"time"
)

// Only expose incident types supported by an approved trade and service type.
func incidentType(item domainkit.PublicService) string {
	if item.Category != "artisan/plumbing-water-sanitation/plumbing" {
		return ""
	}
	switch item.Type.String() {
	case "f0482de1-fcd3-5848-ba56-491d87900b04":
		return "PIPE_LEAK"
	case "c3c70616-7e9a-5755-96d0-71a1ffcd4222":
		return "BLOCKED_DRAIN"
	}
	return ""
}
func matchesDemand(item domainkit.PublicService, d domainkit.JobDemand) bool {
	if d.Urgent == nil {
		return item.Mode == "QUOTE"
	}
	u := d.Urgent
	return u.Safe && item.Mode == "EMERGENCY" && item.Incident != "" && item.Incident == u.Incident && item.Model == "CALLOUT" && item.Rate > 0 && item.Rate == u.Callout && d.Budget >= item.Rate
}
func validCallout(d domainkit.JobDemand, q domainkit.JobEstimate, total int64, now time.Time) bool {
	if total > d.Budget || q.Start.After(now.Add(2*time.Hour)) || q.Until.After(now.Add(15*time.Minute)) {
		return false
	}
	count := 0
	for _, l := range q.Lines {
		if l.Kind == "CALL_OUT" {
			if l.Rate != d.Urgent.Callout || l.Quantity != 1 {
				return false
			}
			count++
		}
	}
	return count == 1
}
