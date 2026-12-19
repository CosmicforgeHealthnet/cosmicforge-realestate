package integration

import (
	"context"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/finance"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/lifecycle"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/providers"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/money"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	"strings"
	"testing"
	"time"
)

func TestInstallationRefund(t *testing.T) {
	exerciseCheckoutAllocation(t, true, false, false, false, true)
}
func TestMarketplacePackageAllocation(t *testing.T) { exercisePackageAllocation(t, false) }
func TestPartnerPackageAllocation(t *testing.T)     { exercisePackageAllocation(t, true) }

func TestMaintenanceCollection(t *testing.T) {
	exerciseCheckoutAllocation(t, false, false, false, true)
}
func TestWholesaleCollection(t *testing.T) { exerciseCheckoutAllocation(t, false, true, false) }
func exercisePackageAllocation(t *testing.T, partner bool) {
	exerciseCheckoutAllocation(t, partner, false, false)
}
func exerciseCheckoutAllocation(t *testing.T, partner, wholesale, freight bool, purposes ...bool) {
	maintenance := len(purposes) == 1 && purposes[0]
	f := newLife(t, "RESIDENTIAL_INITIAL", 10000)
	// One other verified transaction still awaits settlement in this pool.
	pending, unsettled := f.intent, f.p.charge
	p := makePolicy("MIXED_GOODS_SERVICES")
	p.ContractType, p.Product = "SUPPLY_AND_INSTALL", "PACKAGE"
	if maintenance {
		p.ContractType = "SUPPLY_AND_MAINTAIN"
	}
	p.Schedules = []string{"ONE_TIME"}
	p.Conditions = []string{"ACCEPTANCE"}
	p.EvidenceServices = []string{string(platform.MarketplaceService)}
	p.ComponentTaxes = []lifecycle.ComponentFee{fixtureTax("GOODS", 100), fixtureTax("LABOUR", 200)}
	p.ComponentFees = []lifecycle.ComponentFee{{Component: "GOODS", Bearer: "BENEFICIARY", Base: "COMPONENT_GROSS", ContractRef: "test", Rate: money.Rate{BPS: 500, Rounding: "DOWN"}}, {Component: "LABOUR", Bearer: "BENEFICIARY", Base: "COMPONENT_GROSS", ContractRef: "test", Rate: money.Rate{BPS: 100, Rounding: "DOWN"}}}
	if wholesale {
		p.Key, p.ContractType, p.Product = "VENDOR_WHOLESALE", "WHOLESALE", "GOODS"
		p.ComponentTaxes = p.ComponentTaxes[:1]
		p.ComponentFees = p.ComponentFees[:1]
	}
	const goodsCategory = "vendor/electrical-energy-lighting-security/solar-renewable-energy"
	const labourCategory = "artisan/electrical-energy-mechanical-services/solar-backup-power"
	if maintenance {
		p.ComponentFees[0].Rate.BPS = 100
		p.ComponentFees[0].Categories = []domainkit.CategoryRate{{Key: goodsCategory, Rate: money.Rate{BPS: 800, CapMinor: 300, Rounding: "UP"}}}
		p.ComponentTaxes[1].Rate.BPS = 50
		p.ComponentTaxes[1].Categories = []domainkit.CategoryRate{{Key: goodsCategory, Rate: money.Rate{BPS: 200, Rounding: "HALF_UP"}}}
		if _, e := f.l.PutPolicy(admin(), p); e == nil {
			t.Fatal("vendor category on labour")
		}
		p.ComponentTaxes[1].Categories[0].Key = labourCategory
	}
	if _, e := f.l.PutPolicy(admin(), p); e != nil {
		t.Fatal(e)
	}
	workspace, buyer, checkout := ids.New(), ids.New(), ids.New()
	provider := serviceauth.WithPrincipal(t.Context(), serviceauth.Principal{Service: platform.ArtisanService, Delegation: serviceauth.Delegation{ActorID: ids.New(), ActorDomain: "artisan", OrganizationID: workspace}})
	installer, installerScope := workspace, provider
	if partner {
		installer = ids.New()
		installerScope = serviceauth.WithPrincipal(t.Context(), serviceauth.Principal{Service: platform.ArtisanService, Delegation: serviceauth.Delegation{ActorID: ids.New(), ActorDomain: "artisan", OrganizationID: installer}})
	}
	f.user = ctx(platform.MarketplaceService, platform.DomainMarketplace, buyer)
	payer, e := f.s.EnsureWallet(f.user, core.Provision{Domain: "marketplace", AccountID: buyer, Role: "CUSTOMER", PartyKind: "PERSON", LegalEntity: f.w.LegalEntity, Currency: "NGN", RegistrationRef: "buyer"})
	if e != nil {
		t.Fatal(e)
	}
	q := f.quote
	q.ID, q.PolicyID, q.PayerWalletID = ids.New(), p.ID, payer.WalletID
	q.BusinessRef, q.Domain, q.LegalPartyRef = "commerce:"+checkout.String(), "marketplace", "marketplace:"+buyer.String()
	q.PayerType, q.Schedule, q.AmountMinor = "CUSTOMER", "ONE_TIME", 10140
	until := time.Now().Add(10 * time.Minute)
	q.ExpiresAt = &until
	order, booking, sku := ids.New(), ids.New(), ids.New()
	work := "labour-" + booking.String()
	q.Components = []lifecycle.Component{
		{Ref: sku.String(), Kind: "GOODS", Beneficiary: &order, AmountMinor: 6000, FeeMinor: 300, PayerRef: q.LegalPartyRef, Recurrence: "ONE_TIME"},
		{Ref: "tax-" + sku.String(), TaxBaseRef: sku.String(), Kind: "TAX", AmountMinor: 60, PayerRef: q.LegalPartyRef, Recurrence: "TAX"},
		{Ref: work, Kind: "LABOUR", Beneficiary: &booking, AmountMinor: 4000, FeeMinor: 40, PayerRef: q.LegalPartyRef, Recurrence: "ONE_TIME"},
		{Ref: "tax-" + work, TaxBaseRef: work, Kind: "TAX", AmountMinor: 80, PayerRef: q.LegalPartyRef, Recurrence: "TAX"},
	}
	if wholesale {
		q.Components = q.Components[:2]
		q.AmountMinor = 6060
	}
	in := lifecycle.AllocationInput{Version: 1}
	for _, line := range q.Components {
		if line.Kind == "TAX" {
			continue
		}
		authorityOwner, authorityScope := workspace, provider
		role := "VENDOR_COMPANY"
		if line.Kind == "LABOUR" {
			role = "SERVICE_COMPANY"
			authorityOwner, authorityScope = installer, installerScope
		}
		wallet, e := f.s.EnsureWallet(authorityScope, core.Provision{Domain: "artisan", AccountID: authorityOwner, Role: role, PartyKind: "ORGANIZATION", LegalEntity: f.w.LegalEntity, Currency: "NGN", RegistrationRef: "verified-workspace"})
		if e != nil {
			t.Fatal(e)
		}
		if line.Kind == "GOODS" {
			for _, id := range []ids.ID{payer.IdentityID, wallet.IdentityID} {
				if e = f.s.Verification(verifier(), id, id.String(), "VERIFIED", time.Now().Add(time.Hour)); e != nil {
					t.Fatal(e)
				}
			}
		}
		if partner && line.Kind == "LABOUR" {
			if e = f.s.Verification(verifier(), wallet.IdentityID, wallet.IdentityID.String(), "VERIFIED", time.Now().Add(time.Hour)); e != nil {
				t.Fatal(e)
			}
		}
		a := f.authority
		a.ID, a.Role, a.Domain, a.OwnershipBPS = *line.Beneficiary, role, "artisan", 0
		a.WalletID = &wallet.WalletID
		a.LegalPartyRef = "artisan:" + authorityOwner.String()
		a.BusinessRef, a.MandateRef, a.MaxMinor = q.BusinessRef, "accepted", line.AmountMinor-line.FeeMinor
		a.Components = []string{line.Kind}
		if _, e = f.l.PutAuthority(authorityScope, a); e != nil {
			t.Fatal(e)
		}
		in.Lines = append(in.Lines, lifecycle.LineInput{AuthorityID: a.ID, ComponentRef: line.Ref, Kind: "BENEFICIARY", AmountMinor: a.MaxMinor, Currency: "NGN"})
	}
	if maintenance {
		if _, e = f.l.LockQuote(f.user, q, "missing-category"); e == nil {
			t.Fatal("omitted categories changed fees")
		}
		q.Components[0].Category = goodsCategory
		q.Components[2].Category = "artisan/manpower-property-support/equipment-operators"
		if _, e = f.l.LockQuote(f.user, q, "wrong-trade"); e == nil {
			t.Fatal("unapproved tax override")
		}
		q.Components[2].Category = labourCategory
	}
	if _, e = f.l.LockQuote(f.user, q, "mixed"); e != nil {
		t.Fatal(e)
	}
	if _, e = f.s.CreateIntent(f.user, finance.IntentInput{LockedQuoteID: &q.ID, WalletID: q.PayerWalletID, AmountMinor: q.AmountMinor, Currency: q.Currency, Country: q.Jurisdiction, Category: p.Key, PolicyVersion: p.Version, EvidenceRef: q.QuoteVersion, Email: "payer@example.invalid"}, "unauthorized"); e == nil {
		t.Fatal("uncommitted package charged")
	}
	c := lifecycle.GoodsCommitment{Quote: q.ID, Hold: ids.New(), Checkout: checkout, Digest: q.QuoteVersion, Amount: q.AmountMinor, Recipients: map[string]int64{order.String(): 5700}}
	if _, e = f.l.CommitGoods(provider, c); e == nil {
		t.Fatal("missing installer or wholesale commitment")
	}
	if wholesale {
		c.Wholesale = true
		if _, e = f.l.CommitGoods(provider, c); e != nil {
			t.Fatal(e)
		}
		wrong := c
		wrong.Wholesale = false
		if _, e = f.l.CommitGoods(provider, wrong); e == nil {
			t.Fatal("policy substitution")
		}
		intent := collectLockedQuote(t, f, q, p, "wholesale")
		in.IntentID = intent.ID
		a, e := f.l.Allocate(f.user, in)
		if e != nil || len(a.Lines) != 3 {
			t.Fatal(a, e)
		}
		again, e := f.l.Allocate(f.user, in)
		if e != nil || again.ID != a.ID {
			t.Fatal("duplicate wholesale allocation", e)
		}
		var sum int64
		for _, l := range a.Lines {
			sum += l.AmountMinor
		}
		if sum != 6060 {
			t.Fatal("wholesale fee counted more than once", sum)
		}
		if _, e = f.l.PolicyRevenue(f.user, p.ID); e == nil {
			t.Fatal("buyer read policy-wide revenue")
		}
		if _, e = f.l.PolicyRevenue(provider, p.ID); e == nil {
			t.Fatal("seller read policy-wide revenue")
		}
		checkRevenue := func(settled, posted int64) {
			t.Helper()
			report, e := f.l.PolicyRevenue(admin(), p.ID)
			if e != nil || len(report.Items) != 1 || report.Version != p.Version || report.Key != p.Key || report.Currency != "NGN" {
				t.Fatal("wholesale report", report, e)
			}
			item := report.Items[0]
			if item.Entity != f.w.LegalEntity || item.Allocations != 1 || item.Funded != settled || item.Gross != 6060 || item.Tax != 60 || item.GMV != 6000 || item.Beneficiaries != 5700 || item.Commission != 300 || item.Released != posted || item.Posted != posted || item.Review != 0 || item.Refunded != 0 {
				t.Fatal("wholesale revenue", item)
			}
		}
		checkRevenue(0, 0)
		var line ids.ID
		for _, l := range a.Lines {
			if l.Kind == "PLATFORM" {
				line = l.ID
			}
		}
		proof := lifecycle.Evidence{ID: ids.New(), LineID: line, Condition: "ACCEPTANCE", Reference: "customer-accepted", Version: "signed-approved-wholesale", PolicyVersion: p.Version, ExpiresAt: time.Now().Add(time.Hour)}
		if e = f.l.SubmitEvidence(f.user, proof); e != nil {
			t.Fatal("commission acceptance", e)
		}
		release := lifecycle.Release{LineID: line, AmountMinor: 300, PolicyVersion: p.Version, EvidenceIDs: []ids.ID{proof.ID}}
		if _, e = f.l.Release(f.user, release, "commission"); e == nil {
			t.Fatal("commission released before settlement")
		}
		f.intent = intent
		f.p.charge, e = f.fake.VerifyCharge(system(), intent.Reference)
		if e != nil {
			t.Fatal(e)
		}
		f.fund(t)
		f.intent, f.p.charge = pending, unsettled
		f.fund(t)
		checkRevenue(1, 0)
		journal, e := f.l.Release(f.user, release, "commission")
		if e != nil || journal.IsZero() {
			t.Fatal("commission release", e)
		}
		if again, e := f.l.Release(f.user, release, "commission"); e != nil || journal != again {
			t.Fatal("replayed commission", e)
		}
		checkRevenue(1, 300)
		// A confirmed chargeback reverses the account credits. The original
		// allocation and release remain visible for investigation.
		f.p.mu.Lock()
		f.p.reversal = providers.Reversal{Reference: "wholesale-dispute", EconomicReference: "wholesale-chargeback", ChargeReference: intent.Reference, Currency: "NGN", Mode: "test", MerchantID: 1001, AmountMinor: 6060, Confirmed: true}
		f.p.mu.Unlock()
		req := lifecycle.ReversalRequest{IntentID: intent.ID, ProviderReference: "wholesale-dispute", AuthorityRef: "provider-confirmed-chargeback", Approvers: []string{"a", "b"}}
		for n := 0; n < 2; n++ {
			if _, e = f.l.ReverseCollection(admin(), req); e != nil {
				t.Fatal("reverse wholesale", e)
			}
			report, e := f.l.PolicyRevenue(admin(), p.ID)
			if e != nil || len(report.Items) != 1 {
				t.Fatal("wholesale reversal", report, e)
			}
			item := report.Items[0]
			if item.Allocations != 1 || item.Review != 1 || item.Posted != 0 || item.Commission != 300 || item.Released != 300 || item.Reversed != 6060 || item.Refunded != 0 {
				t.Fatal("whole reversal double counted or retained revenue", item)
			}
		}
		return
	}
	c.Labour = &lifecycle.InstallationCommitment{Booking: booking, Amount: 4000, Fee: 40, Tax: 81}
	if _, e = f.l.CommitGoods(provider, c); e == nil {
		t.Fatal("wrong tax")
	}
	c.Labour.Tax = 80
	if maintenance {
		c.Maintenance = true
		c.Categories = map[string]string{sku.String(): "vendor/garden-outdoor-property-exterior/gardening-tools", work: labourCategory}
		if _, e = f.l.CommitGoods(provider, c); e == nil {
			t.Fatal("substituted category authorization")
		}
		c.Categories[sku.String()] = goodsCategory
	}
	c.Maintenance = !maintenance
	if _, e = f.l.CommitGoods(provider, c); e == nil {
		t.Fatal("wrong service contract")
	}
	c.Maintenance = maintenance
	if _, e = f.l.CommitGoods(provider, c); e != nil {
		t.Fatal(e)
	}
	intent := collectLockedQuote(t, f, q, p, "package")
	in.IntentID = intent.ID
	in.Lines[1].AuthorityID = order
	if _, e = f.l.Allocate(f.user, in); e == nil {
		t.Fatal("seller earned labour")
	}
	in.Lines[1].AuthorityID = booking
	a, e := f.l.Allocate(f.user, in)
	if e != nil || len(a.Lines) != 6 {
		t.Fatalf("allocation %v %v", a, e)
	}
	again, e := f.l.Allocate(f.user, in)
	if e != nil || again.ID != a.ID {
		t.Fatal("replayed allocation", e)
	}
	var sum int64
	for _, l := range a.Lines {
		sum += l.AmountMinor
	}
	if sum != 10140 {
		t.Fatal("double commission", sum)
	}
	for id, amount := range map[ids.ID]int64{booking: 3960, order: 5700} {
		scope := provider
		if id == booking {
			scope = installerScope
			if partner {
				if _, e = f.l.ProviderWallet(provider, id); e == nil {
					t.Fatal("seller read installer wallet")
				}
				if _, e = f.l.ProviderWallet(installerScope, order); e == nil {
					t.Fatal("installer read seller wallet")
				}
			}
		}
		w, e := f.l.ProviderWallet(scope, id)
		if e != nil || len(w.Lines) != 1 || w.Lines[0].Amount != amount || w.Authority != id {
			t.Fatal("role isolation", w, e)
		}
	}
	status, e := f.l.GoodsStatus(provider, q.ID)
	if e != nil || status.Allocation == nil || *status.Allocation != a.ID {
		t.Fatal("readback", status, e)
	}
	var workLine, goodsLine ids.ID
	for _, l := range a.Lines {
		if l.Kind != "BENEFICIARY" {
			continue
		}
		if l.AuthorityID == booking {
			workLine = l.ID
		} else {
			goodsLine = l.ID
		}
		if _, e := f.l.Release(f.user, lifecycle.Release{LineID: l.ID, AmountMinor: l.AmountMinor, PolicyVersion: p.Version}, "early"); e == nil {
			t.Fatal("release before acceptance", l.Kind)
		}
	}
	proof := lifecycle.Evidence{ID: ids.New(), LineID: workLine, Condition: "ACCEPTANCE", Reference: "customer-accepted", Version: "signed-approved-installation", PolicyVersion: p.Version, ExpiresAt: time.Now().Add(time.Hour)}
	if e = f.l.SubmitEvidence(provider, proof); e == nil {
		t.Fatal("installer self-approved")
	}
	if e = f.l.SubmitEvidence(f.user, proof); e != nil {
		t.Fatal(e)
	}
	release := lifecycle.Release{LineID: workLine, AmountMinor: 3960, PolicyVersion: p.Version, EvidenceIDs: []ids.ID{proof.ID}}
	if _, e = f.l.Release(provider, release, "installer"); e == nil {
		t.Fatal("wrong payment source")
	}
	if _, e = f.l.Release(f.user, release, "installer"); e == nil {
		t.Fatal("unsettled installer intent")
	}
	f.intent = intent
	f.p.charge, e = f.fake.VerifyCharge(system(), intent.Reference)
	if e != nil {
		t.Fatal(e)
	}
	f.fund(t)
	if _, e = f.l.Release(f.user, release, "installer"); e == nil {
		t.Fatal("unsettled pool liabilities")
	}
	f.intent, f.p.charge = pending, unsettled
	f.fund(t)
	substitution := release
	substitution.LineID = goodsLine
	if _, e = f.l.Release(f.user, substitution, "installer"); e == nil {
		t.Fatal("installer proof released goods")
	}
	review := lifecycle.GoodsReturnReview{Return: ids.New(), Quote: q.ID, Allocation: a.ID, Order: order, Variant: sku, Booking: booking.String(), Digest: strings.Repeat("c", 64), Amount: 4080}
	if len(purposes) > 1 && purposes[1] {
		for _, change := range []func(*lifecycle.GoodsReturnReview){func(r *lifecycle.GoodsReturnReview) { r.Booking = ids.New().String() }, func(r *lifecycle.GoodsReturnReview) { r.Amount-- }, func(r *lifecycle.GoodsReturnReview) { r.Order = ids.New() }, func(r *lifecycle.GoodsReturnReview) { r.Variant = ids.New() }} {
			bad := review
			change(&bad)
			if _, e := f.l.ReviewGoodsReturn(provider, bad); e == nil {
				t.Fatal("unbound package refund", bad)
			}
		}
		for range 2 {
			out, e := f.l.ReviewGoodsReturn(provider, review)
			if e != nil || out.State != "PENDING_PAYMENT" || out.Refunded != 0 || out.Booking != booking.String() {
				t.Fatal("installation review", out, e)
			}
		}
		if _, e = f.l.Release(f.user, release, "installer"); e == nil {
			t.Fatal("released disputed work")
		}
		duplicate := review
		duplicate.Return = ids.New()
		if _, e = f.l.ReviewGoodsReturn(provider, duplicate); e == nil {
			t.Fatal("duplicate review")
		}
		pack := remedyPack(q.PolicyID)
		pack.EvidenceServices = []string{string(platform.ArtisanService)}
		if e = f.l.PutRemedyPolicy(admin(), pack); e != nil {
			t.Fatal(e)
		}
		ev := ids.New()
		if e = f.l.PutRemedyEvidence(provider, lifecycle.RemedyEvidence{ID: ev, BusinessRef: q.BusinessRef, Reference: "licence expired", Version: "v1", ActorRef: "inspector", HashRef: "sha256:test", ObservedAt: time.Now().Add(-time.Minute), ExpiresAt: time.Now().Add(time.Hour)}); e != nil {
			t.Fatal(e)
		}
		exerciseReturnPayout(t, f, provider, a, review, ev, work, "tax-"+work)
		if out, e := f.l.ReviewGoodsReturn(provider, review); e != nil || out.State != "REFUNDED" || out.Refunded != 4080 {
			t.Fatal("review after refund", out, e)
		}
		proof.ID = ids.New()
		proof.LineID = goodsLine
		proof.Reference = "goods-accepted"
		if e = f.l.SubmitEvidence(f.user, proof); e != nil {
			t.Fatal(e)
		}
		goods := lifecycle.Release{LineID: goodsLine, AmountMinor: 5700, PolicyVersion: p.Version, EvidenceIDs: []ids.ID{proof.ID}}
		if _, e = f.l.Release(f.user, goods, "goods"); e != nil {
			t.Fatal("labour refund affected goods", e)
		}
		return
	}
	journal, e := f.l.Release(f.user, release, "installer")
	if e != nil || journal.IsZero() {
		t.Fatal("installer release", e)
	}
	if _, e = f.l.ReviewGoodsReturn(provider, review); e == nil {
		t.Fatal("treated paid earnings as unstarted")
	}
	againID, e := f.l.Release(f.user, release, "installer")
	if e != nil || journal != againID {
		t.Fatal("replayed release", e)
	}
	read, e := f.l.Allocation(f.user, a.ID)
	if e != nil {
		t.Fatal(e)
	}
	for _, l := range read.Lines {
		if (l.ID == workLine && l.ReleasedMinor != 3960) || (l.ID != workLine && l.ReleasedMinor != 0) {
			t.Fatal("wrong beneficiary release", l)
		}
	}
	if freight {
		exerciseCarrierInvoice(t, f, provider, order, intent.ID)
		return
	}
	exercisePackageGoodsRefund(t, f, provider, q, a, sku, order, workLine)
	report, e := f.l.PolicyRevenue(admin(), p.ID)
	if e != nil || len(report.Items) != 1 {
		t.Fatal("mixed report", report, e)
	}
	item := report.Items[0]
	if item.Gross != 10140 || item.Beneficiaries != 9660 || item.Commission != 340 || item.Tax != 140 || item.Refunded != 6060 || item.Posted != 0 || item.Review != 1 {
		t.Fatal("mixed refund revenue", item)
	}
}

