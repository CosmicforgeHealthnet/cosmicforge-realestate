package integration

import (
	"context"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/finance"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/lifecycle"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/providers"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// A confirmed payout on an accepted milestone remains in history after a
// chargeback. Only an independently assigned balance blocks company closure.
func exerciseTradeRecovery(t *testing.T, f *lifeFixture, company, market context.Context, vendor, wallet ids.ID, q lifecycle.Quote, i finance.Intent) {
	t.Helper()
	read := func(assigned, reversed bool) {
		t.Helper()
		v, e := f.l.ProviderClearance(company, vendor)
		if e != nil || v.VendorBlocked || v.ArtisanBlocked != assigned {
			t.Fatal("company clearance", assigned, v, e)
		}
		out, e := f.l.ProviderOutcome(ctx(platform.ArtisanService, "", ids.Nil), q.ID)
		if e != nil || out.Recovery != assigned || out.Reversed != reversed || out.Quote != q.ID || out.Wallet != wallet || len(out.Lines) != 1 || out.Lines[0].Paid != 10000 {
			t.Fatal("milestone outcome", assigned, out, e)
		}
	}
	read(false, false)
	pack := remedyPack(q.PolicyID)
	pack.EvidenceServices = []string{string(platform.MarketplaceService)}
	if e := f.l.PutRemedyPolicy(admin(), pack); e != nil {
		t.Fatal(e)
	}
	ev := ids.New()
	if e := f.l.PutRemedyEvidence(market, lifecycle.RemedyEvidence{ID: ev, BusinessRef: q.BusinessRef, Reference: "accepted-milestone", Version: "v1", ActorRef: "buyer", HashRef: "sha256:test", ObservedAt: time.Now().Add(-time.Minute), ExpiresAt: time.Now().Add(time.Hour)}); e != nil {
		t.Fatal(e)
	}
	f.p.mu.Lock()
	f.p.reversal = providers.Reversal{Reference: "trade-dispute", EconomicReference: "milestone-refund", ChargeReference: i.Reference, Currency: "NGN", Mode: "test", MerchantID: 1001, AmountMinor: 10000, Confirmed: true}
	f.p.mu.Unlock()
	var debt ids.ID
	for range 2 {
		rev, e := f.l.ReverseCollection(admin(), lifecycle.ReversalRequest{IntentID: i.ID, ProviderReference: "trade-dispute", AuthorityRef: "verified-chargeback", Approvers: []string{"a", "b"}})
		if e != nil || rev.RecoverableMinor != 10000 {
			t.Fatal("confirmed chargeback", rev, e)
		}
		if e = f.db.Pool.QueryRow(system(), "SELECT recoverable_id FROM financial_recoverables WHERE reversal_id=$1", rev.ID).Scan(&debt); e != nil {
			t.Fatal(e)
		}
	}
	read(false, true)
	action := lifecycle.RecoverableAction{ID: ids.New(), RecoverableID: debt, WalletID: &q.PayerWalletID, Action: "ASSIGN_BENEFICIARY", AuthorityRef: "verified-liability", RiskRef: "risk", Approvers: []string{"a", "b"}, EvidenceIDs: []ids.ID{ev}}
	if e := f.l.RecoverableAction(admin(), action, "payer"); e == nil {
		t.Fatal("payer assigned instead of beneficiary")
	}
	action.WalletID = &wallet
	if e := f.l.RecoverableAction(company, action, "self"); e == nil {
		t.Fatal("beneficiary self-assigned recovery")
	}
	for range 2 {
		if e := f.l.RecoverableAction(admin(), action, "approved"); e != nil {
			t.Fatal(e)
		}
		read(true, true)
	}
	tx, e := f.db.Pool.Begin(system())
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback(system())
	reserve, e := f.s.Account(system(), tx, nil, f.cfg.PoolID, "TREASURY", f.w.LegalEntity, "NGN", "approved-recovery-reserve:trade-test")
	if e != nil {
		t.Fatal(e)
	}
	cash, e := f.s.Account(system(), tx, nil, f.cfg.PoolID, "SETTLED_CASH", f.w.LegalEntity, "NGN", "")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = f.s.PostTx(system(), tx, core.Posting{OperationRef: "trade-reserve", PoolID: f.cfg.PoolID, LegalEntity: f.w.LegalEntity, Currency: "NGN", PolicyVersion: "approved-fixture", Authorization: map[string]string{"evidence_ref": "fixture-reserve", "approved_by": "a,b"}, Entries: []core.Entry{{AccountID: cash, Side: "DEBIT", AmountMinor: 10000}, {AccountID: reserve, Side: "CREDIT", AmountMinor: 10000}}}); e != nil {
		t.Fatal(e)
	}
	if e = tx.Commit(system()); e != nil {
		t.Fatal(e)
	}
	action.WalletID = nil
	action.Action = "USE_RESERVE"
	action.SourceAccountID = &reserve
	for _, amount := range []int64{6000, 4000} {
		action.ID = ids.New()
		action.AmountMinor = amount
		for range 2 {
			if e = f.l.RecoverableAction(admin(), action, action.ID.String()); e != nil {
				t.Fatal(e)
			}
			read(amount == 6000, true)
		}
	}
}
