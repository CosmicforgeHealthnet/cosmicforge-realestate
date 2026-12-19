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

func TestBusinessSupplyInvoice(t *testing.T) { exerciseBusinessSupplyInvoice(t, false) }
func TestBusinessRentalInvoice(t *testing.T) { exerciseBusinessSupplyInvoice(t, true) }

func exerciseBusinessSupplyInvoice(t *testing.T, rental bool) {
	t.Helper()
	f := newLife(t, "RESIDENTIAL_INITIAL", 10000)
	f.fund(t)
	p := makePolicy("VENDOR_GOODS")
	p.Product, p.ContractType = "GOODS", "READY_STOCK"
	p.Schedules = []string{"ONE_TIME"}
	p.Conditions = []string{"ACCEPTANCE"}
	p.EvidenceServices = []string{string(platform.BusinessOperationsService)}
	p.ComponentTaxes = []lifecycle.ComponentFee{fixtureTax("GOODS", 100)}
	if rental {
		p = makePolicy("VENDOR_RENTAL")
		p.Product, p.ContractType = "RENTAL", "EQUIPMENT"
		p.Schedules = []string{"ONE_TIME"}
		p.Conditions = []string{"RETURN"}
		p.EvidenceServices = []string{string(platform.BusinessOperationsService)}
		p.ComponentTaxes = []lifecycle.ComponentFee{fixtureTax("RENTAL", 100)}
	}
	if _, e := f.l.PutPolicy(admin(), p); e != nil {
		t.Fatal(e)
	}
	org, staff, seller, order := ids.New(), ids.New(), ids.New(), ids.New()
	signed := func(org ids.ID) context.Context {
		return serviceauth.WithPrincipal(t.Context(), serviceauth.Principal{Service: platform.BusinessOperationsService, Delegation: serviceauth.Delegation{ActorID: staff, ActorDomain: platform.DomainBusinessOperations, OrganizationID: org}})
	}
	f.user = signed(org)
	payer, e := f.s.EnsureWallet(serviceauth.WithPrincipal(t.Context(), serviceauth.Principal{Service: platform.BusinessOperationsService}), core.Provision{Domain: "business-operations", AccountID: org, Role: "CORPORATE_OWNER", PartyKind: "ORGANIZATION", LegalEntity: f.w.LegalEntity, Currency: "NGN", RegistrationRef: "organisation"})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = f.s.OwnWallet(f.user, payer.WalletID); e == nil {
		t.Fatal("ordinary employee wallet scope widened")
	}
	provider := ctx(platform.ArtisanService, "artisan", seller)
	vendor, e := f.s.EnsureWallet(provider, core.Provision{Domain: "artisan", AccountID: seller, Role: "VENDOR", PartyKind: "PERSON", LegalEntity: f.w.LegalEntity, Currency: "NGN", RegistrationRef: "vendor"})
	if e != nil {
		t.Fatal(e)
	}
	for _, id := range []ids.ID{payer.IdentityID, vendor.IdentityID} {
		if e = f.s.Verification(verifier(), id, id.String(), "VERIFIED", time.Now().Add(time.Hour)); e != nil {
			t.Fatal(e)
		}
	}
	q := f.quote
	q.ID, q.PolicyID, q.PayerWalletID = ids.New(), p.ID, payer.WalletID
	q.BusinessRef, q.Domain, q.LegalPartyRef = "property-supply:"+order.String(), "business-operations", "business-operations:"+org.String()
	q.PayerType, q.Schedule, q.AmountMinor = "BUSINESS", "ONE_TIME", 10100
	expires := time.Now().UTC().Add(10 * time.Minute)
	q.ExpiresAt = &expires
	q.Components = []lifecycle.Component{
		{Ref: "goods", Kind: "GOODS", Beneficiary: &order, AmountMinor: 10000, PayerRef: q.LegalPartyRef, Recurrence: "ONE_TIME"},
		{Ref: "tax", Kind: "TAX", TaxBaseRef: "goods", AmountMinor: 100, PayerRef: q.LegalPartyRef, Recurrence: "TAX"},
	}
	a := f.authority
	a.ID, a.Role, a.Domain, a.OwnershipBPS = order, "VENDOR", "artisan", 0
	a.WalletID = &vendor.WalletID
	a.LegalPartyRef = "artisan:" + seller.String()
	a.BusinessRef, a.MandateRef, a.MaxMinor = q.BusinessRef, "accepted-materials", 10000
	a.Components = []string{"GOODS"}
	component := "goods"
	if rental {
		component = "rent"
		q.BusinessRef = "property-rental:" + order.String()
		q.AgreementRef = order.String()
		q.PayerConsentRef = "approved:" + ids.New().String()
		q.AgreementVersion = ids.New().String()
		q.AmountMinor += 4000
		q.Components[0].Ref, q.Components[0].Kind = "rent", "RENTAL"
		q.Components[1].TaxBaseRef = "rent"
		q.Components = append(q.Components, lifecycle.Component{Ref: "deposit", Kind: "DEPOSIT", AmountMinor: 4000, PayerRef: q.LegalPartyRef, Recurrence: "REFUNDABLE_DEPOSIT"})
		a.BusinessRef, a.MandateRef, a.Components = q.BusinessRef, q.AgreementVersion, []string{"RENTAL"}
	}
	if _, e = f.l.PutAuthority(provider, a); e != nil {
		t.Fatal(e)
	}
	if _, e = f.l.LockQuote(signed(ids.New()), q, "other-org"); e == nil {
		t.Fatal("cross-org lock")
	}
	if _, e = f.l.LockQuote(signed(ids.Nil), q, "missing-org"); e == nil {
		t.Fatal("missing org")
	}
	intent := collectQuote(t, f, q, p, "purchase")
	if intent.State != "VERIFIED_SUCCESS" {
		t.Fatal(intent.State)
	}
	if _, e = f.l.Allocate(f.user, lifecycle.AllocationInput{IntentID: intent.ID, Version: 1, Lines: []lifecycle.LineInput{{AuthorityID: order, ComponentRef: component, AmountMinor: 10000, Currency: "NGN", Kind: "BENEFICIARY"}}}); e != nil {
		t.Fatal(e)
	}
	if rental {
		if _, e = f.l.RentalBacking(f.user, q.ID); e == nil {
			t.Fatal("business caller bypassed restricted readback")
		}
		b, err := f.l.RentalBacking(provider, q.ID)
		if err != nil || b.Protected || b.Buyer != org || b.Source != "business-operations" || b.Agreement != q.AgreementVersion || b.Consent != q.PayerConsentRef || b.Digest != q.QuoteVersion || b.Rent != 10000 || b.Deposit != 4000 || b.Intent == nil || *b.Intent != intent.ID || b.Allocation == nil {
			t.Fatal("unfunded managed rental was protected or identity changed", err)
		}
		f.p.charge, _ = f.fake.VerifyCharge(system(), intent.Reference)
		if e = f.l.ConfirmFunding(admin(), lifecycle.FundingInput{IntentID: intent.ID, SettlementRef: "42", CashEvidenceRef: "managed-rental-cash", Approvers: []string{"a", "b"}}); e != nil {
			t.Fatal(e)
		}
		after, err := f.l.RentalBacking(provider, q.ID)
		if err != nil || !after.Protected || after.Allocation == nil || *after.Allocation != *b.Allocation || after.Refund != 0 {
			t.Fatal("funded rental not protected", err)
		}
	}
	receipt, e := f.l.Receipt(f.user, q.ID)
	if e != nil || receipt.IntentID == nil || *receipt.IntentID != intent.ID || receipt.CollectionState != "VERIFIED_SUCCESS" {
		t.Fatal(receipt.CollectionState, e)
	}
}