func exercisePackageGoodsRefund(t *testing.T, f *lifeFixture, provider context.Context, q lifecycle.Quote, a lifecycle.Allocation, sku, order, labour ids.ID) {
	t.Helper()
	pack := remedyPack(q.PolicyID)
	pack.EvidenceServices = []string{string(platform.ArtisanService)}
	if e := f.l.PutRemedyPolicy(admin(), pack); e != nil {
		t.Fatal(e)
	}
	ev := ids.New()
	if e := f.l.PutRemedyEvidence(provider, lifecycle.RemedyEvidence{ID: ev, BusinessRef: q.BusinessRef, Reference: "inspection", Version: "v1", ActorRef: "inspector", HashRef: "sha256:test", ObservedAt: time.Now().Add(-time.Minute), ExpiresAt: time.Now().Add(time.Hour)}); e != nil {
		t.Fatal(e)
	}
	review := lifecycle.GoodsReturnReview{Return: ids.New(), Quote: q.ID, Allocation: a.ID, Order: order, Variant: sku, Digest: strings.Repeat("b", 64), Amount: 6061}
	if _, e := f.l.ReviewGoodsReturn(provider, review); e == nil {
		t.Fatal("excess over gross goods and tax")
	}
	review.Amount = 6060
	if _, e := f.l.ReviewGoodsReturn(f.user, review); e == nil {
		t.Fatal("buyer initiated a seller payment review")
	}
	for range 2 {
		if v, e := f.l.ReviewGoodsReturn(provider, review); e != nil || v.State != "PENDING_PAYMENT" || v.Refunded != 0 {
			t.Fatal("review", v, e)
		}
	}
	extra := review
	extra.Return = ids.New()
	if _, e := f.l.ReviewGoodsReturn(provider, extra); e == nil {
		t.Fatal("excess cumulative review")
	}
	exerciseReturnPayout(t, f, provider, a, review, ev, sku.String(), "tax-"+sku.String())
	snapshot, e := f.l.Allocation(f.user, a.ID)
	if e != nil {
		t.Fatal(e)
	}
	for _, item := range snapshot.Lines {
		if item.ID == labour && item.ReleasedMinor != 3960 {
			t.Fatal("goods refund touched installer earnings", item)
		}
	}
}

