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
	Reviews    []SupplyFeedbackItem `json:"reviews,omitempty"`
}
type ResidentPage struct {
	Items  []ResidentVisit `json:"items"`
	Before *ids.ID         `json:"next_before,omitempty"`
}

// A review is public only after moderation. The review and the private
// complaint are mutually exclusive, so attachments cannot become public.
type ResidentReview struct {
	Independent bool           `json:"independent_unpaid"`
	Dimensions  map[string]int `json:"dimensions"`
}

// ResidentFeedbackCommand is internal. Only Marketplace computes the
// transient related-party check, using its own authenticated account.
type ResidentFeedbackCommand struct {
	ResidentComplaint
	EmailHash string `json:"email_hash,omitempty"`
}

type ResidentComplaint struct {
	PublicReview *ResidentReview `json:"public_review,omitempty"`
	Command      ids.ID          `json:"command_id"`
	Version      int64           `json:"version"`
	Reason       string          `json:"reason,omitempty"`
	Detail       string          `json:"detail"`
	Appeal       *ids.ID         `json:"appeal_of,omitempty"`
	Evidence     []ids.ID        `json:"evidence_media_ids,omitempty"`
}
