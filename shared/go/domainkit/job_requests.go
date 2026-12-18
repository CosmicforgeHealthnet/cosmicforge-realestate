package domainkit

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"time"
)

type UrgentRepair struct {
	Incident string `json:"incident"`
	Safe     bool   `json:"safe_for_visit"`
	Callout  int64  `json:"callout_minor"`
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
	FollowUp    *ids.ID       `json:"follow_up_booking_id,omitempty"`
	Urgent      *UrgentRepair `json:"urgent,omitempty"`
	Service     ids.ID        `json:"service_id"`
	Revision    int64         `json:"service_version"`
	Region      string        `json:"region"`
	Property    string        `json:"property_type"`
	Description string        `json:"description"`
	Access      string        `json:"access_requirements"`
	Deadline    time.Time     `json:"deadline"`
	Budget      int64         `json:"budget_minor,omitempty"`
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
	CrewSize int `json:"crew_size,omitempty"`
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
	Dispatch   *EmergencyDispatch `json:"dispatch,omitempty"`
	ID         ids.ID             `json:"id"`
	State      string             `json:"state"`
	Version    int64              `json:"version"`
	Demand     JobDemand          `json:"demand"`
	Assessment string             `json:"assessment,omitempty"`
	Reason     string             `json:"reason,omitempty"`
	Booking    *ids.ID            `json:"booking_id,omitempty"`
	Quotes     []JobQuote         `json:"quotes,omitempty"`
}
type JobDecision struct {
	Version int64  `json:"version"`
	Digest  string `json:"digest,omitempty"`
	Reason  string `json:"reason,omitempty"`
}
type BuyerDemand struct {
	Buyer ids.ID `json:"buyer_ref"`
	JobDemand
}
type BuyerJobDecision struct {
	Buyer ids.ID `json:"buyer_ref"`
	JobDecision
}
