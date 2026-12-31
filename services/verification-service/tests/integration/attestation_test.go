package integration

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/verification-service/internal/integrations/payment"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

type fakeVerification struct {
	ref, state string
	expires    time.Time
}

// fakePayment records what payment-service would be told.
type fakePayment struct {
	mu            sync.Mutex
	verifications map[ids.ID]fakeVerification
	payouts       int
	down          bool
}

func (f *fakePayment) RecordVerification(_ context.Context, identity ids.ID, ref, state string, expires time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down {
		return errors.New("payment unavailable")
	}
	f.verifications[identity] = fakeVerification{ref: ref, state: state, expires: expires}
	return nil
}

func (f *fakePayment) RecordPayoutReference(_ context.Context, _ ids.ID, _, _, _ string, _ time.Time) (payment.PayoutReference, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down {
		return payment.PayoutReference{}, errors.New("payment unavailable")
	}
	f.payouts++
	return payment.PayoutReference{ID: ids.New(), Eligible: true}, nil
}

func (f *fakePayment) get(identity ids.ID) fakeVerification {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.verifications[identity]
}

// TestFinancialAttestationFollowsTheVerification covers the bridge a manager
// payout needs: only the service that requested a VERIFIED identity
// verification, for a subject of its own domain, can have it attested to
// payment-service (with a payout reference); a case that is not verified is
// refused; payment-service outages surface as 503 and nothing is recorded;
// when the verification expires the attestation is withdrawn at payment.
func TestFinancialAttestationFollowsTheVerification(t *testing.T) {
	h := newHarness(t)
	id := h.createReady(ids.New(), "", nil)
	identity, wallet := ids.New(), ids.New()
	attest := func(as platform.Service, body map[string]any) result {
		return h.do(call{method: "POST", path: "/internal/v1/financial-attestations", as: as, body: body})
	}
	body := map[string]any{"verification_id": id, "financial_identity_id": identity}
	if r := attest(platform.IndividualOwnerService, body); r.status != 409 || r.code() != "VERIFICATION_NOT_CURRENT" {
		t.Fatalf("unverified case attested: %d %s", r.status, r.body)
	}
	h.submitAndProcess(id)
	h.dispatch()
	if h.status(id) != "VERIFIED" {
		t.Fatalf("status %s", h.status(id))
	}
	// Another service (even one allowed to attest) cannot use this case.
	if r := attest(platform.PropertyManagerService, body); r.status != 404 {
		t.Fatalf("another service attested the case: %d %s", r.status, r.body)
	}
	// Marketplace attests its own customers only, and most services nobody.
	if r := attest(platform.MarketplaceService, body); r.status != 404 {
		t.Fatalf("marketplace attested an owner: %d %s", r.status, r.body)
	}
	if r := attest(platform.NotificationService, body); r.status != 403 {
		t.Fatalf("an unrelated service attested: %d %s", r.status, r.body)
	}
	h.payment.down = true
	if r := attest(platform.IndividualOwnerService, body); r.status != 503 {
		t.Fatalf("payment outage: %d %s", r.status, r.body)
	}
	if n := h.count(`SELECT count(*) FROM financial_attestations`); n != 0 {
		t.Fatalf("recorded without payment: %d", n)
	}
	h.payment.down = false
	body["wallet_id"], body["beneficiary_ref"], body["jurisdiction"] = wallet, "RCP_TEST_1", "NG"
	r := attest(platform.IndividualOwnerService, body)
	if r.status != 200 {
		t.Fatalf("attest %d %s", r.status, r.body)
	}
	var v struct {
		State           string  `json:"state"`
		PayoutAccountID *ids.ID `json:"payout_account_id"`
	}
	r.data(t, &v)
	if v.State != "ATTESTED" || v.PayoutAccountID == nil {
		t.Fatalf("attestation %+v", v)
	}
	if got := h.payment.get(identity); got.state != "VERIFIED" || got.ref != id.String() {
		t.Fatalf("payment told %+v", got)
	}
	// Idempotent: a repeat records nothing new.
	if r := attest(platform.IndividualOwnerService, body); r.status != 200 || h.payment.payouts != 1 {
		t.Fatalf("repeat %d payouts=%d", r.status, h.payment.payouts)
	}
	// The verification lapses: the attestation is withdrawn at payment.
	h.clock.advance(400 * 24 * time.Hour)
	if _, err := h.app.Service.ExpireDue(context.Background(), 10); err != nil {
		t.Fatal(err)
	}
	if n, err := h.app.Service.WithdrawExpiredAttestations(context.Background(), 10); err != nil || n != 1 {
		t.Fatalf("withdrawn %d %v", n, err)
	}
	if got := h.payment.get(identity); got.state != "EXPIRED" {
		t.Fatalf("payment still believes the identity verified: %+v", got)
	}
}

func (h *harness) count(sql string, args ...any) int {
	h.t.Helper()
	var n int
	if err := h.db.Pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		h.t.Fatal(err)
	}
	return n
}
