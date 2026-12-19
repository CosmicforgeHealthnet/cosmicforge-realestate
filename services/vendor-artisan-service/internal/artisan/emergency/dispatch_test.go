package emergency

import (
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
)

func TestDispatchEscalation(t *testing.T) {
	now := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name, state, visit string
		stopped            bool
		quote              bool
		until, start       time.Duration
		want               string
	}{
		{"safety before no show", "ACCEPTED", "NO_SHOW", true, true, 0, 0, "SAFETY_STOP"},
		{"cancelled visit", "ACCEPTED", "CANCELLED", false, true, 0, 0, "CANCELLED"},
		{"declined request", "DECLINED", "", false, false, 0, 0, "DECLINED"},
		{"response deadline", "OPEN", "", false, false, 0, 0, "RESPONSE_TIMEOUT"},
		{"expired with quote", "EXPIRED", "", false, true, 0, 0, "QUOTE_EXPIRED"},
		{"quote deadline", "QUOTED", "", false, true, 0, time.Hour, "QUOTE_EXPIRED"},
		{"arrival deadline", "ACCEPTED", "SCHEDULED", false, true, -time.Hour, 0, "CHECK_ARRIVAL"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := &domainkit.EmergencyDispatch{Stopped: tc.stopped, Visit: tc.visit, RespondBy: now}
			j := domainkit.JobRequest{State: tc.state, Demand: domainkit.JobDemand{Budget: 2000, Urgent: &domainkit.UrgentRepair{Callout: 500}}, Dispatch: d}
			if tc.quote {
				j.Quotes = []domainkit.JobQuote{{JobEstimate: domainkit.JobEstimate{Start: now.Add(tc.start), Until: now.Add(tc.until)}}}
			}
			DescribeDispatch(&j, now)
			if d.Escalation != tc.want || d.ETA != nil || d.Source != "" || d.Cap != 2000 || d.Callout != 500 || d.Guidance != Guidance {
				t.Fatalf("unexpected escalation: %+v", d)
			}
		})
	}
}

func TestDispatchAcceptedEstimate(t *testing.T) {
	now := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	accepted := domainkit.JobEstimate{Start: now.Add(time.Hour), Until: now.Add(-time.Minute)}
	d := &domainkit.EmergencyDispatch{Visit: "SCHEDULED", Cap: 4200, Approved: 3000}
	j := domainkit.JobRequest{State: "ACCEPTED", Dispatch: d, Demand: domainkit.JobDemand{Budget: 3500, Urgent: &domainkit.UrgentRepair{Callout: 500}},
		Quotes: []domainkit.JobQuote{{JobEstimate: accepted}, {JobEstimate: domainkit.JobEstimate{Start: now.Add(-time.Hour)}}}}
	DescribeDispatch(&j, now)
	if d.ETA == nil || !d.ETA.Equal(accepted.Start) || d.Source != "PROVIDER_ESTIMATE" || d.Escalation != "" || d.Cap != 4200 || d.Approved != 3000 {
		t.Fatalf("estimate changed terms or was treated as expired: %+v", d)
	}
}

func TestCalloutLimits(t *testing.T) {
	now := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	demand := domainkit.JobDemand{Budget: 2000, Urgent: &domainkit.UrgentRepair{Callout: 500}}
	fee := domainkit.QuoteItem{Kind: "CALL_OUT", Rate: 500, Quantity: 1}
	labour := domainkit.QuoteItem{Kind: "LABOUR", Rate: 1500, Quantity: 1}
	q := domainkit.JobEstimate{Start: now.Add(2 * time.Hour), Until: now.Add(15 * time.Minute), Lines: []domainkit.QuoteItem{fee, labour}}
	if !ValidCallout(demand, q, 2000, now) || ValidCallout(demand, q, 2001, now) || ValidCallout(domainkit.JobDemand{Budget: 2000}, q, 2000, now) {
		t.Fatal("incorrect callout cap or demand type")
	}
	for name, change := range map[string]func(*domainkit.JobEstimate){
		"late start":     func(e *domainkit.JobEstimate) { e.Start = e.Start.Add(time.Nanosecond) },
		"long validity":  func(e *domainkit.JobEstimate) { e.Until = e.Until.Add(time.Nanosecond) },
		"missing fee":    func(e *domainkit.JobEstimate) { e.Lines = []domainkit.QuoteItem{labour} },
		"duplicate fee":  func(e *domainkit.JobEstimate) { e.Lines = []domainkit.QuoteItem{fee, fee} },
		"changed fee":    func(e *domainkit.JobEstimate) { e.Lines[0].Rate++ },
		"multiple units": func(e *domainkit.JobEstimate) { e.Lines[0].Quantity++ },
	} {
		bad := q
		bad.Lines = []domainkit.QuoteItem{fee, labour}
		change(&bad)
		if ValidCallout(demand, bad, 2000, now) {
			t.Errorf("%s accepted", name)
		}
	}
}
