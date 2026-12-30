package integration

import (
	"bytes"

	"context"
	"encoding/json"
	phttp "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/health"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/finance"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/lifecycle"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

type projectFixture struct {
	*lifeFixture
	c               domainkit.ProjectCharge
	seller          core.Wallet
	role, component string
	approvals       sync.Map
	revoked         atomic.Bool
}

func projectContext(c domainkit.ProjectCharge) context.Context {
	svc, _ := platform.ServiceForDomain(c.Source)
	d := serviceauth.Delegation{ActorDomain: c.Source, ActorID: c.Actor}
	if c.Source == platform.DomainBusinessOperations {
		d.OrganizationID = c.Sponsor
	}
	return serviceauth.WithPrincipal(context.Background(), serviceauth.Principal{Service: svc, Delegation: d})
}

// Only source authority and the institution are local doubles. Signatures,
// audience, caller, company, exact approved document and ledger are checked.
func newProjectFixture(t *testing.T, business, trade, fees bool) *projectFixture {
	t.Helper()
	f := &projectFixture{lifeFixture: newLife(t, "RESIDENTIAL_INITIAL", 10000)}
	f.fund(t) // Settle the fixture’s initial rent before testing a second collection.
	c := domainkit.ProjectCharge{Source: platform.DomainIndividualOwner, Sponsor: f.account, Actor: f.account, Project: ids.New(), Property: ids.New(), Contract: ids.New(), Grant: ids.New(), PayerWallet: f.w.WalletID, ScheduleDigest: strings.Repeat("a", 64), Expires: time.Now().UTC().Truncate(time.Microsecond).Add(time.Hour), Mode: domainkit.ProjectInApp}
	if business {
		c.Source = platform.DomainBusinessOperations
		c.Sponsor = ids.New()
		c.Actor = ids.New()
		w, err := f.s.EnsureWallet(ctx(platform.BusinessOperationsService, "", ids.Nil), core.Provision{Domain: string(c.Source), AccountID: c.Sponsor, Role: "CORPORATE_OWNER", PartyKind: "ORGANIZATION", LegalEntity: f.w.LegalEntity, Currency: "NGN", RegistrationRef: "fixture-company"})
		if err != nil {
			t.Fatal(err)
		}
		if err = f.s.Verification(verifier(), w.IdentityID, "sponsor-verified", "VERIFIED", c.Expires.Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
		c.PayerWallet = w.WalletID
	}
	f.user = projectContext(c)
	service, _ := platform.ServiceForDomain(c.Source)
	invoice := ids.New()
	c.Payable = domainkit.ProjectPayable{Kind: domainkit.ProjectMaterial, Line: ids.New(), Request: ids.New(), Reference: ids.New(), Invoice: &invoice, Workspace: ids.New(), Seller: ids.New(), Category: "vendor/goods/fixtures", Amount: 20000, Currency: "NGN", EvidenceDigest: strings.Repeat("b", 64)}
	f.role, f.component = "VENDOR", "GOODS"
	policy := makePolicy("VENDOR_GOODS")
	policy.ContractType, policy.Product = "READY_STOCK", "GOODS"
	if trade {
		policy = makePolicy("ARTISAN_TRADE")
		policy.ContractType, policy.Product = domainkit.TradeMilestone, "SERVICE"
		c.Payable.Kind, c.Payable.Invoice, c.Payable.Category = domainkit.ProjectTrade, nil, "artisan/services/plumbing"
		f.role, f.component = "ARTISAN", "MILESTONE"
	}
	policy.Conditions = []string{"ACCEPTANCE"}
	policy.Schedules = []string{"ONE_TIME"}
	policy.EvidenceServices = []string{string(service)}
	policy.ComponentTaxes = []lifecycle.ComponentFee{fixtureTax(f.component, 0)}
	if fees {
		fee := fixtureTax(f.component, 500)
		fee.Bearer = "BENEFICIARY"
		policy.ComponentFees = []lifecycle.ComponentFee{fee}
		policy.ComponentTaxes = []lifecycle.ComponentFee{fixtureTax(f.component, 1000)}
	}
	var err error
	f.policy, err = f.l.PutPolicy(admin(), policy)
	if err != nil {
		t.Fatal(err)
	}
	c.Policy, c.PolicyVersion = policy.ID, policy.Version
	f.seller, err = f.s.EnsureWallet(ctx(platform.ArtisanService, platform.DomainArtisan, c.Payable.Seller), core.Provision{Domain: "artisan", AccountID: c.Payable.Seller, Role: f.role, PartyKind: "PERSON", LegalEntity: f.w.LegalEntity, Currency: "NGN", RegistrationRef: "seller-verified"})
	if err != nil {
		t.Fatal(err)
	}
	if err = f.s.Verification(verifier(), f.seller.IdentityID, "supplier-kyc", "VERIFIED", c.Expires.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	f.c = c
	key := testkit.SigningKey(t, "payment-project")
	reg := serviceauth.NewRegistry()
	if err = reg.Add(platform.PaymentService, key.KID, key.PublicKey()); err != nil {
		t.Fatal(err)
	}
	verify, err := serviceauth.NewVerifier(serviceauth.VerifierConfig{Self: service, Registry: reg})
	if err != nil {
		t.Fatal(err)
	}
	signer, err := serviceauth.NewSigner(serviceauth.SignerConfig{Service: platform.PaymentService, Key: key})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, err := verify.Verify(r.Context(), strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		prefix := domainkit.OwnerPrefix
		org := ids.Nil
		if business {
			prefix = domainkit.BusinessPrefix
			org = c.Sponsor
		}
		found, ok := f.approvals.Load(r.URL.Query().Get("digest"))
		if !ok || f.revoked.Load() {
			w.WriteHeader(403)
			return
		}
		approved := found.(domainkit.ProjectCharge)
		if err != nil || p.Service != platform.PaymentService || p.Delegation.ActorDomain != c.Source || p.Delegation.ActorID != c.Actor ||
			p.Delegation.OrganizationID != org || r.Method != "GET" || r.URL.Query().Get("sponsor_id") != c.Sponsor.String() ||
			r.URL.Path != prefix+"/project-authorizations/"+c.Grant.String()+"/charges/"+approved.ID.String() {
			t.Error("project readback lost exact approval scope", err)
			w.WriteHeader(403)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": struct {
			domainkit.ProjectCharge
			AuthorizedAt time.Time `json:"authorized_at"`
		}{approved, c.Expires.Add(-time.Hour)}})
	}))
	t.Cleanup(server.Close)
	if err = f.s.ConfigureProjectSources(signer, server.URL, server.URL, server.URL); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *projectFixture) approved(t *testing.T, c domainkit.ProjectCharge) lifecycle.Quote {
	t.Helper()
	if c.ID.IsZero() {
		c.ID = ids.New()
	}
	if c.Approval.IsZero() {
		c.Approval = ids.New()
	}
	c.Digest = c.ComputeDigest()
	if !c.Valid(time.Now()) {
		t.Fatal("invalid fixture charge")
	}
	f.approvals.Store(c.Digest, c)
	q := lifecycle.Quote{Project: &c, ID: c.ID, Domain: string(c.Source), PayerType: "OWNER", PayerWalletID: c.PayerWallet, PayerConsentRef: c.ConsentRef(), LegalPartyRef: string(c.Source) + ":" + c.Sponsor.String(), BusinessRef: c.BusinessRef(), QuoteVersion: c.Digest, AgreementRef: c.Payable.Reference.String(), AgreementVersion: c.Payable.EvidenceDigest, PolicyID: c.Policy, Jurisdiction: "NG", Currency: "NGN", Schedule: "ONE_TIME", AmountMinor: c.Amount, ExpiresAt: &c.Expires}
	if c.Source == platform.DomainBusinessOperations {
		q.PayerType = "BUSINESS"
	}
	line := lifecycle.Component{Ref: "item", Kind: f.component, AmountMinor: c.Amount - c.Tax, FeeMinor: c.Fee, PayerRef: q.LegalPartyRef, Recurrence: "ONE_TIME"}
	if c.Phase == "DEPOSIT" {
		line.Kind, line.Recurrence = "DEPOSIT", "REFUNDABLE_DEPOSIT"
	} else {
		if f.component == "GOODS" {
			line.Category = c.Payable.Category
		}
		if c.Mode == domainkit.ProjectInApp {
			a := lifecycle.Authority{ID: c.ID, Domain: "artisan", Role: f.role, BusinessRef: q.BusinessRef, WalletID: &f.seller.WalletID, LegalPartyRef: "artisan:" + f.c.Payable.Seller.String(), Currency: c.Payable.Currency, LegalEntity: f.seller.LegalEntity, Components: []string{f.component}, EvidenceRef: "fixture-verification", MandateRef: c.Digest, MaxMinor: c.Amount - c.Tax - c.Fee, ExpiresAt: c.Expires.Add(time.Hour)}
			if _, err := f.l.PutAuthority(ctx(platform.ArtisanService, platform.DomainArtisan, f.c.Payable.Seller), a); err != nil {
				t.Fatal(err)
			}
			line.Beneficiary = &c.ID
		}
	}
	q.Components = []lifecycle.Component{line}
	if c.Tax > 0 {
		q.Components = append(q.Components, lifecycle.Component{Ref: "tax", Kind: "TAX", AmountMinor: c.Tax, TaxBaseRef: "item", PayerRef: q.LegalPartyRef, Recurrence: "TAX"})
	}
	return q
}

