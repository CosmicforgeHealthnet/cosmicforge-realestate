package integration

import (
	"strings"

	"context"
	"encoding/json"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"sync"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/app"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/fees"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/identity"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/identity/identitytest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/verification"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// fakeEarnings stands in for payment-service as the manager's financial
// authority: wallets, the beneficiary's view of allocations and payouts.
type fakeEarnings struct {
	mu          sync.Mutex
	wallets     map[ids.ID]fees.Wallet
	allocations map[ids.ID]fees.Allocation
	withdrawals []fees.Withdrawal
	attempts    []string
	payout      fees.Payout
	down        bool
}

func (f *fakeEarnings) EnsureWallet(_ context.Context, h fees.Holder, currency, _ string) (fees.Wallet, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down {
		return fees.Wallet{}, apperrors.Unavailable("down")
	}
	w, ok := f.wallets[h.ID]
	if !ok {
		w = fees.Wallet{WalletID: ids.New(), IdentityID: ids.New(), Role: h.Role(), Currency: currency, State: "ACTIVE"}
		f.wallets[h.ID] = w
	}
	return w, nil
}

func (f *fakeEarnings) Allocation(_ context.Context, _ fees.Holder, id ids.ID) (fees.Allocation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	a, ok := f.allocations[id]
	if !ok {
		return a, &httpx.RemoteError{Status: 404, Code: "ALLOCATION_NOT_FOUND"}
	}
	return a, nil
}

func (f *fakeEarnings) Balances(context.Context, fees.Holder, ids.ID) (json.RawMessage, error) {
	return json.RawMessage(`[{"kind":"AVAILABLE","amount_minor":"0"}]`), nil
}

func (f *fakeEarnings) Withdraw(_ context.Context, _ fees.Holder, in fees.Withdrawal, key string) (fees.Payout, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.attempts = append(f.attempts, key)
	if len(f.attempts) == 1 {
		return fees.Payout{}, &httpx.RemoteError{Status: 409, Code: apperrors.CodeIdempotencyInProgress}
	}
	f.withdrawals = append(f.withdrawals, in)
	f.payout = fees.Payout{ID: ids.New(), LineID: in.LineID, WalletID: in.WalletID, AmountMinor: in.AmountMinor, PayoutAccountID: in.PayoutAccountID, Currency: "NGN", State: "PROCESSING"}
	return f.payout, nil
}

func (f *fakeEarnings) Payout(_ context.Context, _ fees.Holder, id ids.ID) (fees.Payout, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.payout, nil
}

func (f *fakeEarnings) setLine(id ids.ID, state string, released int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	a := f.allocations[id]
	a.Lines[0].State, a.Lines[0].ReleasedMinor = state, released
	f.allocations[id] = a
}

// fakeAttest stands in for verification-service attestation.
type fakeAttest struct{ calls int }

func (f *fakeAttest) Attest(_ context.Context, _, _ ids.ID, _ *ids.ID, ref, _ *string) (fees.Attestation, error) {
	f.calls++
	a := fees.Attestation{State: "ATTESTED"}
	if ref != nil {
		id := ids.New()
		a.PayoutAccountID = &id
	}
	return a, nil
}

func feesKit(t *testing.T, pay fees.Payment, attest fees.Verification, revenue fees.Revenue) (*kit, *fakeVerification) {
	fake, srv := newFakeVerification(t)
	mail := &identitytest.Capture{}
	k := build(t, app.Deps{Identity: identity.Deps{Mailer: mail}, Payment: pay, FeeVerification: attest, Revenue: revenue}, mail, func(rt *domainkit.Runtime) verification.Client {
		c, err := httpx.NewClient(httpx.ClientConfig{BaseURL: srv.URL, Audience: string(platform.VerificationService), Tokens: rt.Cfg.Identity.Signer, Timeout: 5 * time.Second, MaxAttempts: 1})
		if err != nil {
			t.Fatal(err)
		}
		return c
	})
	return k, fake
}

// TestFeeCollectionFromThePayer covers the approved PM-11 design at PM: the
// payer sees a fee it cannot pay until the manager's earnings wallet is
// registered and attested; the payer's service reports the collection it
// started at payment-service and later the allocation; PM settles only from
// payment-service's own line state (collected and protected: VERIFIED;
// released: SETTLED), records the manager's net and the platform commission,
// refuses an allocation that does not credit this fee to the manager's
// wallet, and reads back until release. Overdue fees are re-announced; an
// additional service fee is payable only once the payer approves it; a failed
// collection makes a fee payable again; admin-service alone applies fee
// remedies and decides payouts, which payment-service then executes.
func TestFeeCollectionFromThePayer(t *testing.T) {
	pay := &fakeEarnings{wallets: map[ids.ID]fees.Wallet{}, allocations: map[ids.ID]fees.Allocation{}}
	attest := &fakeAttest{}
	k, fake := feesKit(t, pay, attest, nil)
	mgr, profile, book, _ := publishedManager(t, k, fake, "collect@pm.test")
	owner := ids.New()
	agID, _, _ := activeAgreement(t, k, mgr, owner, profile, book, "col", scopedProperty{ids.New(), units(3)})
	ctx := context.Background()
	sweep := func() {
		t.Helper()
		if _, err := k.RT.Pool.Exec(ctx, `UPDATE fee_obligations SET next_attempt_at=now()`); err != nil {
			t.Fatal(err)
		}
		if err := fees.New(k.RT, pay).Sweep(ctx); err != nil {
			t.Fatal(err)
		}
	}
	sweep()
	fid := k.scalar(`SELECT id::text FROM fee_obligations WHERE agreement_id=$1 AND charge_type='MANAGEMENT_FEE'`, agID).(string)
	amount := k.scalar(`SELECT amount_minor FROM fee_obligations WHERE id=$1`, fid).(int64)
	invoice := func() map[string]any {
		t.Helper()
		r := ownerCall(k, owner, "GET", "/manager-fees/"+fid, "", nil)
		if r.Status != 200 {
			t.Fatalf("invoice %d %s", r.Status, r.Raw)
		}
		return r.Data()
	}
	if inv := invoice(); inv["payable"] != false || inv["reason"] != "BENEFICIARY_NOT_VERIFIED" || inv["component_ref"] != "manager_fee:"+fid {
		t.Fatalf("payable before the wallet: %v", inv)
	}
	if r := ownerCall(k, ids.New(), "GET", "/manager-fees/"+fid, "", nil); r.Status != 404 {
		t.Fatalf("another owner reads the invoice: %d", r.Status)
	}
	if r := ownerCall(k, owner, "POST", "/manager-fees/"+fid+"/collection", "col-early", map[string]any{"intent_id": ids.New(), "quote_id": ids.New()}); r.Status != 409 {
		t.Fatalf("collection before the wallet: %d %s", r.Status, r.Raw)
	}

	// The manager registers the earnings wallet; the verified identity and a
	// provider-verified payout reference are attested.
	b := k.Actor(mgr, "PUT", "/payout-beneficiary", "ben-1", map[string]any{"currency": "NGN", "beneficiary_ref": "RCP_TEST_MGR", "jurisdiction": "NG"})
	if b.Status != 200 || b.Data()["state"] != "PAYOUT_READY" || attest.calls != 1 {
		t.Fatalf("beneficiary %d %s (attest %d)", b.Status, b.Raw, attest.calls)
	}
	wallet, _ := ids.ParseV7(b.Data()["wallet_id"].(string))
	inv := invoice()
	if inv["payable"] != true || inv["beneficiary"].(map[string]any)["wallet_id"] != wallet.String() || inv["beneficiary"].(map[string]any)["role"] != "MANAGER" {
		t.Fatalf("payable invoice %v", inv)
	}

	// The payer's service started the collection at payment-service.
	intent, quote, alloc, line := ids.New(), ids.New(), ids.New(), ids.New()
	if r := ownerCall(k, owner, "POST", "/manager-fees/"+fid+"/collection", "col-1", map[string]any{"intent_id": intent, "quote_id": quote}); r.Status != 200 || r.Data()["state"] != "COLLECTION_PENDING" {
		t.Fatalf("collection %d %s", r.Status, r.Raw)
	}
	if r := k.Actor(mgr, "POST", "/fees/"+fid+"/readback", "rb-early", nil); r.Status != 409 || errCode(r) != "NO_ALLOCATION_YET" {
		t.Fatalf("nothing to read back before the allocation: %d %s", r.Status, r.Raw)
	}
	// An allocation that does not credit this fee to the manager is refused.
	wrong := ids.New()
	pay.allocations[wrong] = fees.Allocation{ID: wrong, IntentID: intent, QuoteID: quote, Currency: "NGN", Lines: []fees.AllocationLine{{ID: ids.New(), ComponentRef: "manager_fee:" + ids.New().String(), Kind: "BENEFICIARY", AmountMinor: amount, Currency: "NGN", WalletID: &wallet, State: "PROTECTED"}}}
	if r := ownerCall(k, owner, "POST", "/manager-fees/"+fid+"/readback", "", map[string]any{"allocation_id": wrong}); r.Status != 422 {
		t.Fatalf("foreign allocation accepted: %d %s", r.Status, r.Raw)
	}
	// Collected and allocated (10% platform commission by Admin policy):
	// VERIFIED, not yet earned.
	net := amount - amount/10
	pay.allocations[alloc] = fees.Allocation{ID: alloc, IntentID: intent, QuoteID: quote, Currency: "NGN", Lines: []fees.AllocationLine{{ID: line, ComponentRef: "manager_fee:" + fid, Kind: "BENEFICIARY", AmountMinor: net, Currency: "NGN", WalletID: &wallet, State: "PROTECTED"}}}
	r := ownerCall(k, owner, "POST", "/manager-fees/"+fid+"/readback", "", map[string]any{"allocation_id": alloc})
	if r.Status != 200 || r.Data()["state"] != "VERIFIED" {
		t.Fatalf("readback %d %s", r.Status, r.Raw)
	}
	if c := k.scalar(`SELECT (collection->>'net_minor')||':'||(collection->>'commission_minor') FROM fee_obligations WHERE id=$1`, fid); c != itoa(net)+":"+itoa(amount/10) {
		t.Fatalf("net and commission %v", c)
	}
	// payment-service releases the line: the manager's readback (or the
	// sweep) settles it from the line state.
	pay.setLine(alloc, "RELEASED", net)
	if r := k.Actor(k.Account("not-mine@pm.test"), "POST", "/fees/"+fid+"/readback", "rb-x", nil); r.Status != 404 {
		t.Fatalf("another manager's fee: %d", r.Status)
	}
	if r := k.Actor(mgr, "POST", "/fees/"+fid+"/readback", "rb-1", nil); r.Status != 200 || r.Data()["state"] != "SETTLED" {
		t.Fatalf("manager readback %d %s", r.Status, r.Raw)
	}
	sweep()
	if s := k.scalar(`SELECT state FROM fee_obligations WHERE id=$1`, fid); s != "SETTLED" {
		t.Fatalf("after release: %v", s)
	}
	if e := k.Actor(mgr, "GET", "/earnings", "", nil); e.Status != 200 || len(e.Data()["fees"].([]any)) != 1 {
		t.Fatalf("earnings %d %s", e.Status, e.Raw)
	}

	// A refund is payment-service's fact: admin cannot record one that was
	// not confirmed on the manager's line.
	claim := map[string]any{"action": "RECORD_REFUND", "reason_code": "GOODWILL", "case_ref": "case-r"}
	refund := func(key string) domaintest.Response {
		return k.ServiceAs(platform.AdminService, serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: ids.New()}, "POST", "/fee-obligations/"+fid+"/remedy", key, claim)
	}
	if r := refund("rr-1"); r.Status != 409 || errCode(r) != "REFUND_NOT_CONFIRMED" {
		t.Fatalf("an unconfirmed refund was recorded: %d %s", r.Status, r.Raw)
	}

	// Payout: requested by the manager, decided by admin-service only, then
	// executed by payment-service.
	if bad := k.Actor(mgr, "GET", "/fee-statements?from=2099-01-01T00:00:00Z", "", nil); bad.Status != 400 {
		t.Fatalf("future start with default end: %d", bad.Status)
	}
	pay.setLine(alloc, "AVAILABLE", 0)
	if r := k.Actor(mgr, "POST", "/fees/"+fid+"/readback", "rb-empty", nil); r.Status != 200 {
		t.Fatalf("readback: %d", r.Status)
	}
	if r := k.Actor(mgr, "POST", "/payouts", "po-unreleased", map[string]any{"obligation_id": fid}); r.Status != 409 || errCode(r) != "NOTHING_TO_PAY_OUT" {
		t.Fatalf("unreleased fee accepted: %d %s", r.Status, errCode(r))
	}
	pay.setLine(alloc, "AVAILABLE", net)
	if r := k.Actor(mgr, "POST", "/fees/"+fid+"/readback", "rb-released", nil); r.Status != 200 {
		t.Fatalf("refresh: %d", r.Status)
	}
	for name, value := range map[string]any{"expected_currency": "USD", "expected_amount_minor": net + 1, "expected_payout_account_id": ids.New(), "expected_line_id": ids.New()} {
		r := k.Actor(mgr, "POST", "/payouts", "po-changed-"+name, map[string]any{"obligation_id": fid, name: value})
		if r.Status != 409 || errCode(r) != "PAYOUT_CHANGED" {
			t.Fatalf("expected %s check, got %d %s", name, r.Status, errCode(r))
		}
	}
	p := k.Actor(mgr, "POST", "/payouts", "po-1", map[string]any{"obligation_id": fid})
	if p.Status != 201 || p.Data()["state"] != "PENDING_APPROVAL" || p.Data()["amount_minor"].(float64) != float64(net) {
		t.Fatalf("payout request %d %s", p.Status, p.Raw)
	}
	for _, tc := range []struct {
		query string
		count int
	}{
		{"?limit=1&obligation_id=" + fid, 1}, {"?offset=1", 0}, {"?obligation_id=" + ids.New().String(), 0},
	} {
		r := k.Actor(mgr, "GET", "/payouts"+tc.query, "", nil)
		if r.Status != 200 || len(r.Items()) != tc.count || r.Data()["has_more"] != false {
			t.Fatalf("incorrect payout readback %s", r.Raw)
		}
	}
	for _, bad := range []string{"?limit=201", "?obligation_id=other", "?offset=-2", "?limit=1&limit=3"} {
		if r := k.Actor(mgr, "GET", "/payouts"+bad, "", nil); r.Status != 400 {
			t.Fatalf("expected invalid filter %s: %d", bad, r.Status)
		}
	}
	if again := k.Actor(mgr, "POST", "/payouts", "po-2", map[string]any{"obligation_id": fid}); again.Status != 409 {
		t.Fatalf("second payout of the same earnings: %d", again.Status)
	}
	pid := p.Data()["id"].(string)
	admin := func(method, path, key string, body any) int {
		return k.ServiceAs(platform.AdminService, serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: ids.New()}, method, path, key, body).Status
	}
	if s := ownerCall(k, owner, "POST", "/fee-payouts/"+pid+"/decision", "pd-o", map[string]any{"decision": "APPROVE", "approval_id": ids.New(), "reason_code": "CHECKED"}).Status; s != 403 {
		t.Fatalf("an owner decided a payout: %d", s)
	}
	if s := admin("POST", "/fee-payouts/"+pid+"/decision", "pd-1", map[string]any{"decision": "APPROVE", "approval_id": ids.New(), "reason_code": "CHECKED"}); s != 200 {
		t.Fatalf("admin approval %d", s)
	}
	destination := k.scalar(`SELECT payout_account_id::text FROM fee_beneficiaries WHERE id=(SELECT beneficiary_id FROM fee_payouts WHERE id=$1)`, pid).(string)
	state := func(want string) {
		t.Helper()
		if _, err := k.RT.Pool.Exec(ctx, `UPDATE fee_payouts SET updated_at=now()-interval '7 hours' WHERE id=$1`, pid); err != nil {
			t.Fatal(err)
		}
		sweep()
		if got := k.scalar(`SELECT state FROM fee_payouts WHERE id=$1`, pid); got != want {
			t.Fatalf("expected %s, got %v", want, got)
		}
	}
	state("PENDING_READBACK")
	if _, err := k.RT.Pool.Exec(ctx, `UPDATE fee_beneficiaries SET payout_account_id=$1 WHERE id=(SELECT beneficiary_id FROM fee_payouts WHERE id=$2)`, ids.New(), pid); err != nil {
		t.Fatal(err)
	}
	state("INITIATED")
	if len(pay.attempts) != 2 || pay.attempts[0] != "pm-payout:"+pid || pay.attempts[1] != pay.attempts[0] || pay.payout.PayoutAccountID.String() != destination {
		t.Fatal("retried with changed approval, key or destination")
	}
	pay.payout.State = "CONFIRMED_PAID"
	pay.payout.AmountMinor++
	state("PENDING_READBACK")
	pay.payout.AmountMinor--
	state("PAID")
	if s := k.scalar(`SELECT state FROM fee_payouts WHERE id=$1`, pid); s != "PAID" || len(pay.withdrawals) != 1 || pay.withdrawals[0].LineID != line {
		t.Fatalf("payout %v %+v", s, pay.withdrawals)
	}

	pay.payout.State = "PROCESSING"
	state("PAID")
	pay.payout.State = "REVERSED"
	state("REVERSED")
	if len(pay.attempts) != 2 {
		t.Fatal("readback must never issue another withdrawal")
	}

	// An additional service: payable only once the payer approves; a failed
	// collection makes it payable again; admin may waive it.
	if wrong := k.Actor(mgr, "POST", "/fees/additional-services", "wrong-version", map[string]any{"agreement_id": agID, "expected_version_id": ids.New(), "description": "Stale review", "amount_minor": 1000, "currency": "NGN"}); wrong.Status != 409 {
		t.Fatalf("stale service fee %d", wrong.Status)
	}
	current := k.scalar(`SELECT current_version_id::text FROM management_agreements WHERE id=$1`, agID)
	if wrong := k.Actor(mgr, "POST", "/fees/additional-services", "wrong-currency", map[string]any{"agreement_id": agID, "expected_version_id": current, "description": "Wrong currency", "amount_minor": 1000, "currency": "EUR"}); wrong.Status != 409 {
		t.Fatalf("mismatched service fee %d", wrong.Status)
	}
	if wrong := k.Actor(mgr, "POST", "/fees/additional-services", "wrong-currency-no-version", map[string]any{"agreement_id": agID, "description": "No version", "amount_minor": 1000, "currency": "EUR"}); wrong.Status != 409 {
		t.Fatalf("unversioned cross-currency fee %d", wrong.Status)
	}
	svc := k.Actor(mgr, "POST", "/fees/additional-services", "svc-1", map[string]any{"agreement_id": agID, "description": "Emergency site visit", "amount_minor": 2_500_000, "currency": "NGN"})
	if svc.Status != 201 || svc.Data()["state"] != "AWAITING_APPROVAL" {
		t.Fatalf("service %d %s", svc.Status, svc.Raw)
	}
	sid := svc.Data()["id"].(string)
	if r := ownerCall(k, owner, "POST", "/manager-fees/"+sid+"/collection", "svc-c0", map[string]any{"intent_id": ids.New(), "quote_id": ids.New()}); r.Status != 409 {
		t.Fatalf("unapproved service collected: %d", r.Status)
	}
	if r := ownerCall(k, owner, "POST", "/manager-fees/"+sid+"/service-decision", "svc-d", map[string]any{"decision": "APPROVE"}); r.Data()["state"] != "DUE" {
		t.Fatalf("approval %s", r.Raw)
	}
	ownerCall(k, owner, "POST", "/manager-fees/"+sid+"/collection", "svc-c1", map[string]any{"intent_id": ids.New(), "quote_id": ids.New()})
	if r := ownerCall(k, owner, "POST", "/manager-fees/"+sid+"/collection-failed", "svc-f", map[string]any{"reason_code": "PROVIDER_DECLINED"}); r.Data()["state"] != "DUE" {
		t.Fatalf("failed collection %s", r.Raw)
	}
	if s := ownerCall(k, owner, "POST", "/fee-obligations/"+sid+"/remedy", "rem-o", map[string]any{"action": "WAIVE", "reason_code": "GOODWILL", "case_ref": "case-1"}).Status; s != 403 {
		t.Fatalf("an owner applied a remedy: %d", s)
	}
	if s := admin("POST", "/fee-obligations/"+sid+"/remedy", "rem-1", map[string]any{"action": "WAIVE", "reason_code": "GOODWILL", "case_ref": "case-1"}); s != 200 {
		t.Fatalf("admin waive %d", s)
	}
	if s := k.scalar(`SELECT state FROM fee_obligations WHERE id=$1`, sid); s != "CANCELLED" {
		t.Fatalf("waived: %v", s)
	}

	// Past its due date a fee is OVERDUE and re-announced to the payer.
	if _, err := k.RT.Pool.Exec(ctx, `INSERT INTO fee_obligations(id,agreement_id,agreement_version_id,source,source_party_id,manager_owner_type,manager_owner_id,charge_type,charge_instance,period_start,period_end,currency,amount_minor,basis,idempotency_key,due_on)
		SELECT $2,agreement_id,agreement_version_id,source,source_party_id,manager_owner_type,manager_owner_id,'MANAGEMENT_FEE','late',period_start-interval '1 month',period_start,currency,amount_minor,basis,idempotency_key||':late',current_date-3
		FROM fee_obligations WHERE id=$1`, fid, ids.New()); err != nil {
		t.Fatal(err)
	}
	sweep()
	if s := k.scalar(`SELECT state||':'||reminders FROM fee_obligations WHERE agreement_id=$1 AND charge_instance='late'`, agID); s != "OVERDUE:1" {
		t.Fatalf("overdue %v", s)
	}
	sweep() // not re-announced within the reminder interval
	if s := k.scalar(`SELECT reminders FROM fee_obligations WHERE agreement_id=$1 AND charge_instance='late'`, agID).(int32); s != 1 {
		t.Fatalf("reminded too often: %d", s)
	}
}

