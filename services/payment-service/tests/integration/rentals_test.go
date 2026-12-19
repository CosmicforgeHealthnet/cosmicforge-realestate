package integration

import (
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/lifecycle"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestRentalBackingDepositRefund(t *testing.T) {
	f := newLife(t, "RESIDENTIAL_INITIAL", 10000)
	f.fund(t)
	policy := makePolicy("VENDOR_RENTAL")
	policy.ContractType = "EQUIPMENT"
	policy.Product = "RENTAL"
	policy.Conditions = []string{"RETURN"}
	policy.Schedules = []string{"ONE_TIME"}
	policy.ComponentTaxes = []lifecycle.ComponentFee{fixtureTax("RENTAL", 0)}
	policy.EvidenceServices = []string{string(platform.MarketplaceService)}
	if _, err := f.l.PutPolicy(admin(), policy); err != nil {
		t.Fatal(err)
	}
	rental, buyer, vendor := ids.New(), ids.New(), ids.New()
	marketplace := ctx(platform.MarketplaceService, platform.DomainMarketplace, buyer)
	provider := ctx(platform.ArtisanService, platform.DomainArtisan, vendor)
	payer, e := f.s.EnsureWallet(marketplace, core.Provision{Domain: "marketplace", AccountID: buyer, Role: "CUSTOMER", PartyKind: "PERSON", LegalEntity: f.w.LegalEntity, Currency: "NGN", RegistrationRef: "rental-payer"})
	if e != nil {
		t.Fatal(e)
	}
	recipient, e := f.s.EnsureWallet(provider, core.Provision{Domain: "artisan", AccountID: vendor, Role: "VENDOR", PartyKind: "PERSON", LegalEntity: f.w.LegalEntity, Currency: "NGN", RegistrationRef: "rental-vendor"})
	if e != nil {
		t.Fatal(e)
	}
	for _, id := range []ids.ID{payer.IdentityID, recipient.IdentityID} {
		if e = f.s.Verification(verifier(), id, id.String(), "VERIFIED", time.Now().Add(48*time.Hour)); e != nil {
			t.Fatal(e)
		}
	}
	auth := f.authority
	auth.ID = rental
	auth.Domain = "artisan"
	auth.Role = "VENDOR"
	auth.BusinessRef = "rental:" + rental.String()
	auth.MandateRef = "accepted-terms"
	auth.OwnershipBPS = 0
	auth.WalletID = &recipient.WalletID
	auth.LegalPartyRef = "artisan:" + vendor.String()
	auth.Components = []string{"RENTAL"}
	auth.MaxMinor = 6000
	if _, e = f.l.PutAuthority(provider, auth); e != nil {
		t.Fatal(e)
	}
	expires := time.Now().Add(15 * time.Minute)
	q := f.quote
	q.ID = ids.New()
	q.Domain = "marketplace"
	q.PolicyID = policy.ID
	q.Schedule = "ONE_TIME"
	q.PayerType = "CUSTOMER"
	q.BusinessRef = auth.BusinessRef
	q.PayerWalletID = payer.WalletID
	q.LegalPartyRef = "marketplace:" + buyer.String()
	q.ExpiresAt = &expires
	q.Components = []lifecycle.Component{{Ref: "rent", Kind: "RENTAL", AmountMinor: 6000, PayerRef: q.LegalPartyRef, Recurrence: "ONE_TIME", Beneficiary: &rental}, {Ref: "deposit", Kind: "DEPOSIT", AmountMinor: 4000, PayerRef: q.LegalPartyRef, Recurrence: "REFUNDABLE_DEPOSIT"}}
	f.user = marketplace
	i := collectQuote(t, f, q, policy, "rental-payment")
	in := lifecycle.AllocationInput{IntentID: i.ID, Version: 1, Lines: []lifecycle.LineInput{{AuthorityID: rental, ComponentRef: "rent", Kind: "BENEFICIARY", AmountMinor: 6000, Currency: "NGN"}}}
	a, e := f.l.Allocate(marketplace, in)
	if e != nil {
		t.Fatal(e)
	}
	if len(a.Lines) != 2 || a.Lines[1].Kind != "DEPOSIT" || a.Lines[1].WalletID == nil || *a.Lines[1].WalletID != payer.WalletID {
		t.Fatal("deposit commingled", a)
	}
	if _, e = f.l.RentalBacking(marketplace, q.ID); e == nil {
		t.Fatal("source bypassed restricted projection")
	}
	if b, e := f.l.RentalBacking(provider, q.ID); e != nil || b.Protected {
		t.Fatal("unfunded rental", b, e)
	}
	f.p.charge, _ = f.fake.VerifyCharge(system(), i.Reference)
	if e = f.l.ConfirmFunding(admin(), lifecycle.FundingInput{IntentID: i.ID, SettlementRef: "42", CashEvidenceRef: "rental-cash", Approvers: []string{"a", "b"}}); e != nil {
		t.Fatal(e)
	}
	if _, e = f.l.ProviderClearance(marketplace, vendor); e == nil {
		t.Fatal("cross-domain clearance")
	}
	if _, e = f.l.ProviderClearance(provider, buyer); e == nil {
		t.Fatal("foreign clearance")
	}
	if flags, err := f.l.ProviderClearance(provider, vendor); err != nil || !flags.VendorBlocked || flags.ArtisanBlocked {
		t.Fatal("protected rent missing from closure", flags, err)
	}
	b, e := f.l.RentalBacking(provider, q.ID)
	if e != nil || !b.Protected || b.Deposit != 4000 || b.Rent != 6000 || b.Buyer != buyer || b.Intent == nil || *b.Intent != i.ID || b.Allocation == nil || *b.Allocation != a.ID {
		t.Fatal("funded readback", b, e)
	}
	outcome, err := f.l.ProviderOutcome(ctx(platform.ArtisanService, "", ids.Nil), rental)
	if err != nil || len(outcome.Lines) != 1 || outcome.Lines[0].Allocated != 6000 || outcome.Lines[0].ID != a.Lines[0].ID || outcome.Allocation != a.ID {
		t.Fatal("deposit leaked into earnings", outcome, err)
	}
	pack := remedyPack(policy.ID)
	pack.EvidenceServices = []string{string(platform.MarketplaceService)}
	if e = f.l.PutRemedyPolicy(admin(), pack); e != nil {
		t.Fatal(e)
	}
	ev := ids.New()
	if e = f.l.PutRemedyEvidence(marketplace, lifecycle.RemedyEvidence{ID: ev, BusinessRef: q.BusinessRef, Reference: "rental-return", Version: "v1", ActorRef: "inspector", HashRef: "sha256:test", ObservedAt: time.Now().Add(-time.Minute), ExpiresAt: time.Now().Add(time.Hour)}); e != nil {
		t.Fatal(e)
	}
	line := a.Lines[1].ID
	review := lifecycle.RentalReturnReview{Return: ids.New(), Rental: rental, Quote: q.ID, Terms: q.QuoteVersion, Digest: strings.Repeat("a", 64), Amount: 3000}
	if _, e = f.l.ReviewRentalReturn(marketplace, review); e == nil {
		t.Fatal("buyer self authorization")
	}
	review.Amount = 4001
	if _, e = f.l.ReviewRentalReturn(provider, review); e == nil {
		t.Fatal("deposit exceeded")
	}
	review.Amount = 3000
	if r, err := f.l.ReviewRentalReturn(provider, review); err != nil || r.RentalReturnReview != review || r.Decision != "" {
		t.Fatal(r, err)
	}
	authority := "rental-deposit:" + review.Return.String() + ":" + review.Digest
	claim := lifecycle.CaseRequest{ID: ids.New(), LineID: line, Kind: "REFUND_REVIEW", AmountMinor: 3000, ClaimantRef: "renter", RespondentRef: "vendor", AuthorityRef: authority, ReasonRef: "return-inspected", EvidenceIDs: []ids.ID{ev}}
	if _, e = f.l.OpenCase(admin(), claim, "not-approved"); e == nil {
		t.Fatal("pending deposit")
	}
	d := lifecycle.GoodsReturnDecision{Return: review.Return, Case: ids.New(), Reviewer: ids.New(), Supervisor: ids.New(), Digest: review.Digest, Decision: "APPROVED", Amount: 3000}
	if _, e = f.l.DecideRentalReturn(provider, d); e == nil {
		t.Fatal("provider self approval")
	}
	d.Supervisor = d.Reviewer
	if _, e = f.l.DecideRentalReturn(admin(), d); e == nil {
		t.Fatal("maker checker bypass")
	}
	d.Supervisor = ids.New()
	d.Amount++
	if _, e = f.l.DecideRentalReturn(admin(), d); e == nil {
		t.Fatal("changed amount")
	}
	d.Amount--
	if r, err := f.l.DecideRentalReturn(admin(), d); err != nil || r.Decision != "APPROVED" || r.Case == nil || *r.Case != d.Case {
		t.Fatal("approved", r, err)
	}
	d.Decision = "DECLINED"
	if _, e = f.l.DecideRentalReturn(admin(), d); e == nil {
		t.Fatal("mutable decision")
	}
	bad := claim
	bad.AuthorityRef = "manual"
	if _, e = f.l.OpenCase(admin(), bad, "bypass"); e == nil {
		t.Fatal("arbitrary authority")
	}
	bad = claim
	bad.LineID = a.Lines[0].ID
	if _, e = f.l.OpenCase(admin(), bad, "rent"); e == nil {
		t.Fatal("wrong line")
	}
	c, e := f.l.OpenCase(admin(), claim, "rental-deposit")
	if e != nil {
		t.Fatal(e)
	}
	f.decide(t, c, ev)
	refund, e := f.l.RequestRefund(admin(), lifecycle.RefundRequest{LineID: line, CaseID: c.ID, AmountMinor: 3000, Strategy: "ORIGINAL_INSTRUMENT", AuthorityRef: authority, EvidenceIDs: []ids.ID{ev}, Approvers: []string{"a", "b"}}, "rental-refund")
	if e != nil {
		t.Fatal(e)
	}
	if b, e = f.l.RentalBacking(provider, q.ID); e != nil || b.Protected || b.Refund != 0 {
		t.Fatal("pending refund", b, e)
	}
	if _, e = f.l.SubmitRefund(admin(), refund.ID); e != nil {
		t.Fatal(e)
	}
	f.p.mu.Lock()
	observed := f.p.refunds[refund.AttemptReference]
	observed.State = "CONFIRMED_REFUNDED"
	f.p.refunds[refund.AttemptReference] = observed
	f.p.mu.Unlock()
	if _, e = f.l.ResolveRefund(system(), refund.ID); e != nil {
		t.Fatal(e)
	}
	if b, e = f.l.RentalBacking(provider, q.ID); e != nil || b.Protected || b.Refund != 3000 || b.Rent != 6000 {
		t.Fatal("partial refund", b, e)
	}
	report, e := f.l.PolicyRevenue(admin(), policy.ID)
	if e != nil || len(report.Items) != 1 {
		t.Fatal("rental report", report, e)
	}
	item := report.Items[0]
	if item.Gross != 10000 || item.GMV != 6000 || item.Deposits != 4000 || item.Commission != 0 || item.Refunded != 3000 || item.Posted != 0 || item.Review != 1 {
		t.Fatal("deposit counted as revenue", item)
	}
}
