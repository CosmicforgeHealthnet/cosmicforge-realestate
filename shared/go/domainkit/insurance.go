package domainkit

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"time"
)

// The authenticated principal supplies identity, never a body field.
type IncidentReport struct {
	Source   string     `json:"source_kind"`
	SourceID ids.ID     `json:"source_id"`
	Occurred *time.Time `json:"occurred_at,omitempty"`
	Reason   string     `json:"reason"`
	Detail   string     `json:"detail"`
	Files    []ids.ID   `json:"evidence_media_ids"`
}

type InsuranceClaim struct {
	Incident ids.ID   `json:"incident_id"`
	Policy   ids.ID   `json:"policy_id"`
	Remedy   string   `json:"requested_remedy"`
	Detail   string   `json:"detail"`
	Files    []ids.ID `json:"evidence_media_ids"`
}
type ClaimEvidence struct {
	Version int64    `json:"version"`
	Detail  string   `json:"detail"`
	Files   []ids.ID `json:"evidence_media_ids"`
}
type ClaimWorkResponse struct {
	Version int64  `json:"version"`
	Digest  string `json:"confirmation_digest"`
	Action  string `json:"action"`
}

type ClaimReceipt struct {
	ID      ids.ID `json:"id"`
	Version int64  `json:"version"`
	State   string `json:"state"`
}
