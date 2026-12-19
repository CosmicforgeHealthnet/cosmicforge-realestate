package domainkit

import (
	"strconv"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// A principal nominates an exact hire for the source to approve. The BOQ
// quantity is the duration in listing units. The ceiling includes the
// refundable deposit so approval bounds total exposure before handback.
type ProjectEquipment struct {
	Listing  ids.ID    `json:"equipment_id"`
	Revision int64     `json:"listing_version"`
	Start    time.Time `json:"starts_at"`
	Deadline time.Time `json:"deadline"`
	Deposit  int64     `json:"rental_deposit_minor"`
	Tax      int64     `json:"rental_tax_minor"`
}

func (a *ProjectEquipment) matches(b *ProjectEquipment) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Listing == b.Listing && a.Revision == b.Revision && a.Start.Equal(b.Start) && a.Deadline.Equal(b.Deadline) && a.Deposit == b.Deposit && a.Tax == b.Tax
}

func (l ProjectLine) validEquipment(expiry time.Time) bool {
	e := l.Equipment
	if l.Kind != "EQUIPMENT" {
		return e == nil
	}
	n, err := strconv.Atoi(l.Quantity)
	if e == nil || e.Listing.ValidateV7() != nil || e.Revision < 1 || e.Deadline.IsZero() || !e.Start.After(e.Deadline) || !e.Start.Before(expiry) || e.Deposit < 0 || e.Deposit >= l.Ceiling || e.Tax < 0 || e.Tax >= l.Ceiling-e.Deposit || err != nil || n < 1 || n > 8760 {
		return false
	}
	switch l.Unit {
	case "HOUR":
		return !e.Start.Add(time.Duration(n) * time.Hour).After(expiry)
	case "DAY":
		return !e.Start.AddDate(0, 0, n).After(expiry)
	case "WEEK":
		return !e.Start.AddDate(0, 0, n*7).After(expiry)
	case "MONTH":
		first := time.Date(e.Start.Year(), e.Start.Month(), 1, e.Start.Hour(), e.Start.Minute(), e.Start.Second(), e.Start.Nanosecond(), e.Start.Location()).AddDate(0, n, 0)
		return !first.AddDate(0, 0, min(e.Start.Day(), first.AddDate(0, 1, -1).Day())-1).After(expiry)
	}
	return false
}

type ProjectHireRef struct {
	Grant    ids.ID `json:"grant_id"`
	Contract ids.ID `json:"contract_id"`
	Line     ids.ID `json:"line_id"`
	Digest   string `json:"schedule_digest"`
}

func (r ProjectHireRef) valid() bool {
	return r.Contract.ValidateV7() == nil && r.Grant.ValidateV7() == nil && r.Line.ValidateV7() == nil && projectDigest(r.Digest)
}

// MatchHire requires a source-issued order on the very property, line and
// schedule approved by the inspector and sponsor. It grants no payer rights.
func (s ProjectSchedule) MatchHire(domain platform.Domain, property ids.ID, t ManagedTerms, now time.Time) (ProjectLine, bool) {
	r := t.ProjectHire
	if r == nil || !r.valid() || !s.Valid(now) || s.Grant.ID != r.Grant || s.Grant.Source != domain || s.Grant.Property != property || s.Grant.Contract != r.Contract || s.Digest != r.Digest || s.Grant.Currency != t.Currency || t.Start == nil || t.UnitID != nil {
		return ProjectLine{}, false
	}
	for _, l := range s.Lines {
		if l.ID == r.Line && l.Kind == "EQUIPMENT" && l.Ceiling == t.Amount && l.Quantity == strconv.Itoa(t.Duration) &&
			l.Equipment.matches(&ProjectEquipment{Listing: t.Listing, Revision: t.Revision, Start: *t.Start, Deadline: t.Deadline, Deposit: t.RentalDeposit, Tax: t.RentalTax}) {
			return l, true
		}
	}
	return ProjectLine{}, false
}

// Evidence omits payment identifiers, wallets, signers and customer details.
type ProjectHireReceipt struct {
	Agreement string `json:"agreement_digest"`
	Invoice   string `json:"invoice_digest"`
	Usage     int64  `json:"usage_minutes"`
	Refund    int64  `json:"refunded_deposit_minor"`
}

func (x ProjectLineOutcome) hireMatches(l ProjectLine) bool {
	h := x.Hire
	return h != nil && l.Equipment != nil && projectDigest(h.Agreement) && projectDigest(h.Invoice) && h.Usage >= 0 && h.Refund == l.Equipment.Deposit && x.Amount == l.Ceiling-h.Refund &&
		x.Booking == nil && x.Orders == 0 && x.Consumed == "" && x.Waste == "" && x.Loss == "" && x.Returned == ""
}
