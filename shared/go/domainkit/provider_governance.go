package domainkit

import "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"

type ProviderDecision struct {
	Case      ids.ID `json:"case_id"`
	Feedback  ids.ID `json:"feedback_id"`
	Kind      string `json:"kind"`
	Version   int64  `json:"version"`
	Reference string `json:"source_reference"`
	Digest    string `json:"digest"`
	Outcome   string `json:"outcome"`
	Maker     ids.ID `json:"proposed_by"`
	Checker   ids.ID `json:"decided_by"`
}
type ProviderEnforcement struct {
	Decision        ProviderDecision `json:"decision"`
	State           string           `json:"state"`
	CategoryState   string           `json:"category_state"`
	CategoryVersion int64            `json:"category_version"`
}
