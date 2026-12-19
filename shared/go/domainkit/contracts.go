package domainkit

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"time"
)

type ContractAction struct {
	Version    int64   `json:"version"`
	Digest     string  `json:"digest"`
	Reason     string  `json:"reason"`
	Next       *ids.ID `json:"next_id,omitempty"`
	NextDigest string  `json:"next_digest,omitempty"`
}
type ContractDecision struct {
	ContractAction
	Buyer ids.ID `json:"buyer_ref"`
}
type ContractStatus struct {
	ID      ids.ID `json:"id"`
	State   string `json:"state"`
	Version int64  `json:"version"`
}
type OccurrenceInvoice struct {
	ID       ids.ID    `json:"id"`
	Amount   int64     `json:"amount_minor"`
	Currency string    `json:"currency"`
	Issued   time.Time `json:"issued_at"`
	Due      time.Time `json:"due_at"`
}
type RecurringVisit struct {
	Digest        string             `json:"digest"`
	Report        string             `json:"report_digest,omitempty"`
	Invoice       *OccurrenceInvoice `json:"invoice,omitempty"`
	ReturnDigest  string             `json:"replacement_digest,omitempty"`
	ReturnStart   *time.Time         `json:"replacement_starts_at,omitempty"`
	Missed        int                `json:"missed_count"`
	ID            ids.ID             `json:"id"`
	Version       int64              `json:"version"`
	Start         time.Time          `json:"starts_at"`
	End           time.Time          `json:"ends_at"`
	State         string             `json:"state"`
	Visit         string             `json:"visit_state"`
	Funds         string             `json:"payment_state"`
	PaymentAmount int64              `json:"authorized_minor,omitempty"`
	Refunded      int64              `json:"refunded_minor"`
	Alert         string             `json:"alert,omitempty"`
}
type ServiceContract struct {
	Approval   *ContractQuote      `json:"accepted_quote,omitempty"`
	Statements []ContractStatement `json:"statements,omitempty"`
	ContractStatus
	Zone     string           `json:"time_zone"`
	Digest   string           `json:"digest"`
	Schedule ServiceSchedule  `json:"schedule"`
	Previous *ids.ID          `json:"previous_id,omitempty"`
	Next     *ids.ID          `json:"next_id,omitempty"`
	Visits   []RecurringVisit `json:"occurrences"`
}
type ServiceContracts struct {
	Items []ServiceContract `json:"items"`
}
