package domainkit

import (
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// PolicyRevenue is an operational observation over existing Payment
// allocations. It is not a recognition decision or another ledger.
type PolicyRevenue struct {
	Policy   ids.ID          `json:"policy_id"`
	Key      string          `json:"policy_key"`
	Version  string          `json:"policy_version"`
	Currency string          `json:"currency"`
	Observed time.Time       `json:"observed_at"`
	Items    []RevenueTotals `json:"items"`
}

type RevenueTotals struct {
	Entity        string `json:"legal_entity"`
	Allocations   int64  `json:"allocations"`
	Funded        int64  `json:"settled_allocations"`
	Review        int64  `json:"review_allocations"`
	Gross         int64  `json:"allocated_gross_minor"`
	GMV           int64  `json:"gmv_minor"`
	Tax           int64  `json:"tax_minor"`
	Deposits      int64  `json:"deposits_minor"`
	Other         int64  `json:"other_minor"`
	Beneficiaries int64  `json:"beneficiary_net_minor"`
	Commission    int64  `json:"commission_allocated_minor"`
	Released      int64  `json:"commission_released_minor"`
	Posted        int64  `json:"commission_posted_minor"`
	ReviewPosted  int64  `json:"commission_posted_under_review_minor"`
	Refunded      int64  `json:"confirmed_refunds_minor"`
	Reversed      int64  `json:"collection_reversals_minor"`
}
