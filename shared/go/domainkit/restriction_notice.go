package domainkit

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"time"
)

// RestrictionLookup uses a signed service request so even cursor and
// single-recipient checks never place account identifiers in a URL.
type RestrictionLookup struct {
	After  *ids.ID `json:"after,omitempty"`
	Target *ids.ID `json:"target,omitempty"`
}

type RestrictionRecipients struct {
	Event    ids.ID    `json:"event_id"`
	Category ids.ID    `json:"category_case_id"`
	Version  int64     `json:"grant_version"`
	Until    time.Time `json:"expires_at"`
	Buyers   []ids.ID  `json:"buyers"`
}
