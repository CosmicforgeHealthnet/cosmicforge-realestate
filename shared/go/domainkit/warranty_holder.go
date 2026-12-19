package domainkit

import (
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

type WarrantyInvitation struct {
	Warranty  ids.ID `json:"warranty_id"`
	Recipient ids.ID `json:"recipient_account_id"`
	Version   int64  `json:"version"`
}
type BuyerWarrantyInvitation struct {
	CommerceHoldRequest
	WarrantyInvitation
}
type WarrantyInvitationAck struct {
	ID ids.ID `json:"invitation_id"`
	WarrantyInvitation
	Terms   string    `json:"terms_digest"`
	Expires time.Time `json:"expires_at"`
}
type WarrantyTransfer struct {
	ID       ids.ID `json:"invitation_id"`
	Terms    string `json:"terms_digest"`
	Decision string `json:"decision"`
}
type HolderTransfer struct {
	WarrantyTransfer
	Warranty ids.ID `json:"warranty_id"`
	Actor    ids.ID `json:"actor_ref"`
}
type WarrantyRecord struct {
	ProductWarranty
	Title      string     `json:"title"`
	Access     string     `json:"access"`
	Invitation *ids.ID    `json:"invitation_id,omitempty"`
	Digest     string     `json:"terms_digest,omitempty"`
	Expires    *time.Time `json:"expires_at,omitempty"`
}
type WarrantyVisit struct {
	ID      ids.ID    `json:"id"`
	Version int64     `json:"claim_version"`
	Purpose string    `json:"purpose"`
	Start   time.Time `json:"starts_at"`
	End     time.Time `json:"ends_at"`
	State   string    `json:"state"`
}
type VisitChoice struct {
	Visit    ids.ID `json:"visit_id"`
	Claim    ids.ID `json:"claim_id"`
	Version  int64  `json:"claim_version"`
	Decision string `json:"decision"`
}
type HolderVisitChoice struct {
	VisitChoice
	Warranty ids.ID `json:"warranty_id"`
	Actor    ids.ID `json:"actor_ref"`
}
type ProductClaimInput struct {
	ClaimInput
	Serial   string   `json:"serial,omitempty"`
	Evidence []ids.ID `json:"evidence_media_ids,omitempty"`
}
