package integration

import (
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/core"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestPropertyOriginWalletAuthority(t *testing.T) {
	id := ids.New()
	origins := map[platform.Domain]platform.Service{
		platform.DomainIndividualOwner:    platform.IndividualOwnerService,
		platform.DomainBusinessOperations: platform.BusinessOperationsService,
		platform.DomainPropertyOperations: platform.PropertyOperationsService,
	}
	for domain, svc := range origins {
		for requested := range origins {
			err := core.DomainCaller(ctx(svc, domain, id), string(requested))
			want := domain == requested && domain != platform.DomainPropertyOperations
			if (err == nil) != want {
				t.Fatalf("caller %s, requested %s, want authorized=%t, err=%v", svc, requested, want, err)
			}
		}
	}
	for _, svc := range []platform.Service{platform.APIGateway, platform.BusinessOperationsService, platform.IndividualOwnerService} {
		if _, err := core.Caller(ctx(svc, platform.DomainPropertyOperations, id)); err == nil {
			t.Fatalf("%s delegated a canonical financial actor", svc)
		}
	}
}

func TestPropertyHostHasNoFinancialPolicyEntitlement(t *testing.T) {
	f := newLife(t, "RESIDENTIAL_INITIAL", 10000)
	policy := f.policy
	policy.ID, policy.Version = ids.New(), "candidate"
	policy.EvidenceServices = []string{string(platform.PropertyOperationsService)}
	for _, active := range []bool{true, false} {
		policy.Active = active
		if !active {
			policy.Conditions = nil
		}
		if _, err := f.l.PutPolicy(admin(), policy); err == nil || apperrors.From(err).Code != "BUSINESS_EVIDENCE_SERVICE_REQUIRED" {
			t.Fatalf("host evidence in active=%t policy: %v", active, err)
		}
	}
	remedy := remedyPack(f.policy.ID)
	remedy.EvidenceServices = policy.EvidenceServices
	if err := f.l.PutRemedyPolicy(admin(), remedy); err == nil || apperrors.From(err).Code != "BUSINESS_EVIDENCE_SERVICE_REQUIRED" {
		t.Fatalf("host evidence in remedy: %v", err)
	}
	transfers := newTransfers(t)
	transfer := transfers.policy
	transfer.ID = ids.New()
	transfer.SourceDomains = []string{string(platform.DomainIndividualOwner), string(platform.DomainPropertyOperations)}
	if err := transfers.l.PutWalletTransferPolicy(admin(), transfer); err == nil || apperrors.From(err).Code != "INVALID_TRANSFER_SOURCE" {
		t.Fatalf("canonical transfer source: %v", err)
	}
}

func TestPropertyOriginWalletCollision(t *testing.T) {
	f := setup(t)
	issuer := ctx(platform.BusinessOperationsService, "", ids.Nil)
	request := core.Provision{Domain: string(platform.DomainBusinessOperations), AccountID: f.account,
		Role: "CORPORATE_OWNER", PartyKind: "ORGANIZATION", LegalEntity: f.w.LegalEntity,
		Currency: f.w.Currency, RegistrationRef: "synthetic-company"}
	company, err := f.s.EnsureWallet(issuer, request)
	if err != nil {
		t.Fatal(err)
	}
	if company.WalletID == f.w.WalletID || company.IdentityID == f.w.IdentityID {
		t.Fatal("a matching external UUID merged the company's funds with the personal wallet")
	}
	if w, err := f.s.EnsureWallet(issuer, request); err != nil || w.WalletID != company.WalletID || w.IdentityID != company.IdentityID {
		t.Fatal("replayed company reference issued a different wallet", err)
	}
	staff := ctx(platform.BusinessOperationsService, platform.DomainBusinessOperations, f.account)
	if _, err := f.s.OwnWallet(staff, f.w.WalletID); err == nil {
		t.Fatal("matching Business actor ID exposed Owner funds")
	}
	if _, err := f.s.OwnWallet(f.user, company.WalletID); err == nil {
		t.Fatal("matching Owner actor ID exposed company funds")
	}
	if w, err := f.s.OwnWallet(f.user, f.w.WalletID); err != nil || w.IdentityID != f.w.IdentityID {
		t.Fatal("original beneficiary identity changed", err)
	}
	if _, err := f.s.EnsureWallet(ctx(platform.PropertyOperationsService, "", ids.Nil), request); err == nil {
		t.Fatal("host credential resolved the original registration")
	}
	if _, err := f.s.MyWallets(ctx(platform.APIGateway, platform.DomainPropertyOperations, f.account)); err == nil {
		t.Fatal("canonical gateway actor resolved wallets")
	}
}
