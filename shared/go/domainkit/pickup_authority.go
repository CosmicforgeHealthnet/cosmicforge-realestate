package domainkit

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"time"
)

type PickupAuthority struct {
	Shipment ids.ID `json:"shipment_id"`
	Delegate ids.ID `json:"delegate_ref"`
}
type PickupAuthorization struct {
	CommerceHoldRequest
	PickupAuthority
	Revoke *ids.ID `json:"revoke_id,omitempty"`
}
type PickupPermit struct {
	ID       ids.ID    `json:"id"`
	Shipment ids.ID    `json:"shipment_id"`
	State    string    `json:"state"`
	Expires  time.Time `json:"expires_at"`
}
type DelegatedInspection struct {
	PickupInspection
	Permit   ids.ID `json:"permit_id"`
	Delegate ids.ID `json:"delegate_ref"`
}
