package domainkit

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"time"
)

type RepeatRule struct {
	Frequency string `json:"frequency"`
	Count     int    `json:"count"`
	Days      int    `json:"days,omitempty"`
	Checklist string `json:"checklist"`
	SLA       string `json:"sla"`
}
type ServiceSchedule struct {
	RepeatRule
	Dates []time.Time `json:"dates"`
	Total int64       `json:"total_minor"`
}
type ServiceSlot struct {
	Schedule *ServiceSchedule `json:"schedule,omitempty"`
	ID       ids.ID           `json:"id"`
	Start    time.Time        `json:"starts_at"`
	End      time.Time        `json:"ends_at"`
	Region   string           `json:"region"`
	Zone     string           `json:"time_zone"`
}
type BookingTerms struct {
	Contract *ids.ID       `json:"contract_id,omitempty"`
	Quote    *JobQuote     `json:"quote,omitempty"`
	Service  PublicService `json:"service"`
	Slot     ServiceSlot   `json:"slot"`
	Property string        `json:"property_type"`
}
type Booking struct {
	Maintenance *ids.ID      `json:"maintenance_checkout_id,omitempty" db:"-"`
	ID          ids.ID       `json:"id"`
	Version     int64        `json:"version"`
	Terms       BookingTerms `json:"terms"`
	Digest      string       `json:"digest"`
	State       string       `json:"state"`
	Expires     time.Time    `json:"expires_at"`
	Accepted    *time.Time   `json:"accepted_at,omitempty"`
}
type BookingInput struct {
	Maintenance   *ids.ID `json:"maintenance_checkout_id,omitempty"`
	ContractQuote string  `json:"contract_quote_digest,omitempty"`
	Slot          ids.ID  `json:"slot_id,omitempty"`
	Service       ids.ID  `json:"service_id,omitempty"`
	Revision      int64   `json:"service_version,omitempty"`
	Property      string  `json:"property_type,omitempty"`
	Digest        string  `json:"digest,omitempty"`
	Version       int64   `json:"version,omitempty"`
}
type BuyerBooking struct {
	BookingInput
	Buyer ids.ID `json:"buyer_ref"`
}
