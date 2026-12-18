package domainkit

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"time"
)

// ReplayDecision identifies one failure of an existing event. Payloads, money
// commands and caller-selected subjects are deliberately outside this contract.
type ReplayDecision struct {
	Command  ids.ID    `json:"command_id"`
	Event    ids.ID    `json:"event_id"`
	Failure  time.Time `json:"dead_at"`
	Attempts int       `json:"attempts"`
	Reason   string    `json:"reason_code"`
	Maker    ids.ID    `json:"maker"`
	Checker  ids.ID    `json:"checker"`
}

func (d ReplayDecision) Valid() bool {
	return d.Command.ValidateV7() == nil && d.Event.ValidateV7() == nil && d.Maker.ValidateV7() == nil && d.Checker.ValidateV7() == nil && d.Maker != d.Checker && d.Attempts > 0 && !d.Failure.IsZero() && (d.Reason == "BROKER_RECOVERED" || d.Reason == "CONTRACT_REPAIRED" || d.Reason == "ACL_RESTORED")
}

type OutboxObservation struct {
	Event    ids.ID     `json:"event_id"`
	Type     string     `json:"event_type"`
	State    string     `json:"state"`
	Attempts int        `json:"attempts"`
	Failure  *time.Time `json:"dead_at,omitempty"`
}
type ReplayReceipt struct {
	Decision ReplayDecision `json:"decision"`
	State    string         `json:"state"`
}
