// Package emergency applies Artisan emergency callout and response policy.
package emergency

import (
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
)

// Guidance is shown before a customer relies on an urgent repair appointment.
const Guidance = "If anyone is in immediate danger, contact local public emergency services now. Do not wait for a trade appointment."

// DescribeDispatch applies escalation precedence to a fresh request read.
// Quotes are newest first. An ETA is an estimate, never a travel confirmation.
func DescribeDispatch(j *domainkit.JobRequest, now time.Time) {
	d := j.Dispatch
	if d == nil || j.Demand.Urgent == nil {
		return
	}
	d.Guidance = Guidance
	if d.Cap == 0 {
		d.Cap = j.Demand.Budget
	}
	d.Callout = j.Demand.Urgent.Callout
	switch {
	case d.Stopped:
		d.Escalation = "SAFETY_STOP"
	case d.Visit == "NO_SHOW" || d.Visit == "ACCESS_DENIED" || d.Visit == "CANCELLED":
		d.Escalation = d.Visit
	case j.State == "DECLINED" || j.State == "WITHDRAWN":
		d.Escalation = j.State
	case j.State == "EXPIRED" || j.State == "OPEN" && !now.Before(d.RespondBy):
		d.Escalation = "RESPONSE_TIMEOUT"
		if len(j.Quotes) > 0 {
			d.Escalation = "QUOTE_EXPIRED"
		}
	case len(j.Quotes) > 0 && (j.State == "QUOTED" || j.State == "ACCEPTED" && d.Visit == "SCHEDULED"):
		q := j.Quotes[0]
		if j.State == "QUOTED" && !now.Before(q.Until) {
			d.Escalation = "QUOTE_EXPIRED"
		} else if !now.Before(q.Start) {
			d.Escalation = "CHECK_ARRIVAL"
		} else {
			d.ETA = &q.Start
			d.Source = "PROVIDER_ESTIMATE"
		}
	}
}

// ValidCallout checks the extra limits on an otherwise validated job estimate.
// A single disclosed callout must cover exactly one attendance.
func ValidCallout(d domainkit.JobDemand, q domainkit.JobEstimate, total int64, now time.Time) bool {
	if d.Urgent == nil || total > d.Budget || q.Start.After(now.Add(2*time.Hour)) || q.Until.After(now.Add(15*time.Minute)) {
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