func (f *projectFixture) intentFor(q lifecycle.Quote) finance.IntentInput {
	return finance.IntentInput{LockedQuoteID: &q.ID, WalletID: q.PayerWalletID, AmountMinor: q.AmountMinor, Currency: q.Currency, Country: q.Jurisdiction, Category: f.policy.Key, EvidenceRef: q.QuoteVersion, PolicyVersion: f.policy.Version, Email: "payer@example.invalid"}
}

func projectDenied(t *testing.T, err error, code string) {
	t.Helper()
	if err == nil || !strings.HasPrefix(err.Error(), code+":") {
		t.Fatalf("expected %s, got %v", code, err)
	}
}

func TestProjectChargeSettlement(t *testing.T) {
	for _, trade := range []bool{false, true} {
		name := "owner-material"
		if trade {
			name = "business-trade"
		}
		t.Run(name, func(t *testing.T) {
			f := newProjectFixture(t, trade, trade, true)
			c := f.c
			c.Phase, c.Amount, c.Tax, c.Fee = "MILESTONE", 11000, 1000, 500
			c.Payable.ReceiptDigest = strings.Repeat("c", 64)
			q := f.approved(t, c)
			wrong := c
			if trade {
				wrong.Sponsor = ids.New()
			} else {
				wrong.Actor = ids.New()
			}
			_, err := f.l.LockQuote(projectContext(wrong), q, "wrong")
			projectDenied(t, err, "PROJECT_PAYER_SCOPE_REQUIRED")
			// Even a separately signed source approval cannot repurpose an
			// authority issued by a different seller.
			differentSeller := c
			differentSeller.Payable.Seller = ids.New()
			_, err = f.l.LockQuote(f.user, f.approved(t, differentSeller), "swapped-seller")
			projectDenied(t, err, "COMMERCE_ENTITLEMENT_MISMATCH")
			altered := q
			modified := *q.Project
			modified.Mode = domainkit.ProjectExternal
			altered.Project = &modified
			_, err = f.l.LockQuote(f.user, altered, "rail-switch")
			projectDenied(t, err, "PROJECT_CHARGE_CHANGED")
			altered = q
			altered.PayerConsentRef = "approved:" + ids.New().String()
			_, err = f.l.LockQuote(f.user, altered, "wrong-consent")
			projectDenied(t, err, "PROJECT_CHARGE_SCOPE_REQUIRED")
			altered = q
			altered.Project = nil
			_, err = f.l.LockQuote(f.user, altered, "no-scope")
			projectDenied(t, err, "PROJECT_CHARGE_SCOPE_REQUIRED")
			if _, err = f.l.LockQuote(f.user, q, "lock"); err != nil {
				t.Fatal(err)
			}
			if _, err = f.l.LockQuote(f.user, q, "lock"); err != nil {
				t.Fatal("lock replay", err)
			}
			_, err = f.l.LockQuote(f.user, q, "other-key")
			projectDenied(t, err, "PROJECT_CHARGE_ALREADY_RESERVED")
			_, err = f.l.Receipt(projectContext(wrong), q.ID)
			projectDenied(t, err, "PROJECT_PAYER_SCOPE_REQUIRED")
			f.revoked.Store(true)
			_, err = f.s.CreateIntent(f.user, f.intentFor(q), "revoked")
			projectDenied(t, err, "PROJECT_APPROVAL_REQUIRED")
			f.revoked.Store(false)
			f.intent = collectLockedQuote(t, f.lifeFixture, q, f.policy, "collect")
			_, err = f.s.CreateIntent(f.user, f.intentFor(q), "duplicate")
			projectDenied(t, err, "PROJECT_CHARGE_ALREADY_RESERVED")
			a, err := f.l.Allocate(f.user, lifecycle.AllocationInput{IntentID: f.intent.ID, Version: 1, Lines: []lifecycle.LineInput{{AuthorityID: q.ID, ComponentRef: "item", Kind: "BENEFICIARY", AmountMinor: 9500, Currency: "NGN"}}})
			if err != nil {
				t.Fatal(err)
			}
			if len(a.Lines) != 3 || a.Lines[0].State != "PROTECTED" || a.Lines[1].Kind != "PLATFORM" || a.Lines[2].Kind != "TAX" {
				t.Fatal("missing protected fee/tax split")
			}
			ev := lifecycle.Evidence{ID: ids.New(), LineID: a.Lines[0].ID, Condition: "ACCEPTANCE", Reference: c.Payable.ReceiptDigest, Version: q.QuoteVersion, PolicyVersion: f.policy.Version, ExpiresAt: c.Expires}
			bogus := ev
			bogus.Reference = strings.Repeat("d", 64)
			projectDenied(t, f.l.SubmitEvidence(f.user, bogus), "PROJECT_RELEASE_EVIDENCE_REQUIRED")
			if err = f.l.SubmitEvidence(f.user, ev); err != nil {
				t.Fatal(err)
			}
			release := lifecycle.Release{LineID: ev.LineID, AmountMinor: 4500, PolicyVersion: f.policy.Version, EvidenceIDs: []ids.ID{ev.ID}}
			_, err = f.l.Release(f.user, release, "early")
			projectDenied(t, err, "UNFUNDED_RELEASE")
			f.p.charge, _ = f.fake.VerifyCharge(system(), f.intent.Reference)
			f.fund(t)
			journal, err := f.l.Release(f.user, release, "first")
			if err != nil {
				t.Fatal(err)
			}
			if replay, e := f.l.Release(f.user, release, "first"); e != nil || replay != journal {
				t.Fatal("release replay", e)
			}
			release.AmountMinor = 5000
			if _, err = f.l.Release(f.user, release, "balance"); err != nil {
				t.Fatal(err)
			}
			if receipt, e := f.l.Receipt(f.user, q.ID); e != nil || !receipt.FundingConfirmed || receipt.SettlementState != "SETTLED" || len(receipt.Allocations) != 1 || receipt.Allocations[0].Lines[0].ReleasedMinor != 9500 {
				t.Fatal("settlement mismatch", e)
			}
		})
	}
}

