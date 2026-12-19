package domainkit

import (
	"encoding/json"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

type ContractProposal struct {
	Booking ids.ID `json:"booking_id"`
	Version int64  `json:"version"`
	Digest  string `json:"booking_digest"`
	Cycle   string `json:"invoice_cycle"`
}

type ContractTerms struct {
	ContractProposal
	Visit       BookingTerms `json:"visit"`
	Expires     time.Time    `json:"expires_at"`
	Renewal     string       `json:"renewal"`
	Termination string       `json:"termination"`
}

type ContractQuote struct {
	Terms  ContractTerms `json:"terms"`
	Digest string        `json:"digest"`
}

func (c ContractTerms) Fingerprint() string {
	raw, e := json.Marshal(c)
	if e != nil {
		return ""
	}
	return security.SHA256Hex(raw)
}

func (q ContractQuote) Matches(id ids.ID) bool {
	v := q.Terms
	s := v.Visit.Slot.Schedule
	if v.Booking != id || v.Visit.Contract == nil || *v.Visit.Contract != id || v.Version != 1 || v.Expires.IsZero() || v.Renewal != "EXPLICIT_APPROVAL" || v.Termination != "FUTURE_VISITS_ONLY" ||
		(v.Cycle != "PER_VISIT" && v.Cycle != "WEEKLY" && v.Cycle != "MONTHLY") || s == nil || s.Count < 2 || s.Count > 52 || s.Count != len(s.Dates) || v.Visit.Service.Rate <= 0 || v.Visit.Service.Rate > 9007199254740991/int64(s.Count) || s.Total != int64(s.Count)*v.Visit.Service.Rate {
		return false
	}
	raw, e := json.Marshal(v.Visit)
	return e == nil && v.Digest == security.SHA256Hex(raw) && len(q.Digest) == 64 && q.Digest == v.Fingerprint()
}

// ContractStatement groups actual invoice references for one local service
// period. Individual visit invoices remain the only amounts payable.
type ContractStatement struct {
	Period   string   `json:"period"`
	Currency string   `json:"currency"`
	Visits   []ids.ID `json:"booking_ids"`
	Invoices []ids.ID `json:"invoice_ids"`
	Invoiced int64    `json:"invoiced_minor"`
}
