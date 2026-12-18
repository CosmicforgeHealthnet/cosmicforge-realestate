package domainkit

import (
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// ProjectAftercareInput links existing source work to one accepted report.
// It grants no spending or contractor authority.
type ProjectAftercareInput struct {
	Acceptance ids.ID `json:"acceptance_id"`
	Digest     string `json:"digest"`
	Cleaning   ids.ID `json:"cleaning_id"`
	Schedule   ids.ID `json:"schedule_id"`
}

func (in ProjectAftercareInput) Matches(r *ProjectReceipt) bool {
	return r != nil && r.Acceptance != nil && r.AcceptedAt != nil && *r.Acceptance == in.Acceptance && in.Digest == r.Handover.Digest && in.Cleaning != ids.Nil && in.Schedule != ids.Nil && in.Cleaning != in.Schedule
}

// ProjectAftercare reflects live source status. The latest generated occurrence
// is a maintenance request for owners and a work order for businesses.
type ProjectAftercare struct {
	Project         ids.ID                `json:"project_authorization_id"`
	Property        ids.ID                `json:"property_id"`
	LinkedAt        time.Time             `json:"linked_at"`
	Work            ProjectAftercareInput `json:"work"`
	CleaningState   string                `json:"cleaning_state"`
	ScheduleState   string                `json:"schedule_state"`
	IntervalDays    int                   `json:"interval_days"`
	NextDue         string                `json:"next_due_on"`
	Occurrence      *ids.ID               `json:"latest_occurrence_id,omitempty"`
	DueOn           *string               `json:"latest_due_on,omitempty"`
	OccurrenceState *string               `json:"latest_occurrence_state,omitempty"`
}
