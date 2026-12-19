package domainkit

import (
	"encoding/json"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

// DeliveryTerms covers one accepted, separately invoiced freight job.
// Tax is already included in the approved carrier quote.
type DeliveryTerms struct {
	Payment   ids.ID    `json:"payment_id"`
	Invoice   ids.ID    `json:"invoice_id"`
	Order     ids.ID    `json:"order_id"`
	Job       ids.ID    `json:"job_id"`
	Carrier   ids.ID    `json:"carrier_workspace_id"`
	Proof     ids.ID    `json:"proof_ref"`
	Agreement string    `json:"agreement_digest"`
	Policy    ids.ID    `json:"policy_id"`
	Version   string    `json:"policy_version"`
	Amount    int64     `json:"amount_minor"`
	Tax       int64     `json:"tax_minor"`
	Fee       int64     `json:"fee_minor"`
	Expires   time.Time `json:"expires_at"`
}

func (d DeliveryTerms) Digest() string {
	d.Expires = d.Expires.UTC()
	raw, _ := json.Marshal(d)
	return security.SHA256Hex(raw)
}

type DeliveryCollection struct {
	Terms   DeliveryTerms `json:"terms"`
	Consent string        `json:"terms_digest"`
	Action  string        `json:"action"`
	Email   string        `json:"email,omitempty"`
}

type DeliveryBacking struct {
	Payment    ids.ID  `json:"payment_id"`
	Job        ids.ID  `json:"job_id"`
	Payer      ids.ID  `json:"payer_ref"`
	Terms      string  `json:"terms_digest"`
	Amount     int64   `json:"amount_minor"`
	Tax        int64   `json:"tax_minor"`
	Fee        int64   `json:"fee_minor"`
	State      string  `json:"state"`
	Intent     *ids.ID `json:"intent_id,omitempty"`
	Allocation *ids.ID `json:"allocation_id,omitempty"`
	Released   int64   `json:"released_minor"`
	Refunded   int64   `json:"refunded_minor"`
	Reversed   bool    `json:"reversed"`
	Checkout   *string `json:"checkout_url,omitempty"`
}
