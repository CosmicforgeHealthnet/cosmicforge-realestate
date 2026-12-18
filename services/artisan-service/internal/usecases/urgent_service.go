package usecases

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"slices"
	"time"
)

const plumbingTrade = "artisan/plumbing-water-sanitation/plumbing"

// A visit is for repair of a site the customer declares safe. Firefighting,
// rescue and forced entry are outside the trade appointment.
var emergencyRepairs = map[string]struct{ category, incident string }{
	"f0482de1-fcd3-5848-ba56-491d87900b04": {plumbingTrade, "PIPE_LEAK"},
	"c3c70616-7e9a-5755-96d0-71a1ffcd4222": {plumbingTrade, "BLOCKED_DRAIN"},
	"d0285461-2107-58f9-bc60-1b04e3a6ba64": {"artisan/plumbing-water-sanitation/drainage-sewage-services", "FLOOD_DRAINAGE"},
	"24a10bac-03a3-5436-97f6-60d9a71b70b6": {"artisan/electrical-energy-mechanical-services/electrical-services", "ELECTRICAL_FAULT"},
	"486cdbc2-e6be-5663-9601-5a826ee124a3": {"artisan/electrical-energy-mechanical-services/solar-backup-power", "POWER_FAILURE"},
	"6591232c-bb8b-5b31-a2ec-f299824ab833": {"artisan/electrical-energy-mechanical-services/fire-safety-installation-maintenance", "FIRE_SYSTEM_FAULT"},
	"9f108115-c25a-5f86-bf60-5ae4f8e5bf25": {"artisan/security-property-operations/locksmith-services", "LOCK_REPAIR"},
}

func incidentType(item domainkit.PublicService) string {
	scope, ok := emergencyRepairs[item.Type.String()]
	if !ok || scope.category != item.Category {
		return ""
	}
	return scope.incident
}
func dispatchPolicy(o offering, rule domainkit.ProviderPolicy) bool {
	if o.Mode != "EMERGENCY" {
		return true
	}
	scope, ok := emergencyRepairs[o.Type.String()]
	return ok && o.Model == "CALLOUT" && o.Rate > 0 && (scope.category == plumbingTrade ||
		slices.Contains(rule.RequiredProofs, "SAFETY") && slices.Contains(rule.RequiredProofs, "CERTIFICATION"))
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
