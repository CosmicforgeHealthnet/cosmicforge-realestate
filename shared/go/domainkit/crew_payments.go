package domainkit

import (
	"encoding/json"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

// CrewTerms binds one approved time sheet to its own payable. It carries
// references only and conveys no authority over the customer's collection.
type CrewTerms struct {
	Payment           ids.ID    `json:"payment_id"`
	EmployerAuthority ids.ID    `json:"company_authority_id"`
	Sheet             ids.ID    `json:"timesheet_id"`
	Assignment        ids.ID    `json:"assignment_id"`
	Employee          ids.ID    `json:"worker_id"`
	Agreement         string    `json:"agreement_digest"`
	Policy            ids.ID    `json:"policy_id"`
	Version           string    `json:"policy_version"`
	Amount            int64     `json:"amount_minor"`
	Fee               int64     `json:"fee_minor"`
	Tax               int64     `json:"tax_minor"`
	Expires           time.Time `json:"expires_at"`
}

func (d CrewTerms) Digest() string {
	d.Expires = d.Expires.UTC()
	raw, _ := json.Marshal(d)
	return security.SHA256Hex(raw)
}

type CrewCollection struct {
	Terms   CrewTerms `json:"terms"`
	Consent string    `json:"terms_digest"`
	Action  string    `json:"action"`
	Email   string    `json:"email,omitempty"`
}
type CrewBacking struct {
	Payment    ids.ID  `json:"payment_id"`
	Sheet      ids.ID  `json:"timesheet_id"`
	Payer      ids.ID  `json:"payer_ref"`
	Terms      string  `json:"terms_digest"`
	Amount     int64   `json:"amount_minor"`
	Fee        int64   `json:"fee_minor"`
	Tax        int64   `json:"tax_minor"`
	State      string  `json:"state"`
	Intent     *ids.ID `json:"intent_id,omitempty"`
	Allocation *ids.ID `json:"allocation_id,omitempty"`
	Released   int64   `json:"released_minor"`
	Refunded   int64   `json:"refunded_minor"`
	Reversed   bool    `json:"reversed"`
	Checkout   *string `json:"checkout_url,omitempty"`
}
