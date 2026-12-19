package domainkit

import (
	"encoding/json"
	"fmt"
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
	Refunded int64    `json:"refunded_minor"`
	InReview int      `json:"visits_in_review"`
}

// ExpectedStatements derives period balances solely from the accepted schedule,
// visit invoices and the latest reconciled payment for each visit.
func (c ServiceContract) ExpectedStatements() ([]ContractStatement, bool) {
	var rows []ContractStatement
	q := c.Approval
	if q == nil {
		return rows, true
	}
	if !q.Matches(c.ID) || q.Terms.Digest != c.Digest || q.Terms.Visit.Slot.Zone != c.Zone {
		return nil, false
	}
	zone, e := time.LoadLocation(c.Zone)
	if e != nil {
		return nil, false
	}
	periods := map[string]int{}
	invoices := map[ids.ID]bool{}
	for _, v := range c.Visits {
		if v.Start.IsZero() {
			return nil, false
		}
		t := v.Start.In(zone)
		period := v.ID.String()
		switch q.Terms.Cycle {
		case "MONTHLY":
			period = t.Format("2006-01")
		case "WEEKLY":
			year, week := t.ISOWeek()
			period = fmt.Sprintf("%04d-W%02d", year, week)
		}
		i, ok := periods[period]
		if !ok {
			i = len(rows)
			periods[period] = i
			rows = append(rows, ContractStatement{Period: period, Currency: q.Terms.Visit.Service.Currency, Invoices: []ids.ID{}})
		}
		line := &rows[i]
		line.Visits = append(line.Visits, v.ID)
		if v.Refunded < 0 || v.Refunded > v.PaymentAmount || v.Refunded > 9007199254740991-line.Refunded {
			return nil, false
		}
		line.Refunded += v.Refunded
		if v.Funds == "REVIEW" {
			line.InReview++
		}
		if invoice := v.Invoice; invoice != nil {
			if invoice.ID.ValidateV7() != nil || invoices[invoice.ID] || invoice.Currency != line.Currency || invoice.Amount < 0 || invoice.Amount > 9007199254740991-line.Invoiced {
				return nil, false
			}
			invoices[invoice.ID] = true
			line.Invoices = append(line.Invoices, invoice.ID)
			line.Invoiced += invoice.Amount
		}
	}
	return rows, true
}
