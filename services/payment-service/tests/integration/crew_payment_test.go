package integration

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/lifecycle"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/money"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func exerciseCrewCollection(t *testing.T, f *lifeFixture, employer context.Context, order, original ids.ID) {
	t.Helper()
	p := makePolicy("ARTISAN_MANPOWER")
	p.ContractType, p.Product = "APPROVED_TIMESHEET", "SERVICE"
	p.Schedules = []string{"ONE_TIME"}
	p.Conditions = []string{"ACCEPTANCE", "ATTENDANCE"}
	p.EvidenceServices = []string{string(platform.ArtisanService)}
	p.ComponentTaxes = []lifecycle.ComponentFee{fixtureTax("MANPOWER", 100)}
	p.ComponentFees = []lifecycle.ComponentFee{{Component: "MANPOWER", Bearer: "BENEFICIARY", Base: "COMPONENT_GROSS", ContractRef: "test", Rate: money.Rate{BPS: 700, CapMinor: 125, Rounding: "HALF_UP"}}}
	if _, e := f.l.PutPolicy(admin(), p); e != nil {
		t.Fatal(e)
	}
	id := ids.New()
	d := domainkit.CrewTerms{Payment: id, EmployerAuthority: order, Sheet: ids.New(), Employee: ids.New(), Assignment: ids.New(), Agreement: strings.Repeat("a", 64), Policy: p.ID, Version: p.Version, Amount: 2525, Tax: 25, Fee: 125, Expires: time.Now().UTC().Add(10 * time.Minute)}
	worker := serviceauth.WithPrincipal(t.Context(), serviceauth.Principal{Service: platform.ArtisanService, Delegation: serviceauth.Delegation{ActorID: d.Employee, ActorDomain: "artisan"}})
	w, e := f.s.EnsureWallet(worker, core.Provision{Domain: "artisan", AccountID: d.Employee, Role: "ARTISAN", PartyKind: "PERSON", LegalEntity: f.w.LegalEntity, Currency: "NGN", RegistrationRef: "worker"})
	if e != nil {
		t.Fatal(e)
	}
	if e = f.s.Verification(verifier(), w.IdentityID, w.IdentityID.String(), "VERIFIED", time.Now().Add(2*time.Hour)); e != nil {
		t.Fatal(e)
	}
	a := f.authority
	a.ID, a.Role, a.Domain, a.OwnershipBPS = d.Payment, "ARTISAN", "artisan", 0
	a.WalletID = &w.WalletID
	a.LegalPartyRef = "artisan:" + d.Employee.String()
	a.BusinessRef, a.MandateRef, a.MaxMinor = "timesheet:"+d.Sheet.String(), "crew:"+d.Digest(), 2375
	a.Components = []string{"MANPOWER"}
	cmd := domainkit.CrewCollection{Terms: d, Action: "COLLECT", Consent: d.Digest(), Email: "employer@example.invalid"}
	if _, e = f.l.CollectCrew(employer, cmd); e == nil {
		t.Fatal("missing worker mandate")
	}
	if _, e = f.l.PutAuthority(worker, a); e != nil {
		t.Fatal(e)
	}
	for _, actor := range []context.Context{worker, f.user, admin()} {
		if _, e = f.l.CollectCrew(actor, cmd); e == nil {
			t.Fatal("not employer")
		}
	}
	for _, change := range []func(*domainkit.CrewTerms){
		func(t *domainkit.CrewTerms) { t.Assignment = ids.New() }, func(t *domainkit.CrewTerms) { t.Employee = ids.New() }, func(t *domainkit.CrewTerms) { t.Tax = 0 }, func(t *domainkit.CrewTerms) { t.EmployerAuthority = ids.New() },
	} {
		bad := cmd
		change(&bad.Terms)
		bad.Consent = bad.Terms.Digest()
		if _, e = f.l.CollectCrew(employer, bad); e == nil {
			t.Fatal("substituted crew")
		}
	}
	paused := cmd
	paused.Email = ""
	if _, e = f.l.CollectCrew(employer, paused); e == nil {
		t.Fatal("missing employer contact")
	}
	if b, e := f.l.CrewBacking(employer, id); e != nil || b.State != "AUTHORIZED" || b.Intent != nil {
		t.Fatal("failed initialization stranded approval", b, e)
	}
	b, e := f.l.CollectCrew(employer, cmd)
	if e != nil || b.Intent == nil || *b.Intent == original || b.State != "PENDING" {
		t.Fatal("employer collect", b, e)
	}
	again, e := f.l.CollectCrew(employer, cmd)
	if e != nil || again.Intent == nil || *again.Intent != *b.Intent {
		t.Fatal("duplicate crew payment", again, e)
	}
	if _, e = f.l.CrewBacking(f.user, id); e == nil {
		t.Fatal("buyer saw worker settlement")
	}
	i, e := f.s.GetIntent(employer, *b.Intent)
	if e != nil {
		t.Fatal(e)
	}
	f.fake.success(i)
	if _, e = f.s.VerifyIntent(employer, i.ID); e != nil {
		t.Fatal(e)
	}
	cmd.Action = "CHECK"
	b, e = f.l.CollectCrew(employer, cmd)
	if e != nil || b.Allocation == nil || b.State != "PENDING" || b.Fee != 125 || b.Tax != 25 {
		t.Fatal("protected compensation", b, e)
	}
	cmd.Action = "RELEASE"
	if _, e = f.l.CollectCrew(employer, cmd); e == nil {
		t.Fatal("unfunded worker release")
	}
	f.intent = i
	f.p.charge, e = f.fake.VerifyCharge(system(), i.Reference)
	if e != nil {
		t.Fatal(e)
	}
	f.fund(t)
	if _, e = f.l.CollectCrew(worker, cmd); e == nil {
		t.Fatal("worker self-release")
	}
	for range 2 {
		b, e = f.l.CollectCrew(employer, cmd)
		if e != nil || b.State != "RELEASED" || b.Released != 2375 {
			t.Fatal("worker release", b, e)
		}
	}
	report, e := f.l.PolicyRevenue(admin(), p.ID)
	if e != nil || len(report.Items) != 1 || report.Items[0].Commission != 125 || report.Items[0].Beneficiaries != 2375 || report.Items[0].GMV != 2500 {
		t.Fatal("worker revenue", report, e)
	}

	status, e := f.l.ProviderWallet(worker, id)
	if e != nil || len(status.Lines) != 1 || status.Lines[0].Released != 2375 {
		t.Fatal("worker earnings", status, e)
	}
	if _, e = f.l.ProviderWallet(employer, id); e == nil {
		t.Fatal("employer saw personal earnings")
	}
	bank, e := f.s.RecordPayoutReference(verifier(), core.PayoutReferenceInput{WalletID: w.WalletID, BeneficiaryRef: "worker-destination", VerificationRef: w.IdentityID.String(), Jurisdiction: "NG", ExpiresAt: time.Now().Add(time.Hour)})
	if e != nil {
		t.Fatal(e)
	}
	if e = f.l.BindDestination(verifier(), lifecycle.Destination{ID: ids.New(), PayoutAccountID: bank.ID, ProviderID: f.cfg.ID, RecipientRef: "RCP_worker", EvidenceRef: "employee-bank-owner", ExpiresAt: time.Now().Add(45 * time.Minute)}); e != nil {
		t.Fatal(e)
	}
	line := status.Lines[0].ID
	ap := lifecycle.WithdrawalApproval{ID: ids.New(), LineID: line, WalletID: w.WalletID, PayoutAccountID: bank.ID, AmountMinor: 2375, StepUpRef: "worker-step-up", RiskRef: "worker-risk", Approvers: []string{"finance-a", "finance-b"}, ExpiresAt: time.Now().Add(30 * time.Minute), ApprovalChainRef: "approved-worker-chain", BranchProjectRef: a.BusinessRef}
	if e = f.l.ApproveWithdrawal(admin(), ap); e != nil {
		t.Fatal(e)
	}
	in := lifecycle.Withdrawal{ApprovalID: ap.ID, LineID: line, WalletID: w.WalletID, PayoutAccountID: bank.ID, AmountMinor: 2375}
	if _, e = f.l.ProviderWithdraw(employer, id, in); e == nil {
		t.Fatal("employer controlled employee withdrawal")
	}
	var payout lifecycle.ProviderPayout
	before := f.p.submissions.Load()
	for range 2 {
		if payout, e = f.l.ProviderWithdraw(worker, id, in); e != nil {
			t.Fatal(e)
		}
	}
	if f.p.submissions.Load() != before+1 {
		t.Fatal("duplicate worker withdrawal")
	}
	f.p.mu.Lock()
	f.p.transfer.State = "CONFIRMED_PAID"
	f.p.mu.Unlock()
	if _, e = f.l.ResolvePayout(system(), payout.ID); e != nil {
		t.Fatal(e)
	}
	paid, e := f.l.ProviderWallet(worker, id)
	if e != nil || len(paid.Payouts) != 1 || paid.Payouts[0].State != "CONFIRMED_PAID" || paid.Lines[0].Paid != 2375 {
		t.Fatal("employee payout", paid, e)
	}

}
