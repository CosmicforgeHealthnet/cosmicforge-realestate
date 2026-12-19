package domainkit

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"time"
)

// The acting party and target are resolved by the service owning the bid.
// Do not collect names of relatives or private supporting documents here.
type ConflictDeclaration struct {
	Kind         string `json:"resource_kind"`
	Resource     ids.ID `json:"resource_id"`
	Version      int64  `json:"version"`
	Relationship string `json:"relationship"`
}

type ConflictReceipt struct {
	ConflictDeclaration
	ID       ids.ID    `json:"id"`
	Party    string    `json:"party"`
	Blocked  bool      `json:"blocks_award"`
	Recorded time.Time `json:"recorded_at"`
}
