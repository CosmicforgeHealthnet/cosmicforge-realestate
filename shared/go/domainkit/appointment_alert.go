package domainkit

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"time"
)

// AppointmentAlert is a short-lived internal authority for one Marketplace
// notice. It carries no contact, directions, employee or report content.
type AppointmentAlert struct {
	Event    ids.ID    `json:"event_id"`
	Resource ids.ID    `json:"resource_id"`
	Topic    string    `json:"event_type"`
	Kind     string    `json:"kind"`
	Booking  ids.ID    `json:"booking_id"`
	Buyer    ids.ID    `json:"buyer_id"`
	Slot     ids.ID    `json:"slot_id"`
	Until    time.Time `json:"expires_at"`
}
