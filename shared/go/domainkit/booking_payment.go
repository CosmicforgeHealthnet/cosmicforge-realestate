package domainkit

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"time"
)

// BookingCharge is one accepted visit. A series does not authorize future debits.
type BookingCharge struct {
	Booking   ids.ID    `json:"booking_id"`
	Payment   ids.ID    `json:"payment_id"`
	Agreement string    `json:"agreement_digest"`
	Report    string    `json:"report_digest"`
	Labour    int64     `json:"labour_minor"`
	Materials int64     `json:"materials_minor"`
	Callout   int64     `json:"callout_minor"`
	Expires   time.Time `json:"expires_at"`
}
type BookingPayment struct {
	BookingCharge
	State    string `json:"state"`
	Terms    string `json:"terms_digest,omitempty"`
	Refunded int64  `json:"refunded_minor"`
}
type BookingConsent struct {
	Payment   ids.ID `json:"payment_id"`
	Terms     string `json:"terms_digest"`
	Amount    int64  `json:"amount_minor"`
	Authorize bool   `json:"authorize"`
}
type BookingBacking struct {
	Booking    ids.ID        `json:"booking_id"`
	Quote      ids.ID        `json:"quote_id"`
	Buyer      ids.ID        `json:"buyer_ref"`
	Agreement  string        `json:"agreement_digest"`
	Terms      string        `json:"terms_digest"`
	Policy     string        `json:"policy_version"`
	Amount     int64         `json:"amount_minor"`
	Labour     int64         `json:"labour_minor"`
	Materials  int64         `json:"materials_minor"`
	Callout    int64         `json:"callout_minor"`
	Fee        int64         `json:"fee_minor"`
	Tax        int64         `json:"tax_minor"`
	Currency   string        `json:"currency"`
	Intent     *ids.ID       `json:"intent_id,omitempty"`
	Allocation *ids.ID       `json:"allocation_id,omitempty"`
	State      string        `json:"state"`
	Refunded   int64         `json:"refunded_minor"`
	Funded     bool          `json:"funded"`
	Conditions []string      `json:"release_conditions"`
	Protected  bool          `json:"protected"`
	Reversed   bool          `json:"reversed"`
	Lines      []BookingLine `json:"lines"`
}
type BookingLine struct {
	ID       ids.ID `json:"line_id"`
	Amount   int64  `json:"amount_minor"`
	Released int64  `json:"released_minor"`
}
