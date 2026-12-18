package integration

import (
	"context"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/lifecycle"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/money"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestVendorCompanySignedWorkspace(t *testing.T) {
	f := setup(t)
	workspace := ids.New()
	actor := ids.New()
	in := core.Provision{Domain: "artisan", AccountID: workspace, Role: "VENDOR_COMPANY", PartyKind: "ORGANIZATION", LegalEntity: f.w.LegalEntity, Currency: "NGN", RegistrationRef: "workspace"}
	sign := func(org ids.ID) context.Context {
		return serviceauth.WithPrincipal(context.Background(), serviceauth.Principal{Service: platform.ArtisanService, Delegation: serviceauth.Delegation{ActorDomain: "artisan", ActorID: actor, OrganizationID: org}})
	}
	if _, err := f.s.EnsureWallet(sign(ids.New()), in); err == nil {
		t.Fatal("unrelated organization")
	}
	if _, err := f.s.EnsureWallet(sign(workspace), in); err != nil {
		t.Fatal(err)
	}
	in.Role = "VENDOR"
	in.PartyKind = "PERSON"
	in.AccountID = ids.New()
	if _, err := f.s.EnsureWallet(sign(in.AccountID), in); err == nil {
		t.Fatal("workspace cannot stand in for a personal actor")
	}
}
func TestVendorWalletCompatibility(t *testing.T) {
	f := newLife(t, "RESIDENTIAL_INITIAL", 10000)
	service, _ := platform.ServiceForDomain("artisan")
	for _, tc := range []struct{ legacy, vendor, party string }{
		{"ARTISAN", "VENDOR", "PERSON"}, {"SERVICE_COMPANY", "VENDOR_COMPANY", "ORGANIZATION"},
	} {
		t.Run(tc.vendor, func(t *testing.T) {
			id := ids.New()
			provider := ctx(service, "artisan", id)
			in := core.Provision{Domain: "artisan", AccountID: id, Role: tc.legacy, PartyKind: tc.party, LegalEntity: f.w.LegalEntity, Currency: "NGN", RegistrationRef: "legacy-role"}
			original, err := f.s.EnsureWallet(provider, in)
			if err != nil {
				t.Fatal(err)
			}
			in.Role = tc.vendor
			in.RegistrationRef = "additional-role"
			if _, err = f.s.EnsureWallet(f.user, in); err == nil {
				t.Fatal("unrelated caller added a vendor role")
			}
			wrong := in
			wrong.PartyKind = "ORGANIZATION"
			if tc.party == "ORGANIZATION" {
				wrong.PartyKind = "PERSON"
			}
			if _, err = f.s.EnsureWallet(provider, wrong); err == nil {
				t.Fatal("wrong party kind")
			}
			for _, role := range []string{tc.vendor, tc.legacy, tc.vendor} {
				in.Role = role
				got, err := f.s.EnsureWallet(provider, in)
				if err != nil || got.WalletID != original.WalletID || got.IdentityID != original.IdentityID {
					t.Fatal(got, err)
				}
			}
			a := f.authority
			a.ID = ids.New()
			a.Domain = "artisan"
			a.Role = tc.vendor
			a.OwnershipBPS = 0
			a.WalletID = &original.WalletID
			a.LegalPartyRef = "artisan:" + id.String()
			a.Components = []string{"GOODS"}
			a.MandateRef = "accepted-sale"
			if _, err = f.l.PutAuthority(provider, a); err == nil {
				t.Fatal("unverified beneficiary")
			}
			if err = f.s.Verification(verifier(), original.IdentityID, "vendor-kyc", "VERIFIED", time.Now().Add(time.Hour)); err != nil {
				t.Fatal(err)
			}
			a.MandateRef = ""
			if _, err = f.l.PutAuthority(provider, a); err == nil {
				t.Fatal("missing mandate")
			}
			a.MandateRef = "accepted-sale"
			if _, err = f.l.PutAuthority(provider, a); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func fixtureTax(component string, bps int) lifecycle.ComponentFee {
	return lifecycle.ComponentFee{Component: component, Bearer: "PAYER", Base: "COMPONENT_GROSS", ContractRef: "test-only", Rate: money.Rate{BPS: bps, Rounding: "DOWN"}}
}
func TestMixedCommerceLockedFees(t *testing.T) {
	f := newLife(t, "RESIDENTIAL_INITIAL", 10000)
	f.fund(t)
	p := makePolicy("MIXED_GOODS_SERVICES")
	p.ComponentTaxes = []lifecycle.ComponentFee{fixtureTax("MATERIALS", 100), fixtureTax("LABOUR", 0)}
	p.Conditions = []string{"ACCEPTANCE"}
	fee := lifecycle.ComponentFee{Component: "MATERIALS", Bearer: "BENEFICIARY", Base: "COMPONENT_GROSS", ContractRef: "test-only", Rate: money.Rate{BPS: 1000, Rounding: "DOWN"}}
	p.ComponentFees = []lifecycle.ComponentFee{fee, fee}
	if _, err := f.l.PutPolicy(admin(), p); err == nil {
		t.Fatal("duplicate commission")
	}
	p.ComponentFees[1].Component = "LABOUR"
	p.ComponentFees[1].Rate = money.Rate{BPS: 200, CapMinor: 50, Rounding: "HALF_UP"}
	if _, err := f.l.PutPolicy(admin(), p); err != nil {
		t.Fatal(err)
	}
	q := f.quote
	q.ID = ids.New()
	q.PolicyID = p.ID
	q.PayerType = "OWNER"
	expires := time.Now().Add(time.Minute)
	q.ExpiresAt = &expires
	q.Components = []lifecycle.Component{
		{Ref: "stock", Kind: "MATERIALS", AmountMinor: 6000, PayerRef: q.LegalPartyRef, Recurrence: "ONE_TIME"},
		{Ref: "work", Kind: "LABOUR", AmountMinor: 4000, FeeMinor: 50, PayerRef: q.LegalPartyRef, Recurrence: "ONE_TIME"},
	}
	if _, err := f.l.LockQuote(f.user, q, "missing-fee"); err == nil {
		t.Fatal("undisclosed fee")
	}
	q.Components[0].FeeMinor = 600
	if _, err := f.l.LockQuote(f.user, q, "missing-tax"); err == nil {
		t.Fatal("undisclosed tax")
	}
	tax := lifecycle.Component{Ref: "materials-tax", TaxBaseRef: "stock", Kind: "TAX", Recurrence: "TAX", AmountMinor: 60, PayerRef: q.LegalPartyRef}
	q.AmountMinor += 60
	q.Components = append(q.Components, tax)
	duplicate := q
	tax.Ref = "double-tax"
	duplicate.Components = append(duplicate.Components, tax)
	duplicate.AmountMinor += 60
	if _, err := f.l.LockQuote(f.user, duplicate, "duplicate-tax"); err == nil {
		t.Fatal("duplicate tax")
	}

	if _, err := f.l.LockQuote(ctx(platform.IndividualOwnerService, "individual-owner", ids.New()), q, "foreign-payer"); err == nil {
		t.Fatal("unrelated actor locked a quote")
	}
	past := time.Now().Add(-time.Minute)
	stale := q
	stale.ExpiresAt = &past
	if _, err := f.l.LockQuote(f.user, stale, "stale"); err == nil {
		t.Fatal("expired commerce quote")
	}
	if _, err := f.l.LockQuote(f.user, q, "unbound"); err == nil {
		t.Fatal("unbound beneficiary")
	}
	id := ids.New()
	service, _ := platform.ServiceForDomain("artisan")
	provider := ctx(service, "artisan", id)
	in := lifecycle.AllocationInput{Version: 1}
	for index, role := range []string{"VENDOR", "ARTISAN"} {
		w, err := f.s.EnsureWallet(provider, core.Provision{Domain: "artisan", AccountID: id, Role: role, PartyKind: "PERSON", LegalEntity: f.w.LegalEntity, Currency: "NGN", RegistrationRef: "dual-role"})
		if err != nil {
			t.Fatal(err)
		}
		if index == 0 {
			if err = f.s.Verification(verifier(), w.IdentityID, "dual-kyc", "VERIFIED", time.Now().Add(time.Hour)); err != nil {
				t.Fatal(err)
			}
		}
		a := f.authority
		a.ID = ids.New()
		a.Domain = "artisan"
		a.Role = role
		a.OwnershipBPS = 0
		a.WalletID = &w.WalletID
		a.LegalPartyRef = "artisan:" + id.String()
		a.Components = []string{"MATERIALS", "LABOUR"}
		a.MandateRef = "accepted-sale-and-install"
		if _, err = f.l.PutAuthority(provider, a); err != nil {
			t.Fatal(err)
		}
		q.Components[index].Beneficiary = &a.ID
		c := q.Components[index]
		in.Lines = append(in.Lines, lifecycle.LineInput{AuthorityID: a.ID, ComponentRef: c.Ref, Kind: "BENEFICIARY", AmountMinor: c.AmountMinor - c.FeeMinor, Currency: q.Currency})
	}
	intent := collectQuote(t, f, q, p, "mixed")
	in.IntentID = intent.ID
	artisan := in.Lines[1].AuthorityID
	in.Lines[1].AuthorityID = in.Lines[0].AuthorityID
	if _, err := f.l.Allocate(f.user, in); err == nil {
		t.Fatal("vendor authority accepted for labour")
	}
	in.Lines[1].AuthorityID = artisan
	in.Lines[0].AmountMinor++
	if _, err := f.l.Allocate(f.user, in); err == nil {
		t.Fatal("gross overallocated")
	}
	in.Lines[0].AmountMinor--
	got, err := f.l.Allocate(f.user, in)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Lines) != 5 || got.Lines[4].Kind != "TAX" || got.Lines[4].AmountMinor != 60 || got.Lines[2].Kind != "PLATFORM" || got.Lines[2].AmountMinor != 600 || got.Lines[3].Kind != "PLATFORM" || got.Lines[3].AmountMinor != 50 {
		t.Fatal(got)
	}
	again, err := f.l.Allocate(f.user, in)
	if err != nil || again.ID != got.ID {
		t.Fatal("allocation retry", err)
	}
}
