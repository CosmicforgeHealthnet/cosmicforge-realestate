package domainkit

import "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"

// ServiceWarrantyAction is delegated by the signed Marketplace account.
// Version identifies the issuer offer or current warranty, and ClaimVersion
// separately guards decisions on a previously submitted claim.
type ServiceWarrantyAction struct {
	Action       string  `json:"action"`
	Version      int64   `json:"version"`
	Recipient    *ids.ID `json:"recipient_id,omitempty"`
	Detail       string  `json:"detail,omitempty"`
	Media        *ids.ID `json:"media_id,omitempty"`
	Claim        *ids.ID `json:"claim_id,omitempty"`
	ClaimVersion int64   `json:"claim_version,omitempty"`
}

type ServiceWarrantyReceipt struct {
	ID       ids.ID `json:"id"`
	Warranty ids.ID `json:"warranty_id"`
	Version  int64  `json:"version"`
	State    string `json:"state"`
}
