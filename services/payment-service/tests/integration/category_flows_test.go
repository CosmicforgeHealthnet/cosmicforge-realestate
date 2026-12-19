package integration

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/finance"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/lifecycle"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"testing"
	"time"
)

func TestCategoryRepresentativeProtectedCollectionAndRelease(t *testing.T) {
	for _, key := range []string{"PROPERTY_PURCHASE", "LAND_PURCHASE", "COMMERCIAL_LEASE", "LAND_LEASE", "SHORT_LET", "HOTEL", "EVENT_VENUE", "MAINTENANCE", "PROFESSIONAL_SERVICE", "MANAGER_FEE", "UTILITIES", "PROMOTION_SUBSCRIPTION", "VENDOR_GOODS", "VENDOR_WHOLESALE", "VENDOR_RENTAL", "VENDOR_MANUFACTURING", "ARTISAN_SERVICE", "ARTISAN_RECURRING", "ARTISAN_MANPOWER", "ARTISAN_TRADE", "MIXED_GOODS_SERVICES", "COMMERCE_DELIVERY", "COMMERCE_POS"} {
		t.Run(key, func(t *testing.T) {
			f := newLife(t, "RESIDENTIAL_INITIAL", 10000)
			f.fund(t)
			var family lifecycle.Family
			for _, candidate := range lifecycle.Families() {
				if candidate.Key == key {
					family = candidate
				}
			}
			policy := makePolicy(key)
			if key == "VENDOR_WHOLESALE" {
				policy.ContractType, policy.Product = "WHOLESALE", "GOODS"
				policy.Schedules = []string{"ONE_TIME"}
				policy.EvidenceServices = []string{string(platform.MarketplaceService)}
			}
			if key == "VENDOR_RENTAL" {
				policy.ContractType, policy.Product = "EQUIPMENT", "RENTAL"
			}
			if len(family.FeeComponents) > 0 {
				policy.ComponentTaxes = []lifecycle.ComponentFee{fixtureTax(family.Components[0], 0)}
			}
			policy.Conditions = []string{family.Conditions[0]}
			if _, e := f.l.PutPolicy(admin(), policy); e != nil {
				t.Fatal(e)
			}
			role := family.Roles[0]
			domain := "individual-owner"
			partyKind := "PERSON"
			source := f.user
			switch role {
			case "CORPORATE_OWNER", "HOSPITALITY":
				domain = "business-operations"
				partyKind = "ORGANIZATION"
			case "ARTISAN", "VENDOR":
				domain = "artisan"
			case "PROFESSIONAL":
				domain = "professional-services"
			case "MANAGER":
				domain = "property-manager"
			case "SERVICE_COMPANY", "VENDOR_COMPANY":
				domain = "artisan"
				partyKind = "ORGANIZATION"
			case "PLATFORM":
				domain = "admin"
				source = admin()
			}
			authority := f.authority
			authority.ID = ids.New()
			checkout := ids.New()
			if key == "VENDOR_WHOLESALE" {
				authority.BusinessRef = "commerce:" + checkout.String()
			}
			if key == "VENDOR_RENTAL" {
				authority.BusinessRef = "property-rental:" + f.quote.AgreementRef
			}
			authority.Components = []string{family.Components[0]}
			authority.Role = role
			authority.MandateRef = "accepted-work-or-management-mandate"
			authority.OwnershipBPS = 0
			if role == "OWNER" || role == "CORPORATE_OWNER" {
				authority.OwnershipBPS = 10000
			}
			if role == "PLATFORM" {
				authority.WalletID = nil
				authority.LegalPartyRef = "cosmicforge-platform"
				authority.Domain = "admin"
			} else if role != "OWNER" {
				account := ids.New()
				service, _ := platform.ServiceForDomain(platform.Domain(domain))
				serviceCtx := ctx(service, platform.Domain(domain), account)
				w, e := f.s.EnsureWallet(serviceCtx, core.Provision{Domain: domain, AccountID: account, Role: role, PartyKind: partyKind, LegalEntity: f.w.LegalEntity, Currency: "NGN", RegistrationRef: "category-beneficiary"})
				if e != nil {
					t.Fatal(e)
				}
				if e = f.s.Verification(verifier(), w.IdentityID, "category-kyc", "VERIFIED", time.Now().Add(48*time.Hour)); e != nil {
					t.Fatal(e)
				}
				if domain == "artisan" && key != "MAINTENANCE" && key != "UTILITIES" {
					source = serviceCtx
					authority.Domain = domain
				}
				authority.WalletID = &w.WalletID
				authority.LegalPartyRef = domain + ":" + account.String()
			}
			if _, e := f.l.PutAuthority(source, authority); e != nil {
				t.Fatal(e)
			}
			q := f.quote
			q.ID = ids.New()
			q.PolicyID = policy.ID
			q.PayerType = family.Payers[0]
			if key == "VENDOR_WHOLESALE" {
				q.Schedule = "ONE_TIME"
			}
			if key == "VENDOR_RENTAL" {
				q.BusinessRef = authority.BusinessRef
			}
			if len(family.FeeComponents) > 0 {
				expires := time.Now().Add(time.Minute)
				q.ExpiresAt = &expires
			}
			q.Components = []lifecycle.Component{{Ref: "accepted-component", Kind: family.Components[0], AmountMinor: 10000, PayerRef: q.LegalPartyRef, Recurrence: "ONE_TIME"}}
			if len(family.FeeComponents) > 0 {
				q.Components[0].Beneficiary = &authority.ID
			}
			// A wallet from the Owner fixture cannot represent a carrier's
			// seller, a payroll company or a Business wholesale approval.
			if key == "COMMERCE_DELIVERY" || key == "ARTISAN_MANPOWER" || key == "VENDOR_WHOLESALE" {
				if _, err := f.l.LockQuote(f.user, q, "unapproved-payer"); err == nil {
					t.Fatal("unapproved payer context accepted")
				}
				q.PayerType = "OWNER"
			}
			if key == "VENDOR_WHOLESALE" {
				buyer := ids.New()
				f.user = ctx(platform.MarketplaceService, platform.DomainMarketplace, buyer)
				payer, e := f.s.EnsureWallet(f.user, core.Provision{Domain: "marketplace", AccountID: buyer, Role: "CUSTOMER", PartyKind: "PERSON", LegalEntity: f.w.LegalEntity, Currency: "NGN", RegistrationRef: "buyer-wallet-wholesale"})
				if e != nil {
					t.Fatal(e)
				}
				if e = f.s.Verification(verifier(), payer.IdentityID, payer.IdentityID.String(), "VERIFIED", time.Now().Add(48*time.Hour)); e != nil {
					t.Fatal(e)
				}
				q.Domain, q.PayerType, q.PayerWalletID, q.LegalPartyRef = "marketplace", "CUSTOMER", payer.WalletID, "marketplace:"+buyer.String()
				q.Components[0].PayerRef = q.LegalPartyRef
				q.BusinessRef = authority.BusinessRef
			}
			invalid := q
			invalid.Components = append([]lifecycle.Component(nil), q.Components...)
			invalid.Components[0].Kind = "UNCONFIGURED_COMPONENT"
			if _, e := f.l.LockQuote(f.user, invalid, "invalid-category"); e == nil {
				t.Fatal("unsupported component accepted")
			}
			var i finance.Intent
			if key == "VENDOR_WHOLESALE" {
				if _, err := f.l.LockQuote(f.user, q, "category-charge"); err != nil {
					t.Fatal(err)
				}
				commit := lifecycle.GoodsCommitment{Quote: q.ID, Hold: ids.New(), Checkout: checkout, Digest: q.QuoteVersion, Amount: q.AmountMinor, Recipients: map[string]int64{authority.ID.String(): q.AmountMinor}, Wholesale: true}
				if _, err := f.l.CommitGoods(source, commit); err != nil {
					t.Fatal(err)
				}
				i = collectLockedQuote(t, f, q, policy, "category-charge")
			} else {
				i = collectQuote(t, f, q, policy, "category-charge")
			}
			kind := "BENEFICIARY"
			if role == "PLATFORM" {
				kind = "PLATFORM"
			}
			a, e := f.l.Allocate(f.user, lifecycle.AllocationInput{IntentID: i.ID, Version: 1, Lines: []lifecycle.LineInput{{AuthorityID: authority.ID, ComponentRef: "accepted-component", Kind: kind, AmountMinor: 10000, Currency: "NGN"}}})
			if e != nil {
				t.Fatal(e)
			}
			line := a.Lines[0]
			evidence := ids.New()
			if e = f.l.SubmitEvidence(f.user, lifecycle.Evidence{ID: evidence, LineID: line.ID, Condition: family.Conditions[0], Reference: "authoritative-category-evidence", Version: "v1", PolicyVersion: policy.Version, ExpiresAt: time.Now().Add(time.Hour)}); e != nil {
				t.Fatal(e)
			}
			f.p.charge, _ = f.fake.VerifyCharge(system(), i.Reference)
			if e = f.l.ConfirmFunding(admin(), lifecycle.FundingInput{IntentID: i.ID, SettlementRef: "42", CashEvidenceRef: "category-funded-fixture", Approvers: []string{"a", "b"}}); e != nil {
				t.Fatal(e)
			}
			if _, e = f.l.Release(f.user, lifecycle.Release{LineID: line.ID, AmountMinor: 10000, PolicyVersion: policy.Version, EvidenceIDs: []ids.ID{evidence}}, "category-release"); e != nil {
				t.Fatal(e)
			}
			got, e := f.l.Allocation(f.user, a.ID)
			if e != nil || got.Lines[0].ReleasedMinor != 10000 {
				t.Fatal(got, e)
			}
		})
	}
}