func TestProjectChargeInstallmentCap(t *testing.T) {
	f := newProjectFixture(t, true, false, false)
	c := f.c
	c.Phase, c.Amount = "INSTALLMENT", 12000
	first := f.approved(t, c)
	other := f.approved(t, c)
	start := make(chan struct{})
	result := make(chan error, 2)
	for _, q := range []lifecycle.Quote{first, other} {
		go func() {
			<-start
			_, err := f.l.LockQuote(f.user, q, q.ID.String())
			result <- err
		}()
	}
	close(start)
	a, b := <-result, <-result
	if a == nil {
		a, b = b, a
	}
	if b != nil {
		t.Fatal("no successful reservation", b)
	}
	projectDenied(t, a, "PROJECT_PAYABLE_LIMIT")
	c.Amount = 8000
	var consumed ids.ID
	if err := f.db.Pool.QueryRow(system(), `SELECT approval_id FROM project_charge_bindings`).Scan(&consumed); err != nil {
		t.Fatal(err)
	}
	reused := c
	reused.Approval = consumed
	_, err := f.l.LockQuote(f.user, f.approved(t, reused), "reused")
	projectDenied(t, err, "PROJECT_APPROVAL_CONSUMED")
	altered := c
	altered.Property = ids.New()
	_, err = f.l.LockQuote(f.user, f.approved(t, altered), "different-property")
	projectDenied(t, err, "PROJECT_PAYABLE_LIMIT")
	c.Phase = "FINAL"
	c.HandoverDigest = strings.Repeat("d", 64)
	c.Payable.ReceiptDigest = strings.Repeat("c", 64)
	for _, mode := range []string{domainkit.ProjectInApp, domainkit.ProjectExternal} {
		partial := c
		partial.Mode = mode
		partial.Amount--
		_, err = f.l.LockQuote(f.user, f.approved(t, partial), "partial-final-"+mode)
		projectDenied(t, err, "PROJECT_PAYABLE_LIMIT")
	}
	if _, err = f.l.LockQuote(f.user, f.approved(t, c), "balance"); err != nil {
		t.Fatal(err)
	}
	var count, total int64
	if err = f.db.Pool.QueryRow(system(), `SELECT count(*),sum(amount_minor) FROM project_charge_bindings`).Scan(&count, &total); err != nil || count != 2 || total != 20000 {
		t.Fatal(count, total, err)
	}
}

