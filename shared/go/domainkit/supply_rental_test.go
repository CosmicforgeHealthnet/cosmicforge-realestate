package domainkit

import (
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestManagedRentalApproval(t *testing.T) {
	now := time.Now().UTC()
	start := now.Add(2 * time.Hour)
	actor := ids.New()
	terms := ManagedTerms{SourceVersion: 1, Listing: ids.New(), Revision: 3, Amount: 9040, Currency: "NGN", Deadline: now.Add(time.Hour), Start: &start, Duration: 1, RentalDeposit: 5000, RentalTax: 40}
	s := ProposeSupply(actor, ids.New(), actor, SupplyInput{Action: ManagedRental, Property: ids.New(), Terms: terms}, nil, nil)
	review := func(action, digest string, usage int64) error {
		return s.Review(SupplyReview{Version: s.Order.Version, Digest: digest, Action: action, Reason: "Equipment returned to store", Usage: usage}, ids.New(), now)
	}
	if e := review("AUTHORIZE", s.Order.Digest, 0); e != nil {
		t.Fatal(e)
	}
	p := SupplyStatus{ManagedResult: ManagedResult{ID: ids.New(), Command: s.Order.ID, Version: 1, State: "HELD"}, Digest: s.Order.Digest}
	observe := func(state string) {
		t.Helper()
		p.State = state
		if e := s.Observe(p, s.Order.Version, now); e != nil {
			t.Fatal(state, e)
		}
		p.Version++
	}
	observe("HELD")
	if _, e := s.Order.Decide("CANCEL", s.Order.Digest, "Released unused reservation", now); e != nil {
		t.Fatal(e)
	}
	i := SupplyInvoice{Order: p.ID, Command: p.Command, SourceDigest: p.Digest, Amount: 9040, Tax: 40, Fee: 80, Currency: "NGN", Policy: ids.New(), Revision: "rental-1", Expires: terms.Deadline,
		Rental: &SupplyRentalTerms{Agreement: strings.Repeat("a", 64), Equipment: terms.Listing, Revision: 3, Start: start.Truncate(time.Microsecond), Units: 1, Rent: 4000, Deposit: 5000}}
	i.Digest = i.ComputeDigest()
	p.Invoice = &i
	observe("PAYMENT_PENDING")
	changed := i
	alternate := *i.Rental
	alternate.Deposit--
	alternate.Rent++
	changed.Rental = &alternate
	changed.Digest = changed.ComputeDigest()
	if changed.Valid(s.Order) || review("PAY", changed.Digest, 0) == nil || review("PAY", i.Digest, 0) != nil {
		t.Fatal("deposit or approval mismatch")
	}
	for _, d := range []platform.Domain{platform.DomainBusinessOperations, platform.DomainIndividualOwner} {
		q := s.invoiceQuote(d, ids.New(), "OWNER", string(d)+":"+actor.String())
		if q.Business != "property-rental:"+p.ID.String() || q.Agreement != p.ID.String() || q.Revision != i.Rental.Agreement || q.Version != i.Digest || len(q.Components) != 3 || q.Components[0].Amount != 4000 || q.Components[0].Fee != 80 || q.Components[2].Kind != "DEPOSIT" || q.Components[2].Authority != nil || q.Components[2].Amount != 5000 {
			t.Fatal("quote changed the liability")
		}
	}
	pay := SupplyPayment{Intent: ids.New(), State: "VERIFIED_SUCCESS", Amount: 9040, Currency: "NGN", Funded: true}
	a := supplyAllocationSnapshot{ID: ids.New(), Intent: pay.Intent, Quote: i.Command, Policy: i.Policy, Currency: i.Currency, Version: 1}
	add := func(ref, kind string, authority ids.ID, n int64) {
		a.Lines = append(a.Lines, supplyAllocationLine{ID: ids.New(), Authority: authority, Component: ref, Kind: kind, Amount: n, Currency: i.Currency})
	}
	add("rent", "BENEFICIARY", i.Order, 3920)
	add("rent", "PLATFORM", ids.New(), 80)
	add("tax", "TAX", ids.New(), 40)
	if _, e := a.match(i, pay); e == nil {
		t.Fatal("missing deposit")
	}
	add("deposit", "DEPOSIT", ids.New(), 5000)
	a.Lines[3].Released = 1
	if _, e := a.match(i, pay); e == nil {
		t.Fatal("deposit converted to earnings")
	}
	a.Lines[3].Released = 0
	allocation, e := a.match(i, pay)
	if e != nil {
		t.Fatal(e)
	}
	if e = s.ApplySupplyPayment(s.Order.Version, pay); e != nil {
		t.Fatal(e)
	}
	if review("CONFIRM_RENTAL", i.Digest, 0) == nil {
		t.Fatal("unallocated hire confirmed")
	}
	s.Order.Payment.Allocation = allocation
	s.Order.Payment.Reversed = 1
	if s.RentalGrant(s.Grant).RentalAuthority.Allocation != nil || review("CONFIRM_RENTAL", i.Digest, 0) == nil {
		t.Fatal("reversed funds authorized release")
	}
	s.Order.Payment.Reversed = 0
	if review("CONFIRM_RENTAL", i.Digest, 0) != nil || review("CONFIRM_RENTAL", i.Digest, 0) == nil {
		t.Fatal("duplicate confirmation")
	}
	g := s.RentalGrant(s.Grant)
	if g.RentalAuthority.Allocation == nil || *g.RentalAuthority.Allocation != allocation.ID || g.Decision.Action != "CONFIRM_RENTAL" {
		t.Fatal("missing confirmation authority")
	}
	observe("CONFIRMED")
	if review("RETURN_RENTAL", i.Digest, 10) == nil {
		t.Fatal("return before pickup")
	}
	observe("OUT")
	if review("RETURN_RENTAL", i.Digest, -1) == nil || review("RETURN_RENTAL", i.Digest, 10) != nil || s.Grant.Decision.Usage != 10 {
		t.Fatal("return usage not bound")
	}
	observe("RETURNED")
}
