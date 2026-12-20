package integration

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	businesshttp "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/business-operations-service/internal/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/business-operations-service/internal/integrations/manager"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/business-operations-service/internal/integrations/payment"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// feePayment stands in for payment-service in the manager fee flow.
type feePayment struct {
	mu          sync.Mutex
	intentState string
	quotes      []payment.Quote
	authorities []payment.FeeAuthority
	lines       []payment.FeeLine
	evidence    []string
	released    int64
	walletOrgs  []ids.ID
}

func (f *feePayment) EnsureOrganisationWallet(_ context.Context, org ids.ID, currency, entity string) (payment.OrganisationWallet, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.walletOrgs = append(f.walletOrgs, org)
	return payment.OrganisationWallet{WalletID: ids.New(), Currency: currency, LegalEntity: entity, State: "ACTIVE"}, nil
}

func (f *feePayment) Policy(context.Context, ids.ID) (payment.Policy, error) {
	return payment.Policy{}, nil
}
func (f *feePayment) Receipt(context.Context, ids.ID) (payment.Receipt, error) {
	return payment.Receipt{}, nil
}
func (f *feePayment) Lock(_ context.Context, q payment.Quote, _ string) (payment.Quote, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.quotes = append(f.quotes, q)
	return q, nil
}
func (f *feePayment) Collect(_ context.Context, in payment.IntentInput, _ string) (payment.Intent, error) {
	url := "https://checkout.paystack.test/ref-1"
	return payment.Intent{ID: ids.New(), WalletID: in.WalletID, AmountMinor: in.AmountMinor, Currency: in.Currency, State: "PENDING", CheckoutURL: &url}, nil
}
func (f *feePayment) Intent(_ context.Context, id ids.ID) (payment.Intent, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return payment.Intent{ID: id, State: f.intentState}, nil
}
func (f *feePayment) ResolveFeePolicy(_ context.Context, jurisdiction, currency string, _ time.Time) (payment.FeePolicy, error) {
	return payment.FeePolicy{ID: ids.New(), Key: "MANAGER_FEE", Version: "v1", Jurisdiction: jurisdiction, Currency: currency, Schedules: []string{"ONE_TIME"}, CommissionBPS: 1000}, nil
}
func (f *feePayment) PutFeeAuthority(_ context.Context, a payment.FeeAuthority, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.authorities = append(f.authorities, a)
	return nil
}
func (f *feePayment) AllocateFee(_ context.Context, _ ids.ID, lines []payment.FeeLine, _ string) (payment.FeeAllocation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := payment.FeeAllocation{ID: ids.New()}
	for _, l := range lines {
		l.ID = ids.New()
		out.Lines = append(out.Lines, l)
		f.lines = append(f.lines, l)
	}
	return out, nil
}
func (f *feePayment) SubmitFeeEvidence(_ context.Context, _ ids.ID, condition, _, _ string) (ids.ID, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.evidence = append(f.evidence, condition)
	return ids.New(), nil
}
func (f *feePayment) ReleaseFee(_ context.Context, _ ids.ID, amount int64, _ string, _ []ids.ID, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.released += amount
	return nil
}

