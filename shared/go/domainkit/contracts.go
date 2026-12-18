package domainkit

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"time"
)

type ContractAction struct {
	Version    int64   `json:"version"`
	Digest     string  `json:"digest"`
	Reason     string  `json:"reason"`
	Next       *ids.ID `json:"next_id,omitempty"`
	NextDigest string  `json:"next_digest,omitempty"`
}
type ContractDecision struct {
	ContractAction
	Buyer ids.ID `json:"buyer_ref"`
}
type ContractStatus struct {
	ID      ids.ID `json:"id"`
	State   string `json:"state"`
	Version int64  `json:"version"`
}
type RecurringVisit struct {
	ID      ids.ID    `json:"id"`
	Version int64     `json:"version"`
	Start   time.Time `json:"starts_at"`
	End     time.Time `json:"ends_at"`
	State   string    `json:"state"`
	Visit   string    `json:"visit_state"`
	Funds   string    `json:"payment_state"`
	Alert   string    `json:"alert,omitempty"`
}
type ServiceContract struct {
	ContractStatus
	Digest   string           `json:"digest"`
	Schedule ServiceSchedule  `json:"schedule"`
	Previous *ids.ID          `json:"previous_id,omitempty"`
	Next     *ids.ID          `json:"next_id,omitempty"`
	Visits   []RecurringVisit `json:"occurrences"`
}
type ServiceContracts struct {
	Items []ServiceContract `json:"items"`
}
