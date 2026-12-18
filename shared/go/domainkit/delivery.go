package domainkit

import "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"

type DeliverySelection struct {
	Shipment    ids.ID `json:"shipment_id"`
	Destination ids.ID `json:"destination_ref"`
	Region      string `json:"region"`
	Mode        string `json:"mode"`
}
type BuyerDelivery struct {
	CommerceHoldRequest
	DeliverySelection
}