// TestBusinessPaysManagerFeesAndRatesTheManager covers the Business half of
// PM-11 and S14-04/05: the organisation reads the fees of its manager
// agreement and the invoice of one fee; finance:write with recent MFA pays it
// (quote locked for the organisation's wallet under the MANAGER_FEE policy,
// payer BUSINESS, collection started, PM told); the worker waits for the
// verified collection, issues the manager's authority for the canonical
// assignment, allocates the manager's share net of the policy commission,
// releases on MANDATE/FEE_AGREEMENT/SERVICE_PERIOD evidence and asks PM to
// read back; another organisation is refused; the organisation disputes a
// fee, rates and complains about the manager of its activated assignment.
func TestBusinessPaysManagerFeesAndRatesTheManager(t *testing.T) {
	a := newAnnexD(t)
	c := a.commercialHarness
	pm := newPMFake()
	pay := &feePayment{intentState: "PENDING"}
	c.domain.Managers = pm
	c.domain.Payment = pay
	outsider := c.user()
	c.secure(outsider)

	quote := commercialData[manager.Quote](t, c.must(c.owner, "POST", "/manager-quotes", businesshttp.ManagerQuoteCommand{ProfileID: ids.New(), PriceBookID: ids.New(), BillingStart: "2026-12-01", TermMonths: 12,
		Properties: []businesshttp.ManagerQuoteProperty{{PropertyID: c.property.ID, PropertyCategory: "HOSPITALITY", RegionCode: "NG-LA"}}}, 201))
	appt := commercialData[manager.Appointment](t, c.must(c.owner, "POST", "/manager-appointments", businesshttp.ManagerAppointmentCommand{QuoteID: quote.ID}, 201))
	agreement := pm.managerSigns(appt.ID)
	res := commercialData[businesshttp.ManagerAgreementAccepted](t, c.must(c.owner, "POST", "/manager-agreements/"+agreement.String()+"/accept", businesshttp.ManagerAgreementAccept{Digest: pm.agreement.Digest}, 200))
	assignment := res.Assignments[0]

	// Before activation the relationship cannot be rated.
	c.must(c.owner, "POST", "/manager-assignments/"+assignment.String()+"/rating", businesshttp.ManagerRating{Score: 4}, 422)
	rec := commercialData[businesshttp.OpsRecordDetail](t, c.must(c.owner, "GET", "/manager-assignments/"+assignment.String(), nil, 200)).Record
	approval := c.approval("EXTERNAL_MANAGER_ACCESS", "approvals:decide", "", nil, "", map[string]any{"domain": "manager_assignment", "record_id": rec.ID, "action": "ACTIVATE", "version": rec.Version})
	opsMove(c, c.owner, "/manager-assignments", rec, businesshttp.OpsRecordTransition{Action: "ACTIVATE", ApprovalID: approval, EvidenceRefs: evidence()}, 200)

	obligation, wallet, account := ids.New(), ids.New(), ids.New()
	invoice := map[string]any{"obligation": map[string]any{"id": obligation, "agreement_id": agreement, "agreement_version_id": ids.New(), "charge_type": "MANAGEMENT_FEE",
		"period_start": "2026-12-01", "period_end": "2027-01-01", "currency": "NGN", "amount_minor": 5000001, "state": "DUE"},
		"component_ref": "manager_fee:" + obligation.String(), "beneficiary": map[string]any{"role": "MANAGER", "account_id": account, "wallet_id": wallet}, "payable": true}
	raw, _ := json.Marshal(invoice)
	pm.mu.Lock()
	pm.fees = map[string]json.RawMessage{"/" + obligation.String(): raw, "": json.RawMessage(`{"items":[]}`)}
	pm.mu.Unlock()

	c.must(c.owner, "GET", "/manager-agreements/"+agreement.String()+"/fees", nil, 200)
	got := commercialData[map[string]any](t, c.must(c.owner, "GET", "/manager-fees/"+obligation.String(), nil, 200))
	if got["payable"] != true || got["payments"] == nil {
		t.Fatalf("invoice %v", got)
	}
	pw := commercialData[map[string]any](t, c.must(c.owner, "POST", "/manager-fees/payer-wallet", businesshttp.ManagerFeePayerWallet{Currency: "NGN"}, 200))
	if pw["legal_party_reference"] != "business-operations:"+c.owner.registered.OrganisationID.String() || len(pay.walletOrgs) != 1 || pay.walletOrgs[0] != c.owner.registered.OrganisationID {
		t.Fatalf("organisation payer wallet %v %v", pw, pay.walletOrgs)
	}
	if st, _ := c.call(outsider, "POST", "/manager-fees/payer-wallet", businesshttp.ManagerFeePayerWallet{Currency: "USD"}, nil); st != 400 {
		t.Fatalf("payer wallet currency: %d", st)
	}
	checkout := businesshttp.ManagerFeeCheckout{PayerWalletID: ids.New(), LegalPartyReference: "business-operations:org-legal-party", ConsentReference: "board-resolution-2026-12", Email: "finance@example.com", Reason: "December management fee"}
	if st, _ := c.call(outsider, "POST", "/manager-fees/"+obligation.String()+"/checkout", checkout, nil); st != 403 && st != 404 {
		t.Fatalf("another organisation paid my manager fee: %d", st)
	}
	paid := commercialData[map[string]any](t, c.must(c.owner, "POST", "/manager-fees/"+obligation.String()+"/checkout", checkout, 200))
	if paid["state"] != "CHECKOUT_PENDING" || !strings.HasPrefix(paid["checkout_url"].(string), "https://checkout.paystack.test/") {
		t.Fatalf("checkout %v", paid)
	}
	q := pay.quotes[0]
	if q.PayerType != "BUSINESS" || q.Domain != "business-operations" || q.AmountMinor != 5000001 || q.Components[0].Kind != "MANAGER_FEE" || q.Components[0].Ref != "manager_fee:"+obligation.String() {
		t.Fatalf("locked quote %+v", q)
	}
	collected := false
	for _, call := range pm.feeCalls {
		if strings.HasPrefix(call, "POST /"+obligation.String()+"/collection ") && strings.HasSuffix(call, c.owner.registered.OrganisationID.String()) {
			collected = true
		}
	}
	if !collected {
		t.Fatalf("PM was not told about the collection for this organisation: %v", pm.feeCalls)
	}
	// A second checkout while one is open is refused.
	c.must(c.owner, "POST", "/manager-fees/"+obligation.String()+"/checkout", checkout, 409)

	step := func() {
		t.Helper()
		if _, err := c.db.Pool.Exec(t.Context(), `UPDATE manager_fee_payments SET next_attempt_at=now()`); err != nil {
			t.Fatal(err)
		}
		if err := c.domain.ProcessManagerFeePayments(t.Context(), 10); err != nil {
			t.Fatal(err)
		}
	}
	step()
	if s := pmString(c, `SELECT state FROM manager_fee_payments WHERE obligation_id=$1`, obligation); s != "CHECKOUT_PENDING" {
		t.Fatalf("unverified collection advanced: %s", s)
	}
	pay.mu.Lock()
	pay.intentState = "VERIFIED_SUCCESS"
	pay.mu.Unlock()
	step() // COLLECTED
	step() // ALLOCATED
	if s := pmString(c, `SELECT state FROM manager_fee_payments WHERE obligation_id=$1`, obligation); s != "ALLOCATED" {
		t.Fatalf("after allocation: %s", s)
	}
	au := pay.authorities[0]
	if au.Role != "MANAGER" || au.MandateRef != assignment.String() || au.WalletID == nil || *au.WalletID != wallet || au.LegalPartyRef != "property-manager:"+account.String() || au.BusinessRef != q.BusinessRef {
		t.Fatalf("manager authority %+v", au)
	}
	if pay.lines[0].AmountMinor != 5000001-500000 || pay.lines[0].Kind != "BENEFICIARY" {
		t.Fatalf("manager share %+v", pay.lines)
	}
	step() // RELEASED
	if s := pmString(c, `SELECT state FROM manager_fee_payments WHERE obligation_id=$1`, obligation); s != "RELEASED" || pay.released != 5000001-500000 || len(pay.evidence) != 3 {
		t.Fatalf("release: %s released=%d evidence=%v", s, pay.released, pay.evidence)
	}
	readbacks := 0
	for _, call := range pm.feeCalls {
		if strings.Contains(call, "/readback") {
			readbacks++
		}
	}
	if readbacks != 2 {
		t.Fatalf("PM readbacks %d (%v)", readbacks, pm.feeCalls)
	}

	// Dispute, rating and complaint go to property-manager-service.
	c.must(c.owner, "POST", "/manager-fees/"+obligation.String()+"/dispute", businesshttp.ManagerFeeDispute{Reason: "Inspection not done"}, 200)
	c.must(c.owner, "POST", "/manager-assignments/"+assignment.String()+"/rating", businesshttp.ManagerRating{Score: 9}, 400)
	c.must(c.owner, "POST", "/manager-assignments/"+assignment.String()+"/rating", businesshttp.ManagerRating{Score: 4, Comment: "Responsive"}, 201)
	c.must(c.owner, "POST", "/manager-assignments/"+assignment.String()+"/complaints", businesshttp.ManagerComplaint{Category: "CONDUCT", Description: "Missed two inspections without notice"}, 201)
	if st, _ := c.call(outsider, "POST", "/manager-assignments/"+assignment.String()+"/complaints", businesshttp.ManagerComplaint{Category: "CONDUCT", Description: "Not my assignment at all"}, nil); st < 400 {
		t.Fatalf("another organisation complained through my assignment: %d", st)
	}
	if len(pm.trust) != 2 || pm.trust[0]["kind"] != "ratings" || pm.trust[1]["kind"] != "complaints" {
		t.Fatalf("relayed to PM: %v", pm.trust)
	}

	// Manager reports: read and commented on for the organisation's property.
	c.must(c.owner, "GET", "/manager-reports?property_id="+c.property.ID.String(), nil, 200)
	c.must(c.owner, "GET", "/manager-reports/"+ids.New().String()+"?property_id="+c.property.ID.String(), nil, 200)
	c.must(c.owner, "POST", "/manager-reports/"+ids.New().String()+"/comments", businesshttp.ManagerReportComment{PropertyID: c.property.ID, Kind: "ESCALATION", Body: "Gate lock still broken"}, 201)
	c.must(c.owner, "POST", "/manager-reports/"+ids.New().String()+"/comments", businesshttp.ManagerReportComment{PropertyID: c.property.ID, Kind: "SHOUT", Body: "x"}, 400)
	if st, _ := c.call(outsider, "GET", "/manager-reports?property_id="+c.property.ID.String(), nil, nil); st < 400 {
		t.Fatal("an outsider read the organisation's manager reports")
	}
	if len(pm.reportCalls) != 3 || !strings.HasSuffix(pm.reportCalls[0], c.owner.registered.OrganisationID.String()) || !strings.HasPrefix(pm.reportCalls[2], "POST /") {
		t.Fatalf("report calls %v", pm.reportCalls)
	}
}

func pmString(c *commercialHarness, query string, args ...any) string {
	c.t.Helper()
	var s string
	if err := c.db.Pool.QueryRow(context.Background(), query, args...).Scan(&s); err != nil {
		c.t.Fatal(err)
	}
	return s
}
