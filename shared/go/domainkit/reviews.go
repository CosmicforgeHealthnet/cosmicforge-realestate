package domainkit

import "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"

type FeedbackInput struct {
	Source      string         `json:"source_kind"`
	SourceID    ids.ID         `json:"source_id"`
	Dimensions  map[string]int `json:"dimensions,omitempty"`
	Detail      string         `json:"detail"`
	Signal      string         `json:"signal,omitempty"`
	Evidence    []ids.ID       `json:"evidence_media_ids,omitempty"`
	Independent bool           `json:"independent"`
}
type BuyerFeedback struct {
	FeedbackInput
	Buyer     ids.ID `json:"buyer_ref"`
	EmailHash string `json:"email_hash"`
}
type FeedbackReceipt struct {
	ID    ids.ID `json:"id"`
	Kind  string `json:"kind"`
	State string `json:"state"`
}
