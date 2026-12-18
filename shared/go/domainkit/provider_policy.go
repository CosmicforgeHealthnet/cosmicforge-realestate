package domainkit

import (
	"encoding/json"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

// ProviderPolicy is the immutable Admin-authored publication rule for one
// canonical catalogue type. A retirement is a new revision of the same rule.
type ProviderPolicy struct {
	TypeID         ids.ID    `json:"category_type_id"`
	Role           string    `json:"role"`
	SchemaVersion  int       `json:"schema_version"`
	Version        int64     `json:"version"`
	EffectiveAt    time.Time `json:"effective_at"`
	Retired        bool      `json:"retired"`
	Modes          []string  `json:"listing_modes"`
	Conditions     []string  `json:"conditions"`
	RequiredProofs []string  `json:"required_proofs"`
	Aliases        []string  `json:"aliases,omitempty"`
	Brands         []string  `json:"brands,omitempty"`
	Collections    []string  `json:"collections,omitempty"`
	Request        *ids.ID   `json:"request_id,omitempty"`
	RequiredCover  []string  `json:"required_cover,omitempty"`
}

func (p ProviderPolicy) Digest() (string, error) {
	b, err := json.Marshal(p)
	if err != nil {
		return "", err
	}
	return security.SHA256Hex(b), nil
}

type ProviderPolicyCommand struct {
	ID      ids.ID         `json:"id"`
	Policy  ProviderPolicy `json:"policy"`
	Maker   ids.ID         `json:"maker_id"`
	Checker ids.ID         `json:"checker_id"`
	Digest  string         `json:"digest"`
}
