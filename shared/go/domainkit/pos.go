package domainkit

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"time"
)

// POSOffer omits cashier, device and inventory references from buyer readback.
type POSOffer struct {
	Payment   ids.ID       `json:"payment_id"`
	Agreement string       `json:"agreement_digest"`
	Seller    ids.ID       `json:"workspace_id"`
	Lines     []QuotedLine `json:"lines"`
	Goods     int64        `json:"goods_minor"`
	Expires   time.Time    `json:"expires_at"`
}
type POSCharge struct {
	POSOffer
	State    string `json:"state"`
	Terms    string `json:"terms_digest,omitempty"`
	Refunded int64  `json:"refunded_minor"`
	Receipt  *int64 `json:"receipt_number,omitempty"`
}
type POSBacking struct {
	Quote      ids.ID        `json:"quote_id"`
	Buyer      ids.ID        `json:"buyer_ref"`
	Agreement  string        `json:"agreement_digest"`
	Terms      string        `json:"terms_digest"`
	Policy     string        `json:"policy_version"`
	Amount     int64         `json:"amount_minor"`
	Goods      int64         `json:"goods_minor"`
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
