package domainkit

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"time"
)

// One already accepted visit. A contract count does not grant further authority.
type PeriodInstruction struct {
	BookingConsent
	Pool     ids.ID    `json:"pool_id,omitzero"` // Payment takes the funded pool of the wallet when it is left out
	Due      time.Time `json:"deduct_at"`
	Expires  time.Time `json:"expires_at"`
	Currency string    `json:"currency"`
}
type PeriodApproval struct {
	PeriodInstruction
	Wallet  ids.ID `json:"wallet_id"`
	Booking ids.ID `json:"booking_id"`
}
type PeriodReceipt struct {
	Booking    ids.ID    `json:"booking_id"`
	Payment    ids.ID    `json:"payment_id"`
	Terms      string    `json:"terms_digest"`
	Pool       ids.ID    `json:"pool_id"`
	Amount     int64     `json:"amount_minor"`
	Currency   string    `json:"currency"`
	Due        time.Time `json:"deduct_at"`
	Expires    time.Time `json:"expires_at"`
	State      string    `json:"state"`
	Allocation *ids.ID   `json:"allocation_id,omitempty"`
}

type PeriodCancel struct {
	Booking ids.ID `json:"booking_id"`
}
