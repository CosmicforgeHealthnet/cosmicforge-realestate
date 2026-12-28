package integration

import (
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/lifecycle"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// TestManagerFeeCommissionIsPolicyDefined: in a MANAGER_FEE allocation the
// payer's service allocates only the manager's share; payment-service posts
// the Admin-authored commission (owner_commission_bps, rounded down) to a
// PLATFORM authority it issues for the business. A caller-chosen platform
// line is refused, and the manager can never be allocated the commission.
func TestManagerFeeCommissionIsPolicyDefined(t *testing.T) {
	f := newLife(t, "RESIDENTIAL_INITIAL", 10000)
	f.fund(t)
	policy := makePolicy("MANAGER_FEE")
	policy.Conditions = []string{"MANDATE", "FEE_AGREEMENT", "SERVICE_PERIOD"}
	policy.CommissionBPS, policy.CommissionContractRef = 1050, "platform-commission-contract-fixture"
	if _, e := f.l.PutPolicy(admin(), policy); e != nil {
		t.Fatal(e)
	}
	manager := ids.New()
	w, e := f.s.EnsureWallet(ctx(platform.PropertyManagerService, platform.DomainPropertyManager, manager), core.Provision{Domain: "property-manager", AccountID: manager, Role: "MANAGER",
		PartyKind: "PERSON", LegalEntity: f.w.LegalEntity, Currency: "NGN", RegistrationRef: "manager-earnings"})
	if e != nil {
		t.Fatal(e)
	}
	if e = f.s.Verification(verifier(), w.IdentityID, "manager-kyc", "VERIFIED", time.Now().Add(48*time.Hour)); e != nil {
		t.Fatal(e)
	}
	q := f.quote
	q.ID = ids.New()
	q.PolicyID = policy.ID
	q.PayerType = "OWNER"
	q.BusinessRef = "manager_fee_obligation:" + ids.New().String() + ":1"
	q.Components = []lifecycle.Component{{Ref: "manager_fee:x", Kind: "MANAGER_FEE", AmountMinor: 10001, PayerRef: q.LegalPartyRef, Recurrence: "RECURRING"}}
	q.AmountMinor = 10001
	authority := f.authority
	authority.ID, authority.Role, authority.Components, authority.MandateRef, authority.OwnershipBPS = ids.New(), "MANAGER", []string{"MANAGER_FEE"}, "assignment-1", 0
	authority.WalletID, authority.LegalPartyRef, authority.BusinessRef, authority.MaxMinor = &w.WalletID, "property-manager:"+manager.String(), q.BusinessRef, 10001
	if _, e = f.l.PutAuthority(f.user, authority); e != nil {
		t.Fatal(e)
	}
	i := collectQuote(t, f, q, policy, "manager-fee-charge")
	// commission = floor(10001 * 10.5%) = 1050; manager share 8951.
	if _, e = f.l.Allocate(f.user, lifecycle.AllocationInput{IntentID: i.ID, Version: 1, Lines: []lifecycle.LineInput{
		{AuthorityID: authority.ID, ComponentRef: "manager_fee:x", Kind: "BENEFICIARY", AmountMinor: 8951, Currency: "NGN"},
		{AuthorityID: authority.ID, ComponentRef: "manager_fee:x", Kind: "PLATFORM", AmountMinor: 1050, Currency: "NGN"}}}); e == nil {
		t.Fatal("a caller-chosen platform line was accepted")
	}
	if _, e = f.l.Allocate(f.user, lifecycle.AllocationInput{IntentID: i.ID, Version: 1, Lines: []lifecycle.LineInput{
		{AuthorityID: authority.ID, ComponentRef: "manager_fee:x", Kind: "BENEFICIARY", AmountMinor: 10001, Currency: "NGN"}}}); e == nil {
		t.Fatal("the manager was allocated the platform commission")
	}
	a, e := f.l.Allocate(f.user, lifecycle.AllocationInput{IntentID: i.ID, Version: 1, Lines: []lifecycle.LineInput{
		{AuthorityID: authority.ID, ComponentRef: "manager_fee:x", Kind: "BENEFICIARY", AmountMinor: 8951, Currency: "NGN"}}})
	if e != nil {
		t.Fatal(e)
	}
	var platformMinor, managerMinor int64
	for _, l := range a.Lines {
		switch l.Kind {
		case "PLATFORM":
			platformMinor += l.AmountMinor
		case "BENEFICIARY":
			managerMinor += l.AmountMinor
		}
	}
	if platformMinor != 1050 || managerMinor != 8951 {
		t.Fatalf("platform %d manager %d", platformMinor, managerMinor)
	}
	// The manager reads only its own line.
	mine, e := f.l.Allocation(ctx(platform.PropertyManagerService, platform.DomainPropertyManager, manager), a.ID)
	if e != nil || len(mine.Lines) != 1 || mine.Lines[0].AmountMinor != 8951 {
		t.Fatalf("beneficiary view %+v %v", mine, e)
	}
}

// TestProfessionalCommissionIsPolicyDefined: a professional is allocated the
// charge less the Admin-authored commission. Recharged expenses carry none.
func TestProfessionalCommissionIsPolicyDefined(t *testing.T) {
	f := newLife(t, "RESIDENTIAL_INITIAL", 10000)
	f.fund(t)
	policy := makePolicy("PROFESSIONAL_SERVICE")
	policy.Conditions = []string{"DELIVERABLE"}
	policy.CommissionBPS, policy.CommissionContractRef = 1000, "platform-commission-contract-fixture"
	if _, e := f.l.PutPolicy(admin(), policy); e != nil {
		t.Fatal(e)
	}
	account := ids.New()
	holder := ctx(platform.ProfessionalServicesService, platform.DomainProfessionalServices, account)
	w, e := f.s.EnsureWallet(holder, core.Provision{Domain: "professional-services", AccountID: account, Role: "PROFESSIONAL", PartyKind: "PERSON", LegalEntity: f.w.LegalEntity, Currency: "NGN", RegistrationRef: "professional-earnings"})
	if e != nil {
		t.Fatal(e)
	}
	if e = f.s.Verification(verifier(), w.IdentityID, "professional-kyc", "VERIFIED", time.Now().Add(48*time.Hour)); e != nil {
		t.Fatal(e)
	}
	for _, x := range []struct {
		kind string
		net  int64
	}{{"MILESTONE", 9001}, {"EXPENSE", 10001}} {
		charge := ids.New()
		a := lifecycle.Authority{ID: charge, Domain: "professional-services", BusinessRef: "professional-charge:" + charge.String(), WalletID: &w.WalletID, LegalPartyRef: "professional-services:" + account.String(), Role: "PROFESSIONAL", Currency: "NGN", LegalEntity: f.w.LegalEntity, Components: []string{x.kind}, EvidenceRef: "professional-invoice:fixture", MandateRef: "accepted-mandate", MaxMinor: 10001, ExpiresAt: time.Now().Add(time.Hour)}
		if _, e = f.l.PutAuthority(holder, a); e != nil {
			t.Fatal(e)
		}
		q := f.quote
		q.ID, q.PolicyID, q.PayerType, q.BusinessRef, q.AmountMinor = charge, policy.ID, "OWNER", a.BusinessRef, 10001
		q.Components = []lifecycle.Component{{Ref: "work", Kind: x.kind, AmountMinor: 10001, PayerRef: q.LegalPartyRef, Recurrence: "ONE_TIME"}}
		i := collectQuote(t, f, q, policy, "professional-"+x.kind)
		line := func(kind string, n int64) lifecycle.AllocationInput {
			return lifecycle.AllocationInput{IntentID: i.ID, Version: 1, Lines: []lifecycle.LineInput{{AuthorityID: a.ID, ComponentRef: "work", Kind: kind, AmountMinor: n, Currency: "NGN"}}}
		}
		if x.kind == "MILESTONE" {
			if _, e = f.l.Allocate(f.user, line("BENEFICIARY", 10001)); e == nil {
				t.Fatal("the professional was allocated the commission")
			}
		}
		out, e := f.l.Allocate(f.user, line("BENEFICIARY", x.net))
		if e != nil {
			t.Fatal(e)
		}
		seen, e := f.l.Allocation(holder, out.ID)
		if e != nil || len(seen.Lines) != 1 || seen.Lines[0].AmountMinor != x.net || seen.QuoteID != charge {
			t.Fatalf("%s: holder reads %+v %v", x.kind, seen, e)
		}
	}
}

// TestProfessionalPayers: a professional pays another professional and the
// platform's subscription fee from its own wallet. The fee is posted whole to
// the platform; nobody names a beneficiary for it, and nobody else pays.
func TestProfessionalPayers(t *testing.T) {
	f := newLife(t, "RESIDENTIAL_INITIAL", 10000)
	f.fund(t)
	account := ids.New()
	payer := ctx(platform.ProfessionalServicesService, platform.DomainProfessionalServices, account)
	w, e := f.s.EnsureWallet(payer, core.Provision{Domain: "professional-services", AccountID: account, Role: "PROFESSIONAL_FIRM", PartyKind: "ORGANIZATION", LegalEntity: f.w.LegalEntity, Currency: "NGN", RegistrationRef: "professional-earnings"})
	if e != nil {
		t.Fatal(e)
	}
	policy := makePolicy("PROMOTION_SUBSCRIPTION")
	policy.Conditions = []string{"SERVICE_PERIOD"}
	if _, e = f.l.PutPolicy(admin(), policy); e != nil {
		t.Fatal(e)
	}
	q := f.quote
	q.ID, q.PolicyID, q.Domain, q.PayerWalletID, q.PayerType, q.BusinessRef, q.AmountMinor = ids.New(), policy.ID, "professional-services", w.WalletID, "PROFESSIONAL_FIRM", "professional-subscription:fixture", 7500
	q.LegalPartyRef = "professional-services:" + account.String()
	q.Components = []lifecycle.Component{{Ref: "plan", Kind: "SUBSCRIPTION", AmountMinor: 7500, PayerRef: q.LegalPartyRef, Recurrence: "RECURRING"}}
	wrong := q
	wrong.ID, wrong.PayerType = ids.New(), "CUSTOMER"
	if _, e = f.l.LockQuote(payer, wrong, "wrong-payer"); e == nil {
		t.Fatal("an unlisted payer type was accepted")
	}
	mine := *f
	mine.user = payer
	mine.w = w
	i := collectQuote(t, &mine, q, policy, "professional-subscription")
	a, e := f.l.Allocate(payer, lifecycle.AllocationInput{IntentID: i.ID, Version: 1})
	if e != nil {
		t.Fatal(e)
	}
	if len(a.Lines) != 1 || a.Lines[0].Kind != "PLATFORM" || a.Lines[0].AmountMinor != 7500 || a.Lines[0].WalletID != nil {
		t.Fatalf("platform fee %+v", a.Lines)
	}
	again, e := f.l.Allocate(payer, lifecycle.AllocationInput{IntentID: i.ID, Version: 1})
	if e != nil || again.ID != a.ID {
		t.Fatalf("the fee was posted twice: %v %v", again.ID, e)
	}
}
