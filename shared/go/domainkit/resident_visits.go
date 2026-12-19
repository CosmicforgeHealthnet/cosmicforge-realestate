package domainkit

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"time"
)

// ResidentAuthority is available only to Provider for checking an exact,
// delegated Marketplace account. It contains no admissions, address or names.
type ResidentAuthority struct {
	Actor        ids.ID          `json:"actor_id"`
	Occupancy    ids.ID          `json:"occupancy_id"`
	Relationship string          `json:"relationship"`
	Version      int64           `json:"version"`
	Start        time.Time       `json:"from"`
	Until        time.Time       `json:"until"`
	Orders       []ResidentOrder `json:"orders"`
	Before       *ids.ID         `json:"next_before,omitempty"`
}
type ResidentOrder struct {
	Command ids.ID `json:"command_id"`
	Digest  string `json:"digest"`
}
type ResidentVisit struct {
	Command    ids.ID               `json:"command_id"`
	Version    int64                `json:"version"`
	Start      time.Time            `json:"starts_at"`
	State      string               `json:"state"`
	Complaints []SupplyFeedbackItem `json:"complaints"`
}
type ResidentPage struct {
	Items  []ResidentVisit `json:"items"`
	Before *ids.ID         `json:"next_before,omitempty"`
}
type ResidentComplaint struct {
	Command  ids.ID   `json:"command_id"`
	Version  int64    `json:"version"`
	Reason   string   `json:"reason,omitempty"`
	Detail   string   `json:"detail"`
	Appeal   *ids.ID  `json:"appeal_of,omitempty"`
	Evidence []ids.ID `json:"evidence_media_ids,omitempty"`
}
