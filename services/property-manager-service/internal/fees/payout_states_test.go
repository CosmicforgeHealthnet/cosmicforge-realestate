package fees

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"testing"
)

func TestPaymentWithdrawalStates(t *testing.T) {
	for in, want := range map[string]string{"CONFIRMED_PAID": "PAID", "CONFIRMED_FAILED": "FAILED", "UNKNOWN_OUTCOME": "PENDING_READBACK", "RESERVED": "INITIATED", "SUBMITTING": "INITIATED", "REVIEW_REQUIRED": "INITIATED", "OTP_REQUIRED": "INITIATED", "PROCESSING": "INITIATED", "UNRECOGNIZED": "PENDING_READBACK", "REVERSED": "REVERSED"} {
		if got := payoutState(in); got != want {
			t.Errorf("%s became %s", in, got)
		}
	}
}
func TestPayoutReadbackBindsOriginalApproval(t *testing.T) {
	ref, wallet, account := ids.New(), ids.New(), ids.New()
	p := PayoutView{PayoutRef: &ref, LineID: ids.New(), AmountMinor: 30, Currency: "NGN"}
	v := Payout{ID: ref, WalletID: wallet, PayoutAccountID: account, LineID: p.LineID, AmountMinor: 30, Currency: "NGN"}
	if !v.matches(p, wallet, account) {
		t.Fatal("valid response")
	}
	for _, change := range []func(*Payout){func(r *Payout) { r.WalletID = ids.New() }, func(r *Payout) { r.PayoutAccountID = ids.New() }, func(r *Payout) { r.Currency = "USD" }, func(r *Payout) { r.LineID = ids.New() }, func(r *Payout) { r.AmountMinor++ }, func(r *Payout) { r.ID = ids.New() }} {
		wrong := v
		change(&wrong)
		if wrong.matches(p, wallet, account) {
			t.Fatal("mismatch accepted")
		}
	}
}
