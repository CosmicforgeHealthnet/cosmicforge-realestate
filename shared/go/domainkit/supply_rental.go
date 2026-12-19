package domainkit

import (
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

type SupplyRentalTerms struct {
	Agreement string    `json:"agreement_digest"`
	Equipment ids.ID    `json:"equipment_id"`
	Revision  int64     `json:"listing_version"`
	Start     time.Time `json:"starts_at"`
	Units     int       `json:"duration_units"`
	Rent      int64     `json:"rent_minor"`
	Deposit   int64     `json:"deposit_minor"`
}

// This receipt is derived only on the signed source read. Provider still
// has to match a live Payment allocation before releasing equipment.
type SupplyRentalAuthority struct {
	Principal  ids.ID  `json:"principal_id"`
	Approval   *ids.ID `json:"approval_id,omitempty"`
	Intent     *ids.ID `json:"intent_id,omitempty"`
	Allocation *ids.ID `json:"allocation_id,omitempty"`
	Invoice    string  `json:"invoice_digest,omitempty"`
}

func (i SupplyInvoice) validRental(o SupplyOrder) bool {
	p, t, v := o.Provider, o.Terms, i.Rental
	return o.Action == ManagedRental && p != nil && p.Command == o.ID && p.ID == i.Order && i.Command == o.ID && i.SourceDigest == o.Digest && p.Digest == o.Digest &&
		t.Start != nil && v.Start.Equal(t.Start.UTC().Truncate(time.Microsecond)) && v.Equipment == t.Listing && v.Revision == t.Revision && v.Units == t.Duration &&
		v.Deposit == t.RentalDeposit && i.Tax == t.RentalTax && v.Deposit >= 0 && i.Tax >= 0 && v.Rent > 0 && v.Rent == i.Amount-i.Tax-v.Deposit &&
		i.Currency == t.Currency && i.Amount == t.Amount && i.Fee >= 0 && i.Fee < v.Rent && i.Delivery == "" && projectDigest(v.Agreement) &&
		i.Policy.ValidateV7() == nil && i.Revision != "" && !i.Expires.After(t.Deadline) && i.Digest == i.ComputeDigest()
}
func (i SupplyInvoice) beneficiary() (string, int64) {
	if i.Rental != nil {
		return "rent", i.Rental.Rent - i.Fee
	}
	return "goods", i.Amount - i.Tax - i.Fee
}
func (o SupplyOrder) RentalFundingConfirmed() bool {
	p := o.Payment
	return o.Action == ManagedRental && o.PaymentApproval != nil && o.Provider != nil && o.Provider.Invoice != nil && o.PaymentDigest == o.Provider.Invoice.Digest && p != nil &&
		o.Provider.Invoice.Valid(o) && o.Provider.Invoice.Rental != nil && p.Amount == o.Terms.Amount && p.Currency == o.Terms.Currency &&
		o.PaymentApproval.ValidateV7() == nil && p.Intent.ValidateV7() == nil && p.State == "VERIFIED_SUCCESS" && p.Funded && !p.Review && p.Reversed == 0 && p.Refunded == 0 && p.Allocation != nil && p.Allocation.Released == 0 && p.Allocation.ID.ValidateV7() == nil && p.Allocation.Version >= 1 && p.Allocation.Seller == o.Provider.Invoice.Rental.Rent-o.Provider.Invoice.Fee
}
func (s SupplyRecord) RentalGrant(g ManagedGrant) ManagedGrant {
	if g.Action != ManagedRental {
		return g
	}
	a := SupplyRentalAuthority{Principal: s.Principal}
	if o := s.Order; o.RentalFundingConfirmed() {
		a.Approval = o.PaymentApproval
		a.Intent = &o.Payment.Intent
		a.Allocation = &o.Payment.Allocation.ID
		a.Invoice = o.PaymentDigest
	}
	g.RentalAuthority = &a
	return g
}
