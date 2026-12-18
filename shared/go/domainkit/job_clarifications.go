package domainkit

import (
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// JobClarification describes scope only. Appointment or price approval always
// requires acceptance of a separate immutable quote digest.
type JobClarification struct {
	Version  int64   `json:"version"`
	Topic    string  `json:"topic,omitempty"`
	Detail   string  `json:"detail,omitempty"`
	Question *ids.ID `json:"question_id,omitempty"`
}

type JobClarificationRecord struct {
	JobClarification
	ID      ids.ID    `json:"id"`
	Request ids.ID    `json:"request_id"`
	Author  string    `json:"author_role"`
	Kind    string    `json:"kind"`
	At      time.Time `json:"created_at"`
}
