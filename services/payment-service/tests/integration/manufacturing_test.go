package integration

import (
	"context"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/lifecycle"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func TestManufacturingAdvanceRefund(t *testing.T)  { exerciseProviderPayment(t, false, false, false) }
func TestManufacturingBalanceRefund(t *testing.T)  { exerciseProviderPayment(t, false, true, false) }
func TestManufacturingCompanyPayout(t *testing.T)  { exerciseProviderPayment(t, false, true, true) }
func TestServiceBookingRefund(t *testing.T)        { exerciseProviderPayment(t, true, false, false) }
func TestServiceBookingCompanyPayout(t *testing.T) { exerciseProviderPayment(t, true, false, true) }
func TestElectronicPOSRefund(t *testing.T)         { exerciseProviderPayment(t, false, false, false, true) }
func TestElectronicPOSCompanyPayout(t *testing.T) {
	exerciseProviderPayment(t, false, false, true, true)
}
func exerciseProviderPayment(t *testing.T, booking, balance, company bool, register ...bool) {
	exerciseProviderFinancials(t, booking, balance, company, len(register) > 0 && register[0], false)
}
func TestManufacturingDeliveredRefund(t *testing.T) {
	exerciseProviderFinancials(t, false, false, false, false, true)
}
func TestRecurringVisitRefund(t *testing.T) {
	exerciseBookingFinancials(t, true, false, false, false, false, "SERVICE_PERIOD")
}
func TestTradeMilestonePayout(t *testing.T) {
	exerciseBookingFinancials(t, true, false, true, false, false, "TRADE_MILESTONE")
}
func TestStaffedShiftPayout(t *testing.T) {
	exerciseBookingFinancials(t, true, false, true, false, false, "STAFFED_SHIFT")
}
func exerciseProviderFinancials(t *testing.T, booking, balance, company, pos, delivered bool) {
	exerciseBookingFinancials(t, booking, balance, company, pos, delivered, "")
}
func exerciseBookingFinancials(t *testing.T, booking, balance, company, pos, delivered bool, model string) {
	f := newLife(t, "RESIDENTIAL_INITIAL", 10000)
	f.fund(t)
	policy := makePolicy("VENDOR_MANUFACTURING")
	policy.ContractType = "MADE_TO_ORDER"
	policy.Product = "MANUFACTURING"
	component := "MANUFACTURING"
	if booking {
		policy = makePolicy("ARTISAN_SERVICE")
		policy.ContractType = "VISIT"
		policy.Product = "SERVICE"
		component = "LABOUR"
		if model == "SERVICE_PERIOD" {
			policy = makePolicy("ARTISAN_RECURRING")
			policy.Product = "SERVICE"
			policy.ContractType = model
		} else if model == "TRADE_MILESTONE" {
			policy = makePolicy("ARTISAN_TRADE")
			policy.Product = "SERVICE"
			policy.ContractType = model
			component = "MILESTONE"
		} else if model == "STAFFED_SHIFT" {
			policy = makePolicy("ARTISAN_MANPOWER")
			policy.Product = "SERVICE"
			policy.ContractType = model
			component = "MANPOWER"
		}
	}
	if pos {
		policy = makePolicy("COMMERCE_POS")
		policy.ContractType = "RETAIL"
		policy.Product = "POS"
		component = "GOODS"
	}
	policy.Conditions = []string{"ACCEPTANCE"}
	policy.Schedules = []string{"ONE_TIME"}
	policy.ComponentTaxes = []lifecycle.ComponentFee{fixtureTax(component, 0)}
	policy.EvidenceServices = []string{string(platform.MarketplaceService)}
	if _, err := f.l.PutPolicy(admin(), policy); err != nil {
		t.Fatal(err)
	}
	manufacturing, buyer, vendor := ids.New(), ids.New(), ids.New()
	marketplace := ctx(platform.MarketplaceService, platform.DomainMarketplace, buyer)
	provider := ctx(platform.ArtisanService, platform.DomainArtisan, vendor)
	role, kind := "VENDOR", "PERSON"
	if company {
		role, kind = "VENDOR_COMPANY", "ORGANIZATION"
		provider = serviceauth.WithPrincipal(provider, serviceauth.Principal{Service: platform.ArtisanService, Delegation: serviceauth.Delegation{ActorDomain: platform.DomainArtisan, ActorID: ids.New(), OrganizationID: vendor}})
	}
	if booking {
		role = "ARTISAN"
		if company {
			role = "SERVICE_COMPANY"
		}
	}
	payer, e := f.s.EnsureWallet(marketplace, core.Provision{Domain: "marketplace", AccountID: buyer, Role: "CUSTOMER", PartyKind: "PERSON", LegalEntity: f.w.LegalEntity, Currency: "NGN", RegistrationRef: "manufacturing-payer"})
	if e != nil {
		t.Fatal(e)
	}
	recipient, e := f.s.EnsureWallet(provider, core.Provision{Domain: "artisan", AccountID: vendor, Role: role, PartyKind: kind, LegalEntity: f.w.LegalEntity, Currency: "NGN", RegistrationRef: "manufacturing-vendor"})
	if e != nil {
		t.Fatal(e)
	}
	for _, id := range []ids.ID{payer.IdentityID, recipient.IdentityID} {
		if e = f.s.Verification(verifier(), id, id.String(), "VERIFIED", time.Now().Add(48*time.Hour)); e != nil {
			t.Fatal(e)
		}
	}
	order, ref := manufacturing, "advance"
	if balance {
		order, ref = ids.New(), "balance"
	}
	auth := f.authority
	auth.ID = manufacturing
	auth.Domain = "artisan"
	auth.Role = role
	auth.BusinessRef = "manufacturing:" + order.String()
	if booking {
		order, ref = ids.New(), component
		auth.BusinessRef = "booking:" + order.String()
	}
	if pos {
		auth.BusinessRef = "pos:" + order.String()
		ref = "GOODS"
	}
	auth.MandateRef = "accepted-terms"
	auth.OwnershipBPS = 0
	auth.WalletID = &recipient.WalletID
	auth.LegalPartyRef = "artisan:" + vendor.String()
	auth.Components = []string{component}
	auth.MaxMinor = 10000
	if _, e = f.l.PutAuthority(provider, auth); e != nil {
		t.Fatal(e)
	}
	expires := time.Now().Add(15 * time.Minute)
	q := f.quote
	q.ID = manufacturing
	q.AgreementRef = order.String()
	q.Domain = "marketplace"
	q.PolicyID = policy.ID
	q.Schedule = "ONE_TIME"
	q.PayerType = "CUSTOMER"
	q.BusinessRef = auth.BusinessRef
	q.PayerWalletID = payer.WalletID
	q.LegalPartyRef = "marketplace:" + buyer.String()
	q.ExpiresAt = &expires
	q.Components = []lifecycle.Component{{Ref: ref, Kind: component, AmountMinor: 10000, PayerRef: q.LegalPartyRef, Recurrence: "ONE_TIME", Beneficiary: &manufacturing}}
	f.user = marketplace
	i := collectQuote(t, f, q, policy, "manufacturing-payment")
	in := lifecycle.AllocationInput{IntentID: i.ID, Version: 1, Lines: []lifecycle.LineInput{{AuthorityID: manufacturing, ComponentRef: ref, Kind: "BENEFICIARY", AmountMinor: 10000, Currency: "NGN"}}}
	a, e := f.l.Allocate(marketplace, in)
	if e != nil {
		t.Fatal(e)
	}
	worker := ctx(platform.ArtisanService, "", ids.Nil)
	for _, outsider := range []context.Context{marketplace, provider, system()} {
		if _, err := f.l.ProviderOutcome(outsider, auth.ID); err == nil {
			t.Fatal("outcome read outside worker scope")
		}
	}
	if _, err := f.l.ProviderOutcome(worker, ids.New()); err == nil {
		t.Fatal("missing authority accepted")
	}
	checkOutcome := func(funded bool, paid, refunded int64) {
		t.Helper()
		got, err := f.l.ProviderOutcome(worker, auth.ID)
		if err != nil || got.Authority != auth.ID || got.Wallet != recipient.WalletID || got.Role != role || got.Currency != "NGN" || got.Quote != q.ID || got.Intent != i.ID || got.Allocation != a.ID || got.Funded != funded || got.Reversed || len(got.Lines) != 1 || got.Lines[0].ID != a.Lines[0].ID || got.Lines[0].Paid != paid || got.Lines[0].Refunded != refunded {
			t.Fatalf("allocation outcome %+v %v", got, err)
		}
	}
	checkOutcome(false, 0, 0)
	wallet, e := f.l.ProviderWallet(provider, auth.ID)
	if e != nil || wallet.Account != vendor || wallet.ID != recipient.WalletID || len(wallet.Lines) != 1 || wallet.Lines[0].Amount != 10000 {
		t.Fatalf("authority wallet %v %v", wallet, e)
	}
	if _, e = f.l.ProviderWallet(ctx(platform.ArtisanService, platform.DomainArtisan, ids.New()), auth.ID); e == nil {
		t.Fatal("other seller saw wallet")
	}
	if _, e = f.l.ProviderWithdraw(provider, auth.ID, lifecycle.Withdrawal{WalletID: recipient.WalletID, LineID: ids.New()}); e == nil {
		t.Fatal("unrelated line accepted")
	}
	if len(a.Lines) != 1 || a.Lines[0].AmountMinor != 10000 {
		t.Fatal("wrong advance allocation", a)
	}
	readBacking := func(c context.Context, id ids.ID) (lifecycle.ManufacturingBacking, error) {
		if pos {
			if _, err := f.l.BookingBacking(c, id); err == nil {
				t.Fatal("POS transaction matched a visit")
			}
			b, e := f.l.POSBacking(c, id)
			if e == nil && (len(b.Lines) != 1 || b.Lines[0].Amount != 10000 || b.Policy != policy.Version) {
				t.Fatal("incorrect electronic allocation", b)
			}
			return lifecycle.ManufacturingBacking{Order: b.Quote, Buyer: b.Buyer, Amount: b.Amount, Deposit: b.Goods, Protected: b.Protected, Refunded: b.Refunded}, e
		}
		if !booking {
			return f.l.ManufacturingBacking(c, id)
		}
		b, e := f.l.BookingBacking(c, id)
		if e == nil && (b.Model != model || len(b.Lines) != 1 || b.Lines[0].Amount != 10000 || b.Policy != policy.Version) {
			t.Fatal("incorrect booking allocation", b)
		}
		return lifecycle.ManufacturingBacking{Order: b.Booking, Buyer: b.Buyer, Amount: b.Amount, Deposit: b.Labour, Protected: b.Protected, Refunded: b.Refunded}, e
	}
	if _, e = readBacking(marketplace, q.ID); e != nil {
		t.Fatal(e)
	}
	if _, e = readBacking(ctx(platform.MarketplaceService, platform.DomainMarketplace, ids.New()), q.ID); e == nil {
		t.Fatal("other customer read the advance")
	}
	if b, e := readBacking(provider, q.ID); e != nil || b.Protected || b.Funded {
		t.Fatal("unfunded manufacturing", b, e)
	}
	f.p.charge, _ = f.fake.VerifyCharge(system(), i.Reference)
	if e = f.l.ConfirmFunding(admin(), lifecycle.FundingInput{IntentID: i.ID, SettlementRef: "42", CashEvidenceRef: "manufacturing-cash", Approvers: []string{"a", "b"}}); e != nil {
		t.Fatal(e)
	}
	b, e := readBacking(provider, q.ID)
	if e != nil || !b.Protected || b.Order != order || b.Deposit != 10000 || b.Amount != 10000 || b.Buyer != buyer {
		t.Fatal("funded readback", b, e)
	}
	if !pos && !booking && (!b.Funded || b.Reversed || b.Fee == nil || *b.Fee != 0) {
		t.Fatal("missing funding or zero-fee evidence", b)
	}
	if company {
		if _, e = f.s.OwnWallet(provider, recipient.WalletID); e == nil {
			t.Fatal("organization widened generic wallet access")
		}
		line, ev := a.Lines[0].ID, ids.New()
		if e = f.l.SubmitEvidence(marketplace, lifecycle.Evidence{ID: ev, LineID: line, Condition: "ACCEPTANCE", Reference: "buyer-accepted", Version: "v1", PolicyVersion: policy.Version, ExpiresAt: time.Now().Add(time.Hour)}); e != nil {
			t.Fatal(e)
		}
		if _, e = f.l.Release(marketplace, lifecycle.Release{LineID: line, AmountMinor: 10000, PolicyVersion: policy.Version, EvidenceIDs: []ids.ID{ev}}, "accepted"); e != nil {
			t.Fatal(e)
		}

		bank, e := f.s.RecordPayoutReference(verifier(), core.PayoutReferenceInput{WalletID: recipient.WalletID, BeneficiaryRef: "company-destination", VerificationRef: recipient.IdentityID.String(), Jurisdiction: "NG", ExpiresAt: time.Now().Add(time.Hour)})
		if e != nil {
			t.Fatal(e)
		}
		if e = f.l.BindDestination(verifier(), lifecycle.Destination{ID: ids.New(), PayoutAccountID: bank.ID, ProviderID: f.cfg.ID, RecipientRef: "RCP_fixture", EvidenceRef: "company-bank-owner", ExpiresAt: time.Now().Add(45 * time.Minute)}); e != nil {
			t.Fatal(e)
		}
		ap := lifecycle.WithdrawalApproval{ID: ids.New(), LineID: line, WalletID: recipient.WalletID, PayoutAccountID: bank.ID, AmountMinor: 10000, StepUpRef: "step-up", RiskRef: "risk", Approvers: []string{"finance-a", "finance-b"}, ExpiresAt: time.Now().Add(30 * time.Minute)}
		if e = f.l.ApproveWithdrawal(admin(), ap); e == nil {
			t.Fatal("missing approval chain")
		}
		ap.ApprovalChainRef = "approved-company-chain"
		ap.BranchProjectRef = q.BusinessRef
		if e = f.l.ApproveWithdrawal(admin(), ap); e != nil {
			t.Fatal(e)
		}
		in := lifecycle.Withdrawal{ApprovalID: ap.ID, LineID: line, WalletID: recipient.WalletID, PayoutAccountID: bank.ID, AmountMinor: 10000}
		var payout lifecycle.ProviderPayout
		for range 3 {
			if payout, e = f.l.ProviderWithdraw(provider, auth.ID, in); e != nil {
				t.Fatal(e)
			}
		}
		if f.p.submissions.Load() != 1 {
			t.Fatalf("transfers %d", f.p.submissions.Load())
		}
		f.p.mu.Lock()
		f.p.transfer.State = "CONFIRMED_PAID"
		f.p.mu.Unlock()
		if _, e = f.l.ResolvePayout(system(), payout.ID); e != nil {
			t.Fatal(e)
		}
		checkOutcome(true, 10000, 0)
		w, e := f.l.ProviderWallet(provider, auth.ID)
		if e != nil || len(w.Payouts) != 1 || w.Payouts[0].State != "CONFIRMED_PAID" || w.Lines[0].Paid != 10000 {
			t.Fatalf("payout readback %v %v", w, e)
		}
		if policy.ContractType == "TRADE_MILESTONE" {
			exerciseTradeRecovery(t, f, provider, marketplace, vendor, recipient.WalletID, q, i)
		}
		if policy.ContractType == "STAFFED_SHIFT" {
			exerciseCrewCollection(t, f, provider, q.ID, i.ID)
		}
		if e = f.s.Verification(verifier(), recipient.IdentityID, recipient.IdentityID.String(), "REVOKED", time.Now().Add(time.Hour)); e != nil {
			t.Fatal(e)
		}
		if _, e = f.l.ProviderWallet(provider, auth.ID); e == nil {
			t.Fatal("revoked verification still accepted")
		}
		return
	}
	pack := remedyPack(policy.ID)
	pack.EvidenceServices = []string{string(platform.MarketplaceService)}
	if e = f.l.PutRemedyPolicy(admin(), pack); e != nil {
		t.Fatal(e)
	}
	ev := ids.New()
	if e = f.l.PutRemedyEvidence(marketplace, lifecycle.RemedyEvidence{ID: ev, BusinessRef: q.BusinessRef, Reference: "manufacturing-return", Version: "v1", ActorRef: "inspector", HashRef: "sha256:test", ObservedAt: time.Now().Add(-time.Minute), ExpiresAt: time.Now().Add(time.Hour)}); e != nil {
		t.Fatal(e)
	}
	if delivered {
		exerciseDeliveredRefund(t, f, provider, q, a, policy, auth, ev)
		return
	}
	line := a.Lines[0].ID
	checkAmounts := func(held, disputed, refunded int64) {
		t.Helper()
		current, err := f.l.ProviderWallet(provider, auth.ID)
		if err != nil || len(current.Lines) != 1 || current.Lines[0].ID != line || current.Lines[0].Withheld != held || current.Lines[0].DisputedMinor != disputed || current.Lines[0].Refunded != refunded {
			t.Fatalf("wallet amounts %+v %v", current, err)
		}
		snapshot, err := f.l.ProviderOutcome(worker, auth.ID)
		if err != nil || len(snapshot.Lines) != 1 || snapshot.Lines[0].ID != line || snapshot.Lines[0].Withheld != held || snapshot.Lines[0].DisputedMinor != disputed || snapshot.Lines[0].Disputed != (disputed > 0) || snapshot.Lines[0].Refunded != refunded {
			t.Fatalf("worker amounts %+v %v", snapshot, err)
		}
	}
	checkAmounts(0, 0, 0)
	if booking && model == "" {
		for _, state := range []string{"HELD", "DISPUTED", "PROTECTED"} {
			hold := lifecycle.Hold{State: state, EvidenceRef: "review-service", Approvers: []string{"first", "second"}}
			if err := f.l.Hold(marketplace, line, hold, "line-"+state); err != nil {
				t.Fatal(err)
			}
			switch state {
			case "HELD":
				checkAmounts(10000, 0, 0)
			case "DISPUTED":
				checkAmounts(10000, 10000, 0)
			default:
				checkAmounts(0, 0, 0)
			}
		}
		partial := f.openCase(t, line, 3675, ev, "partial-booking")
		checkAmounts(3675, 3675, 0)
		review := lifecycle.CaseFact{ID: ids.New(), CaseID: partial.ID, Kind: "REVIEW", ActorRef: "reviewer", AuthorityRef: "review-authority", ReasonRef: "review", EvidenceIDs: []ids.ID{ev}}
		if err := f.l.AppendCaseFact(admin(), review, "partial-review"); err != nil {
			t.Fatal(err)
		}
		resolution := lifecycle.CaseDecision{CaseFact: lifecycle.CaseFact{ID: ids.New(), CaseID: partial.ID, Kind: "DECISION", ActorRef: "decision-maker", AuthorityRef: "decision-authority", ReasonRef: "restore", EvidenceIDs: []ids.ID{ev}}, Outcome: "RELEASE_TO_BENEFICIARY", ReviewerRef: "reviewer", ExecutorRef: "executor", Approvers: []string{"approver-a", "approver-b"}}
		if err := f.l.DecideCase(admin(), resolution, "partial-restore"); err != nil {
			t.Fatal(err)
		}
		checkAmounts(0, 0, 0)
	}
	c := f.openCase(t, line, 10000, ev, "manufacturing-deposit")
	checkAmounts(10000, 10000, 0)
	f.decide(t, c, ev)
	checkAmounts(0, 0, 0)
	refund, e := f.l.RequestRefund(admin(), lifecycle.RefundRequest{LineID: line, CaseID: c.ID, AmountMinor: 10000, Strategy: "ORIGINAL_INSTRUMENT", AuthorityRef: "reviewed-manufacturing", EvidenceIDs: []ids.ID{ev}, Approvers: []string{"a", "b"}}, "manufacturing-refund")
	if e != nil {
		t.Fatal(e)
	}
	if b, e = readBacking(provider, q.ID); e != nil || b.Protected || b.Refunded != 0 {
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
	if b, e = readBacking(provider, q.ID); e != nil || b.Protected || b.Refunded != 10000 {
		t.Fatal("confirmed refund", b, e)
	}
	checkOutcome(true, 0, 10000)
	checkAmounts(0, 0, 10000)
}
