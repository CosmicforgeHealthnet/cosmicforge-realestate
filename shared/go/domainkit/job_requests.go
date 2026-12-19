package domainkit

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"time"
)

type DispatchArea struct {
	Latitude  *int `json:"lat_e1"`
	Longitude *int `json:"lon_e1"`
}

func (a *DispatchArea) Valid() bool {
	return a != nil && a.Latitude != nil && a.Longitude != nil && *a.Latitude >= -900 && *a.Latitude <= 900 && *a.Longitude >= -1800 && *a.Longitude <= 1800
}

type UrgentRepair struct {
	Safety   *SafetyAnswers `json:"safety_check,omitempty"`
	Area     *DispatchArea  `json:"area,omitempty"`
	Incident string         `json:"incident"`
	Safe     bool           `json:"safe_for_visit"`
	Callout  int64          `json:"callout_minor"`
}
type EmergencyDispatch struct {
	RespondBy  time.Time  `json:"respond_by"`
	Guidance   string     `json:"public_emergency_guidance"`
	Source     string     `json:"eta_source,omitempty"`
	ETA        *time.Time `json:"estimated_arrival_at,omitempty"`
	Visit      string     `json:"visit_state,omitempty"`
	Cap        int64      `json:"cap_minor"`
	Callout    int64      `json:"callout_minor"`
	Approved   int64      `json:"approved_minor"`
	Stopped    bool       `json:"safety_stop"`
	Escalation string     `json:"escalation,omitempty"`
	Report     string     `json:"report_digest,omitempty"`
	Payment    string     `json:"payment_state,omitempty"`
	FollowUp   *ids.ID    `json:"follow_up_request_id,omitempty"`
}
type JobDemand struct {
	Triage      *JobTriageSummary `json:"triage_summary,omitempty"`
	FollowUp    *ids.ID           `json:"follow_up_booking_id,omitempty"`
	Urgent      *UrgentRepair     `json:"urgent,omitempty"`
	Service     ids.ID            `json:"service_id"`
	Revision    int64             `json:"service_version"`
	Region      string            `json:"region"`
	Property    string            `json:"property_type"`
	Description string            `json:"description"`
	Access      string            `json:"access_requirements"`
	Deadline    time.Time         `json:"deadline"`
	Budget      int64             `json:"budget_minor,omitempty"`
}
type QuoteItem struct {
	Kind        string `json:"kind"`
	Description string `json:"description"`
	Brand       string `json:"brand,omitempty"`
	Grade       string `json:"grade,omitempty"`
	Quantity    int64  `json:"quantity"`
	Unit        string `json:"unit"`
	Rate        int64  `json:"unit_minor"`
}
type JobEstimate struct {
	Milestone    string      `json:"milestone,omitempty"`
	Steps        []string    `json:"steps,omitempty"`
	WarrantyDays int         `json:"warranty_days,omitempty"`
	Scope        string      `json:"scope"`
	Warranty     string      `json:"warranty_terms"`
	Exclusions   string      `json:"exclusions"`
	Start        time.Time   `json:"starts_at"`
	Zone         string      `json:"time_zone"`
	Duration     int         `json:"duration_minutes"`
	Until        time.Time   `json:"valid_until"`
	Lines        []QuoteItem `json:"lines"`
}
type JobQuote struct {
	Addons       []string `json:"selected_add_ons,omitempty"`
	OptionGroup  *ids.ID  `json:"option_group_id,omitempty"`
	OptionNumber int      `json:"option_number,omitempty"`
	CrewSize     int      `json:"crew_size,omitempty"`
	JobEstimate
	ID         ids.ID    `json:"id"`
	Revision   int64     `json:"revision"`
	Request    ids.ID    `json:"request_id"`
	Demand     JobDemand `json:"demand"`
	Assessment string    `json:"assessment"`
	Total      int64     `json:"total_minor"`
	Currency   string    `json:"currency"`
	Digest     string    `json:"digest,omitempty"`
}
type JobRequest struct {
	AcceptedQuoteDigest string             `json:"accepted_quote_digest,omitempty"`
	Dispatch            *EmergencyDispatch `json:"dispatch,omitempty"`
	ID                  ids.ID             `json:"id"`
	State               string             `json:"state"`
	Version             int64              `json:"version"`
	Demand              JobDemand          `json:"demand"`
	Assessment          string             `json:"assessment,omitempty"`
	Reason              string             `json:"reason,omitempty"`
	Booking             *ids.ID            `json:"booking_id,omitempty"`
	Quotes              []JobQuote         `json:"quotes,omitempty"`
}
type JobDecision struct {
	Version int64  `json:"version"`
	Digest  string `json:"digest,omitempty"`
	Reason  string `json:"reason,omitempty"`
}
type BuyerDemand struct {
	Intake *JobTriage `json:"triage,omitempty"`
	Buyer  ids.ID     `json:"buyer_ref"`
	JobDemand
}
type BuyerJobDecision struct {
	Buyer ids.ID `json:"buyer_ref"`
	JobDecision
}

// CurrentOption resolves only the newest estimate group in a newest-first
// request history. An older quote may remain visible after it is superseded.
func (j JobRequest) CurrentOption(digest string) (JobQuote, bool) {
	if digest == "" || len(j.Quotes) == 0 {
		return JobQuote{}, false
	}
	primary := j.Quotes[0]
	if primary.OptionGroup == nil {
		return primary, primary.Digest == digest
	}
	if primary.OptionGroup.ValidateV7() != nil {
		return JobQuote{}, false
	}
	for i, q := range j.Quotes {
		if q.OptionGroup == nil || *q.OptionGroup != *primary.OptionGroup {
			break
		}
		// Only two separately priced add-ons can create a fourth option.
		// A normal alternatives group still has at most three estimates.
		if i == 3 && (len(primary.Addons) != 0 || len(j.Quotes[1].Addons) != 1 || len(j.Quotes[2].Addons) != 1 || len(q.Addons) != 2 || q.Addons[0] != j.Quotes[1].Addons[0] || q.Addons[1] != j.Quotes[2].Addons[0] || q.Addons[0] == q.Addons[1]) {
			return JobQuote{}, false
		}
		if i >= 4 || q.OptionNumber != i+1 || q.Request != j.ID || !q.Until.Equal(primary.Until) {
			return JobQuote{}, false
		}
		if q.Digest == digest {
			return q, true
		}
	}
	return JobQuote{}, false
}