func exerciseReturnPayout(t *testing.T, f *lifeFixture, provider context.Context, a lifecycle.Allocation, review lifecycle.GoodsReturnReview, ev ids.ID, component, tax string) {
	t.Helper()
	decision := lifecycle.GoodsReturnDecision{Return: review.Return, Case: ids.New(), Reviewer: ids.New(), Supervisor: ids.New(), Digest: review.Digest, Decision: "APPROVED", Amount: review.Amount}
	if _, e := f.l.DecideGoodsReturn(provider, decision); e == nil {
		t.Fatal("seller approved refund")
	}
	if _, e := f.l.DecideGoodsReturn(admin(), decision); e != nil {
		t.Fatal("approval", e)
	}
	auth := "goods-return:" + review.Return.String() + ":" + review.Digest
	check := func(expected string, amount int64) {
		t.Helper()
		if got, e := f.l.GoodsReturnStatus(provider, review.Return); e != nil || got.State != expected || got.Refunded != amount {
			t.Fatal(expected, amount, got, e)
		}
	}
	var total int64
	for _, l := range a.Lines {
		if l.ComponentRef != component && l.ComponentRef != tax {
			continue
		}
		claim := lifecycle.CaseRequest{ID: ids.New(), LineID: l.ID, Kind: "REFUND_REVIEW", AmountMinor: l.AmountMinor, ClaimantRef: "buyer", RespondentRef: "vendor", AuthorityRef: auth, ReasonRef: "return-inspected", EvidenceIDs: []ids.ID{ev}}
		c, e := f.l.OpenCase(admin(), claim, "goods-"+l.ID.String())
		if e != nil {
			t.Fatal("inspection case", e)
		}
		f.decide(t, c, ev)
		in := lifecycle.RefundRequest{LineID: l.ID, CaseID: c.ID, AmountMinor: l.AmountMinor, Strategy: "ORIGINAL_INSTRUMENT", AuthorityRef: auth, EvidenceIDs: []ids.ID{ev}, Approvers: []string{"a", "b"}}
		attempt := func(state string) {
			t.Helper()
			key := l.ID.String() + "-" + state
			r, e := f.l.RequestRefund(admin(), in, key)
			if e != nil {
				t.Fatal("refund request", state, e)
			}
			if replay, e := f.l.RequestRefund(admin(), in, key); e != nil || replay.ID != r.ID {
				t.Fatal("refund replay", e)
			}
			if _, e = f.l.SubmitRefund(admin(), r.ID); e != nil {
				t.Fatal("refund submission", e)
			}
			f.p.mu.Lock()
			result := f.p.refunds[r.AttemptReference]
			result.State = state
			f.p.refunds[r.AttemptReference] = result
			f.p.mu.Unlock()
			if state == "CONFIRMED_FAILED" {
				if x, e := f.l.ResolveRefund(system(), r.ID); e != nil || x.State != "UNKNOWN_OUTCOME" {
					t.Fatal("unconfirmed failure", x.State, e)
				}
				check("PENDING_PAYMENT", 0)
				f.p.mu.Lock()
				result.NoEffectConfirmed = true
				f.p.refunds[r.AttemptReference] = result
				f.p.mu.Unlock()
			}
			if _, e = f.l.ResolveRefund(system(), r.ID); e != nil {
				t.Fatal("refund resolution", e)
			}
		}
		if total == 0 {
			attempt("CONFIRMED_FAILED")
			check("FAILED", 0)
		}
		attempt("CONFIRMED_REFUNDED")
		if _, e = f.l.RequestRefund(admin(), in, ids.New().String()); e == nil {
			t.Fatal("duplicate return debit")
		}
		total += l.AmountMinor
		if total < review.Amount {
			check("PENDING_PAYMENT", total)
		}
	}
	check("REFUNDED", review.Amount)
}
