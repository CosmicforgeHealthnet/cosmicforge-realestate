package domainkit

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"time"
)

type OrderDisputeInput struct {
	Action      string   `json:"action"`
	Order       ids.ID   `json:"order_id"`
	Line        ids.ID   `json:"line_id"`
	Version     int64    `json:"order_version"`
	Reason      string   `json:"reason,omitempty"`
	Detail      string   `json:"detail"`
	Evidence    []ids.ID `json:"evidence_media_ids,omitempty"`
	Case        *ids.ID  `json:"dispute_id,omitempty"`
	CaseVersion int64    `json:"dispute_version,omitempty"`
}

type BuyerOrderDispute struct {
	CommerceHoldRequest
	OrderDisputeInput
}

type OrderDispute struct {
	ID             ids.ID     `json:"id"`
	Order          ids.ID     `json:"order_id"`
	Line           ids.ID     `json:"line_id"`
	Version        int64      `json:"version"`
	Reason         string     `json:"reason"`
	State          string     `json:"state"`
	Created        time.Time  `json:"created_at"`
	Decision       string     `json:"decision,omitempty"`
	Decided        *time.Time `json:"decided_at,omitempty"`
	Appealed       *time.Time `json:"appealed_at,omitempty"`
	AppealDecision string     `json:"appeal_decision,omitempty"`
	AppealDecided  *time.Time `json:"appeal_decided_at,omitempty"`
	Resolved       *time.Time `json:"resolved_at,omitempty"`
}