// TestPercentageFeeFromVerifiedRevenue: a percentage agreement is billed for
// each completed period from the payer's verified revenue only (min and cap
// applied), once; without a verified basis nothing is invented.
func TestPercentageFeeFromVerifiedRevenue(t *testing.T) {
	var mu sync.Mutex
	available := false
	revenue := func(_ context.Context, source string, _, _ ids.ID, basis string, _, _ time.Time) (int64, string, error) {
		mu.Lock()
		defer mu.Unlock()
		if !available {
			return 0, "", apperrors.Unavailable("owner unavailable")
		}
		if source != "OWNER" || basis != "VERIFIED_COLLECTED_RENT" {
			return 0, "", apperrors.InvalidRequest("unexpected basis")
		}
		return 40_000_000, "NGN", nil
	}
	k, fake := feesKit(t, nil, nil, revenue)
	rule := map[string]any{"model": "PERCENTAGE", "currency": "NGN", "interval": "MONTHLY", "percent": map[string]any{"basis_points": 1000, "basis": "VERIFIED_COLLECTED_RENT", "min_minor": 1_000_000}}
	mgr, profile, book, _ := publishedManagerRule(t, k, fake, "pct@pm.test", rule)
	owner := ids.New()
	agID, _, _ := activeAgreement(t, k, mgr, owner, profile, book, "pct", scopedProperty{ids.New(), units(2)})
	ctx := context.Background()
	// The first month has ended.
	if _, err := k.RT.Pool.Exec(ctx, `UPDATE management_agreements SET starts_on=current_date-interval '1 month 2 days' WHERE id=$1`, agID); err != nil {
		t.Fatal(err)
	}
	m := fees.New(k.RT, nil)
	m.SetRevenue(revenue)
	if err := m.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	if n := k.scalar(`SELECT count(*) FROM fee_obligations WHERE agreement_id=$1`, agID).(int64); n != 0 {
		t.Fatalf("billed without a verified basis or from the estimate: %d", n)
	}
	mu.Lock()
	available = true
	mu.Unlock()
	for range 2 {
		if err := m.Sweep(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if s := k.scalar(`SELECT charge_type||':'||amount_minor||':'||(basis->>'verified_base_minor') FROM fee_obligations WHERE agreement_id=$1`, agID); s != "PERCENTAGE_FEE:4000000:40000000" {
		t.Fatalf("percentage fee %v", s)
	}
}

// TestPercentageFeeFromBusinessVerifiedRevenue: for a Business agreement
// the percentage basis is read from Business (the agreement's organisation,
// its payment-verified booking revenue), never estimated.
func TestPercentageFeeFromBusinessVerifiedRevenue(t *testing.T) {
	k, fake := feesKit(t, nil, nil, nil)
	rule := map[string]any{"model": "PERCENTAGE", "currency": "NGN", "interval": "MONTHLY", "percent": map[string]any{"basis_points": 1500, "basis": "SETTLED_BOOKING_REVENUE"}}
	mgr, profile, book, _ := publishedManagerRule(t, k, fake, "bizpct@pm.test", rule)
	agID, _, _ := activeAgreement(t, k, mgr, ids.New(), profile, book, "bizpct", scopedProperty{ids.New(), units(1)})
	org := ids.New()
	ctx := context.Background()
	if _, err := k.RT.Pool.Exec(ctx, `UPDATE management_agreements SET source='BUSINESS',source_party_id=$2,starts_on=current_date-interval '1 month 2 days' WHERE id=$1`, agID, org); err != nil {
		t.Fatal(err)
	}
	var calls []domaintest.Call
	var mu sync.Mutex
	k.Business.Reply = func(c domaintest.Call) (int, any) {
		mu.Lock()
		calls = append(calls, c)
		mu.Unlock()
		if strings.HasSuffix(c.Path, "/manager-agreements/"+agID+"/verified-revenue") {
			return 200, map[string]any{"verified_minor": 20_000_000, "currency": "NGN"}
		}
		return 404, map[string]any{"code": "RESOURCE_NOT_FOUND", "message": "not found"}
	}
	m := fees.New(k.RT, nil)
	m.SetRevenue(fees.OwnerRevenue(k.RT))
	if err := m.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	if s := k.scalar(`SELECT charge_type||':'||amount_minor||':'||(basis->>'verified_base_minor') FROM fee_obligations WHERE agreement_id=$1`, agID); s != "PERCENTAGE_FEE:3000000:20000000" {
		t.Fatalf("percentage fee from Business revenue %v", s)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(calls) == 0 || calls[0].Org != org || !strings.Contains(calls[0].Query, "basis=SETTLED_BOOKING_REVENUE") {
		t.Fatalf("Business read for the agreement's organisation: %+v", calls)
	}
}