func TestRegulatedPartnerCannotBecomeUnlicensedPlatformWallet(t *testing.T) {
	f := newLife(t, "RESIDENTIAL_INITIAL", 10000)
	p := makePolicy("REGULATED_FINANCE")
	p.Conditions = []string{"PARTNER_CONTRACT"}
	if _, e := f.l.PutPolicy(admin(), p); e == nil {
		t.Fatal("partner approval omitted")
	}
	p.PartnerApprovalRef = "licensed-partner-contract-test-fixture"
	if _, e := f.l.PutPolicy(admin(), p); e != nil {
		t.Fatal(e)
	}
	a := f.authority
	a.ID = ids.New()
	a.Role = "REGULATED_PARTNER"
	a.Domain = "admin"
	a.Components = []string{"PREMIUM"}
	if _, e := f.l.PutAuthority(admin(), a); e == nil {
		t.Fatal("ordinary owner wallet became insurance or mortgage partner")
	}
	if _, e := f.s.EnsureWallet(f.user, core.Provision{Domain: "individual-owner", AccountID: ids.New(), Role: "REGULATED_PARTNER", PartyKind: "ORGANIZATION", LegalEntity: f.w.LegalEntity, Currency: "NGN", RegistrationRef: "unlicensed"}); e == nil {
		t.Fatal("unlicensed partner wallet")
	}
}