func TestProjectDepositProtectedOriginalRefund(t *testing.T) {
	exerciseProjectDepositRefund(t, false)
}
func TestProjectSignedCaseAndRefundIsolation(t *testing.T) {
	exerciseProjectDepositRefund(t, true)
}

func exerciseProjectDepositRefund(t *testing.T, business bool) {
	f := newProjectFixture(t, business, false, false)
	c := f.c
	c.Phase, c.Amount = "DEPOSIT", 10000
	q := f.approved(t, c)
	f.quote = q
	f.intent = collectQuote(t, f.lifeFixture, q, f.policy, "deposit")
	f.p.charge, _ = f.fake.VerifyCharge(system(), f.intent.Reference)
	forged := lifecycle.AllocationInput{IntentID: f.intent.ID, Version: 1, Lines: []lifecycle.LineInput{{AuthorityID: ids.New(), Kind: "DEPOSIT", AmountMinor: 10000, Currency: "NGN", ComponentRef: "item"}}}
	_, err := f.l.Allocate(f.user, forged)
	projectDenied(t, err, "COMMISSION_IS_POLICY_DEFINED")
	a, err := f.l.Allocate(f.user, lifecycle.AllocationInput{IntentID: f.intent.ID, Version: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Lines) != 1 || a.Lines[0].Kind != "DEPOSIT" || a.Lines[0].State != "PROTECTED" || a.Lines[0].WalletID == nil || *a.Lines[0].WalletID != c.PayerWallet {
		t.Fatal("deposit not segregated")
	}
	f.fund(t)
	line := a.Lines[0].ID
	_, err = f.l.Release(f.user, lifecycle.Release{LineID: line, AmountMinor: 1, PolicyVersion: f.policy.Version}, "as-income")
	projectDenied(t, err, "ALLOCATION_NOT_RELEASE_ELIGIBLE")
	var ev ids.ID
	if business {
		pack := remedyPack(f.policy.ID)
		pack.EvidenceServices = []string{string(platform.BusinessOperationsService)}
		if err = f.l.PutRemedyPolicy(admin(), pack); err != nil {
			t.Fatal(err)
		}
		ev = ids.New()
		err = f.l.PutRemedyEvidence(f.user, lifecycle.RemedyEvidence{ID: ev, BusinessRef: q.BusinessRef, Reference: "inspection", Version: "v1", ActorRef: "inspector", HashRef: "sha256:fixture", ObservedAt: time.Now().Add(-time.Minute), ExpiresAt: time.Now().Add(time.Hour)})
		if err != nil {
			t.Fatal(err)
		}
	} else {
		ev = f.remedy(t)
	}
	d, err := f.l.RegisterDeposit(f.user, lifecycle.Deposit{ID: ids.New(), LineID: line, Type: "POLICY_REFUNDABLE_RESERVE", CustodyRef: "fixture-only", IngressRef: f.intent.Reference, InspectionIDs: []ids.ID{ev}})
	if err != nil {
		t.Fatal(err)
	}
	claim, err := f.l.OpenCase(f.user, lifecycle.CaseRequest{ID: ids.New(), LineID: line, DepositID: &d.ID, Kind: "DEPOSIT_CLAIM", AmountMinor: 4000, ClaimantRef: "payer", RespondentRef: "vendor", AuthorityRef: "review", ReasonRef: "unused", EvidenceIDs: []ids.ID{ev}}, "return")
	if err != nil {
		t.Fatal(err)
	}
	f.decide(t, claim, ev)
	refund := lifecycle.RefundRequest{LineID: line, CaseID: claim.ID, AmountMinor: 4000, Strategy: "WALLET_CREDIT", AuthorityRef: "approved-return", EvidenceIDs: []ids.ID{ev}, Approvers: []string{"fixture-a", "fixture-b"}}
	_, err = f.l.RequestRefund(admin(), refund, "wrong-rail")
	projectDenied(t, err, "PROJECT_DEPOSIT_ORIGINAL_RAIL_REQUIRED")
	refund.Strategy = "ORIGINAL_INSTRUMENT"
	r, err := f.l.RequestRefund(admin(), refund, "return")
	if err != nil {
		t.Fatal(err)
	}
	if r.OriginalReference != f.intent.Reference {
		t.Fatal("refund rail changed")
	}
	verifyProjectCaseAccess(t, f, d, claim, r)
	if _, err = f.l.SubmitRefund(admin(), r.ID); err != nil {
		t.Fatal(err)
	}
	f.p.mu.Lock()
	v := f.p.refunds[r.AttemptReference]
	v.State = "CONFIRMED_REFUNDED"
	f.p.refunds[r.AttemptReference] = v
	f.p.mu.Unlock()
	if _, err = f.l.ResolveRefund(system(), r.ID); err != nil {
		t.Fatal(err)
	}
	receipt, err := f.l.Receipt(f.user, q.ID)
	if err != nil || receipt.RefundedMinor != 4000 || receipt.RefundPendingMinor != 0 {
		t.Fatal("refund not reflected", err)
	}
	var protected int64
	if err = f.db.Pool.QueryRow(system(), `SELECT coalesce(sum(balance_minor),0) FROM account_balances WHERE kind='DEPOSIT'`).Scan(&protected); err != nil || protected != 6000 {
		t.Fatal(protected, err)
	}
}

type projectStatementFixture struct{ statement finance.ProjectStatement }

func (s *projectStatementFixture) ReadProjectSettlement(_ context.Context, ref string) (finance.ProjectStatement, error) {
	if ref != s.statement.Reference {
		return finance.ProjectStatement{}, core.Fail(404, "UNKNOWN_SETTLEMENT")
	}
	return s.statement, nil
}
func TestProjectVerifiedExternalOnly(t *testing.T) {
	f := newProjectFixture(t, false, false, false)
	c := f.c
	c.Phase, c.Amount, c.Mode = "INSTALLMENT", 5000, domainkit.ProjectExternal
	q := f.approved(t, c)
	if _, err := f.l.LockQuote(f.user, q, "external"); err != nil {
		t.Fatal(err)
	}
	_, err := f.s.CreateIntent(f.user, f.intentFor(q), "must-not-collect")
	projectDenied(t, err, "PROJECT_IN_APP_APPROVAL_REQUIRED")
	request := finance.ExternalProjectRequest{Quote: q.ID, Provider: f.cfg.ID, Reference: "test-institution-456"}
	key := "project-external:" + q.ID.String()
	_, err = f.s.RecordExternalProject(f.user, request, key)
	projectDenied(t, err, "EXTERNAL_PROJECT_RECEIPT_UNAVAILABLE")
	reader := &projectStatementFixture{statement: finance.ProjectStatement{Charge: *q.Project, Reference: request.Reference, Provider: f.cfg.ID, State: "SETTLED", SettledAt: time.Now(), Direct: true, Final: true, PayerVerified: true}}
	cfg := f.cfg
	cfg.Capabilities = append(cfg.Capabilities, "PROJECT_SETTLEMENT_READBACK")
	if err = f.s.Register(system(), cfg, finance.Adapter{Projects: reader, Collection: f.fake, DVA: f.fake, Settlement: f.p, Payout: f.p, Refund: f.p, Reversal: f.p}); err != nil {
		t.Fatal(err)
	}
	_, err = f.s.RecordExternalProject(f.user, request, key)
	projectDenied(t, err, "EXTERNAL_PROJECT_RECEIPT_MISMATCH")
	reader.statement.BeneficiaryVerified = true
	reader.statement.SettledAt = c.Expires.Add(-2 * time.Hour)
	_, err = f.s.RecordExternalProject(f.user, request, key)
	projectDenied(t, err, "EXTERNAL_PROJECT_RECEIPT_MISMATCH")
	// An approved transfer may precede the record-only quote lock.
	reader.statement.SettledAt = c.Expires.Add(-time.Hour)
	reader.statement.Charge.Payable.Workspace = ids.New()
	_, err = f.s.RecordExternalProject(f.user, request, key)
	projectDenied(t, err, "EXTERNAL_PROJECT_RECEIPT_MISMATCH")
	reader.statement.Charge = *q.Project
	out, err := f.s.RecordExternalProject(f.user, request, key)
	if err != nil || out.State != "SETTLED_EXTERNALLY" || out.Amount != c.Amount || out.Digest != q.Project.Digest {
		t.Fatal("missing external proof", err)
	}
	receipt, err := f.l.Receipt(f.user, q.ID)
	if err != nil || receipt.External == nil || *receipt.External != out || receipt.IntentID != nil || receipt.CollectionState != "NOT_INITIATED" || receipt.SettlementState != "PENDING" || receipt.FundingConfirmed || len(receipt.Allocations) > 0 {
		t.Fatal("external receipt crossed into platform funds", err)
	}
	replay, err := f.s.RecordExternalProject(f.user, request, key)
	if err != nil || out.ID != replay.ID {
		t.Fatal("external replay", err)
	}
	next := f.approved(t, c)
	if _, err = f.l.LockQuote(f.user, next, "second-external"); err != nil {
		t.Fatal(err)
	}
	reader.statement.Charge = *next.Project
	reader.statement.SettledAt = time.Now()
	request.Quote = next.ID
	_, err = f.s.RecordExternalProject(f.user, request, "project-external:"+next.ID.String())
	projectDenied(t, err, "EXTERNAL_PROJECT_RECEIPT_MISMATCH")
	// A verified direct statement and a second reserved charge leave
	// exactly 10000 available for this final external payment.
	final := c
	final.Phase = "FINAL"
	final.Payable.ReceiptDigest = strings.Repeat("c", 64)
	final.HandoverDigest = strings.Repeat("d", 64)
	final.Amount = 10000
	if _, e := f.l.LockQuote(f.user, f.approved(t, final), "final-external"); e != nil {
		t.Fatal(e)
	}
	var records, collections int
	err = f.db.Pool.QueryRow(system(), `SELECT (SELECT count(*) FROM project_external_records),(SELECT count(*) FROM payment_intents i JOIN project_charge_bindings b ON b.quote_id=i.locked_quote_id)`).Scan(&records, &collections)
	if err != nil || records != 1 || collections != 0 {
		t.Fatal("external recording changed collections", records, collections, err)
	}
}

func TestProjectSignedCompanyIntentConcurrency(t *testing.T) {
	f := newProjectFixture(t, true, false, false)
	c := f.c
	c.Phase, c.Amount = "INSTALLMENT", 5000
	q := f.approved(t, c)
	reg := serviceauth.NewRegistry()
	source := platform.BusinessOperationsService
	k := testkit.SigningKey(t, "approved-company")
	if err := reg.Add(source, k.KID, k.PublicKey()); err != nil {
		t.Fatal(err)
	}
	signer, err := serviceauth.NewSigner(serviceauth.SignerConfig{Service: source, Key: k})
	if err != nil {
		t.Fatal(err)
	}
	verifier, err := serviceauth.NewVerifier(serviceauth.VerifierConfig{Self: platform.PaymentService, Registry: reg})
	if err != nil {
		t.Fatal(err)
	}
	router := phttp.NewRouter(phttp.Config{Service: f.s, Verifier: verifier, Logger: f.s.Log, Health: health.New("payment-service", "test", time.Second)})
	post := func(org ids.ID, route, key string, body any) int {
		data, e := json.Marshal(body)
		if e != nil {
			t.Error(e)
			return 0
		}
		token, e := signer.TokenFor(string(platform.PaymentService), serviceauth.Delegation{ActorDomain: c.Source, ActorID: c.Actor, OrganizationID: org})
		if e != nil {
			t.Error(e)
			return 0
		}
		r := httptest.NewRequest(http.MethodPost, "/internal/v1/"+route, bytes.NewReader(data))
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Idempotency-Key", key)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w.Code
	}
	if code := post(c.Sponsor, "locked-quotes", "lock", q); code != 200 {
		t.Fatal("signed lock", code)
	}
	input := f.intentFor(q)
	if code := post(ids.New(), "payment-intents", "cross-company", input); code != 403 {
		t.Fatal("cross-company intent", code)
	}
	var identity ids.ID
	if err = f.db.Pool.QueryRow(system(), `SELECT identity_id FROM wallets WHERE wallet_id=$1`, q.PayerWalletID).Scan(&identity); err != nil {
		t.Fatal(err)
	}
	if err = f.s.Verification(ctx(platform.VerificationService, "", ids.Nil), identity, "sponsor-revoked", "REVOKED", c.Expires.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if code := post(c.Sponsor, "payment-intents", "unverified", input); code != 403 {
		t.Fatal("unverified sponsor", code)
	}
	if err = f.s.Verification(ctx(platform.VerificationService, "", ids.Nil), identity, "sponsor-verified-again", "VERIFIED", c.Expires.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	result := make(chan int, 2)
	for _, key := range []string{"a", "b"} {
		go func() {
			<-start
			result <- post(c.Sponsor, "payment-intents", key, input)
		}()
	}
	close(start)
	a, b := <-result, <-result
	if a > b {
		a, b = b, a
	}
	if a != 200 || b != 409 {
		t.Fatal("signed payment race", a, b)
	}
	var count int
	if err = f.db.Pool.QueryRow(system(), `SELECT count(*) FROM payment_intents WHERE locked_quote_id=$1`, q.ID).Scan(&count); err != nil || count != 1 {
		t.Fatal(count, err)
	}
}

func verifyProjectCaseAccess(t *testing.T, f *projectFixture, d lifecycle.Deposit, c lifecycle.FinancialCase, refund lifecycle.RefundAttempt) {
	t.Helper()
	authority, err := core.Caller(f.user)
	if err != nil {
		t.Fatal(err)
	}
	reg := serviceauth.NewRegistry()
	k := testkit.SigningKey(t, "case-source")
	if err = reg.Add(authority.Service, k.KID, k.PublicKey()); err != nil {
		t.Fatal(err)
	}
	signer, err := serviceauth.NewSigner(serviceauth.SignerConfig{Service: authority.Service, Key: k})
	if err != nil {
		t.Fatal(err)
	}
	verifier, err := serviceauth.NewVerifier(serviceauth.VerifierConfig{Self: platform.PaymentService, Registry: reg})
	if err != nil {
		t.Fatal(err)
	}
	router := phttp.NewRouter(phttp.Config{Service: f.s, Verifier: verifier, Logger: f.s.Log, Health: health.New("payment-service", "test", time.Second)})
	check := func(actor, org ids.ID, want int) {
		t.Helper()
		for _, path := range []string{"refundable-deposits/" + d.ID.String(), "financial-cases/" + c.ID.String(), "financial-cases/" + c.ID.String() + "/facts", "refunds/" + refund.ID.String(), "financial-cases"} {
			token, e := signer.TokenFor(string(platform.PaymentService), serviceauth.Delegation{ActorDomain: f.c.Source, ActorID: actor, OrganizationID: org})
			if e != nil {
				t.Fatal(e)
			}
			method := http.MethodGet
			var data []byte
			if path == "financial-cases" {
				// Replay the exact original deposit claim. The caller must be checked
				// before resolving its durable idempotency key.
				method = http.MethodPost
				data, e = json.Marshal(c.CaseRequest)
				if e != nil {
					t.Fatal(e)
				}
			}
			req := httptest.NewRequest(method, "/internal/v1/"+path, bytes.NewReader(data))
			req.Header.Set("Authorization", "Bearer "+token)
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Idempotency-Key", "return")
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			if w.Code != want {
				t.Fatalf("%s %s expected %d got %d", method, path, want, w.Code)
			}
		}
	}
	check(f.c.Actor, authority.Delegation.OrganizationID, http.StatusOK)
	check(f.c.Actor, ids.New(), http.StatusForbidden)
	check(ids.New(), authority.Delegation.OrganizationID, http.StatusForbidden)
	if f.c.Source == platform.DomainBusinessOperations {
		check(f.c.Actor, ids.Nil, http.StatusForbidden)
		// A corporate wallet is bound to the sponsor, not the human actor.
		// A caller cannot present the company ID as that actor.
		check(f.c.Sponsor, ids.New(), http.StatusForbidden)
		check(f.c.Sponsor, f.c.Sponsor, http.StatusForbidden)
	}
	for _, privileged := range []context.Context{admin(), system()} {
		if _, err = f.l.Case(privileged, c.ID); err != nil {
			t.Fatal(err)
		}
		if _, err = f.l.Refund(privileged, refund.ID); err != nil {
			t.Fatal(err)
		}
	}
}
