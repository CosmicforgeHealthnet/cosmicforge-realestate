package domainkit

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"time"
)

type DeliveryAppointment struct {
	Start     time.Time `json:"starts_at"`
	End       time.Time `json:"ends_at"`
	Loading   string    `json:"loading_by"`
	Unloading string    `json:"unloading_by"`
	Payer     string    `json:"fee_payer"`
}
type SiteDelivery struct {
	DeliveryAppointment
	Instructions string `json:"instructions"`
	Consent      bool   `json:"allow_seller_access"`
}

type DeliverySelection struct {
	Site        *SiteDelivery `json:"site,omitempty"`
	Shipment    ids.ID        `json:"shipment_id"`
	Destination ids.ID        `json:"destination_ref"`
	Region      string        `json:"region"`
	Mode        string        `json:"mode"`
}
type BuyerDelivery struct {
	CommerceHoldRequest
	DeliverySelection
}
