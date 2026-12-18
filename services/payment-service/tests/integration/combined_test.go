package integration

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/finance"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/lifecycle"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/money"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	"testing"
	"time"
)

func TestMarketplacePackageAllocation(t *testing.T) {
	f := newLife(t, "RESIDENTIAL_INITIAL", 10000)
	f.fund(t)
	p := makePolicy("MIXED_GOODS_SERVICES")
	p.ContractType, p.Product = "SUPPLY_AND_INSTALL", "PACKAGE"
	p.Schedules = []string{"ONE_TIME"}
	p.Conditions = []string{"ACCEPTANCE"}
	p.ComponentTaxes = []lifecycle.ComponentFee{fixtureTax("GOODS", 100), fixtureTax("LABOUR", 200)}
	p.ComponentFees = []lifecycle.ComponentFee{{Component: "GOODS", Bearer: "BENEFICIARY", Base: "COMPONENT_GROSS", ContractRef: "test", Rate: money.Rate{BPS: 500, Rounding: "DOWN"}}, {Component: "LABOUR", Bearer: "BENEFICIARY", Base: "COMPONENT_GROSS", ContractRef: "test", Rate: money.Rate{BPS: 100, Rounding: "DOWN"}}}
	if _, e := f.l.PutPolicy(admin(), p); e != nil {
		t.Fatal(e)
	}
	workspace, buyer, checkout := ids.New(), ids.New(), ids.New()
	provider := serviceauth.WithPrincipal(t.Context(), serviceauth.Principal{Service: platform.ArtisanService, Delegation: serviceauth.Delegation{ActorID: ids.New(), ActorDomain: "artisan", OrganizationID: workspace}})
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
	in := lifecycle.AllocationInput{Version: 1}
	for _, line := range q.Components {
		if line.Kind == "TAX" {
			continue
		}
		role := "VENDOR_COMPANY"
		if line.Kind == "LABOUR" {
			role = "SERVICE_COMPANY"
		}
		wallet, e := f.s.EnsureWallet(provider, core.Provision{Domain: "artisan", AccountID: workspace, Role: role, PartyKind: "ORGANIZATION", LegalEntity: f.w.LegalEntity, Currency: "NGN", RegistrationRef: "verified-workspace"})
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
		a := f.authority
		a.ID, a.Role, a.Domain, a.OwnershipBPS = *line.Beneficiary, role, "artisan", 0
		a.WalletID = &wallet.WalletID
		a.LegalPartyRef = "artisan:" + workspace.String()
		a.BusinessRef, a.MandateRef, a.MaxMinor = q.BusinessRef, "accepted", line.AmountMinor-line.FeeMinor
		a.Components = []string{line.Kind}
		if _, e = f.l.PutAuthority(provider, a); e != nil {
			t.Fatal(e)
		}
		in.Lines = append(in.Lines, lifecycle.LineInput{AuthorityID: a.ID, ComponentRef: line.Ref, Kind: "BENEFICIARY", AmountMinor: a.MaxMinor, Currency: "NGN"})
	}
	if _, e = f.l.LockQuote(f.user, q, "mixed"); e != nil {
		t.Fatal(e)
	}
	if _, e = f.s.CreateIntent(f.user, finance.IntentInput{LockedQuoteID: &q.ID, WalletID: q.PayerWalletID, AmountMinor: q.AmountMinor, Currency: q.Currency, Country: q.Jurisdiction, Category: p.Key, PolicyVersion: p.Version, EvidenceRef: q.QuoteVersion, Email: "payer@example.invalid"}, "unauthorized"); e == nil {
		t.Fatal("uncommitted package charged")
	}
	c := lifecycle.GoodsCommitment{Quote: q.ID, Hold: ids.New(), Checkout: checkout, Digest: q.QuoteVersion, Amount: q.AmountMinor, Recipients: map[string]int64{order.String(): 5700}}
	if _, e = f.l.CommitGoods(provider, c); e == nil {
		t.Fatal("missing installer")
	}
	c.Labour = &lifecycle.InstallationCommitment{Booking: booking, Amount: 4000, Fee: 40, Tax: 81}
	if _, e = f.l.CommitGoods(provider, c); e == nil {
		t.Fatal("wrong tax")
	}
	c.Labour.Tax = 80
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
		w, e := f.l.ProviderWallet(provider, id)
		if e != nil || len(w.Lines) != 1 || w.Lines[0].Amount != amount || w.Authority != id {
			t.Fatal("role isolation", w, e)
		}
	}
	status, e := f.l.GoodsStatus(provider, q.ID)
	if e != nil || status.Allocation == nil || *status.Allocation != a.ID {
		t.Fatal("readback", status, e)
	}
}
