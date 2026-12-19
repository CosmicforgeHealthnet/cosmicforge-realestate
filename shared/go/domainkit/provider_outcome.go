package domainkit

import "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"

// ProviderOutcome is one beneficiary's current allocation. It does not expose
// the payer, other beneficiaries, balances, destinations or rail references.
type ProviderOutcome struct {
	Recovery   bool                  `json:"recovery_pending,omitempty"`
	Authority  ids.ID                `json:"authority_id"`
	Wallet     ids.ID                `json:"wallet_id"`
	Quote      ids.ID                `json:"quote_id"`
	Intent     ids.ID                `json:"intent_id"`
	Allocation ids.ID                `json:"allocation_id"`
	Role       string                `json:"role"`
	Currency   string                `json:"currency"`
	Collection string                `json:"collection"`
	Funded     bool                  `json:"funded"`
	Reversed   bool                  `json:"reversed"`
	Lines      []ProviderOutcomeLine `json:"lines"`
}

type ProviderOutcomeLine struct {
	ID             ids.ID `json:"line_id"`
	State          string `json:"state"`
	Allocated      int64  `json:"allocated_minor"`
	Released       int64  `json:"released_minor"`
	Reserved       int64  `json:"reserved_minor"`
	Paid           int64  `json:"paid_minor"`
	Refunded       int64  `json:"refunded_minor"`
	Withheld       int64  `json:"withheld_minor"`
	DisputedMinor  int64  `json:"disputed_minor"`
	Disputed       bool   `json:"disputed"`
	PayoutReversed bool   `json:"payout_reversed"`
	RefundReversed bool   `json:"refund_reversed"`
}
