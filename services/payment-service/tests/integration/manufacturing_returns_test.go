package integration

import (
	"context"
	"strings"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/lifecycle"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

func exerciseDeliveredRefund(t *testing.T, f *lifeFixture, provider context.Context, q lifecycle.Quote, advance lifecycle.Allocation, policy lifecycle.Policy, auth lifecycle.Authority, ev ids.ID) {
	t.Helper()
	order := q.ID
	auth.ID = ids.New()
	if _, err := f.l.PutAuthority(provider, auth); err != nil {
		t.Fatal(err)
	}
	q.ID = auth.ID
	q.QuoteVersion = "balance-v1"
	q.Components = []lifecycle.Component{{Ref: "balance", Kind: "MANUFACTURING", AmountMinor: 10000, PayerRef: q.LegalPartyRef, Recurrence: "ONE_TIME", Beneficiary: &auth.ID}}
	intent := collectQuote(t, f, q, policy, "cabinet-balance")
	balance, err := f.l.Allocate(f.user, lifecycle.AllocationInput{IntentID: intent.ID, Version: 1, Lines: []lifecycle.LineInput{{AuthorityID: auth.ID, ComponentRef: "balance", Kind: "BENEFICIARY", AmountMinor: 10000, Currency: "NGN"}}})
	if err != nil {
		t.Fatal(err)
	}
	f.p.charge, _ = f.fake.VerifyCharge(system(), intent.Reference)
	if err = f.l.ConfirmFunding(admin(), lifecycle.FundingInput{IntentID: intent.ID, SettlementRef: "42", CashEvidenceRef: "cabinet-balance-cash", Approvers: []string{"a", "b"}}); err != nil {
		t.Fatal(err)
	}
	if advance.ID == balance.ID || advance.IntentID == balance.IntentID {
		t.Fatal("installments shared an allocation")
	}
	for n, a := range []lifecycle.Allocation{advance, balance} {
		d := lifecycle.ManufacturingReturnDecision{Quote: a.QuoteID, Order: order, Amount: 10000, Allocation: a.ID, Agreement: q.AgreementVersion, Digest: strings.Repeat("b", 64), Reviewer: ids.New(), Supervisor: ids.New(), Case: ids.New(), Decision: "APPROVED"}
		authority := "manufacturing-return:" + a.QuoteID.String() + ":" + d.Digest
		input := lifecycle.CaseRequest{ID: ids.New(), LineID: a.Lines[0].ID, Kind: "REFUND_REVIEW", AmountMinor: 10000, ClaimantRef: "customer", RespondentRef: "vendor", AuthorityRef: authority, ReasonRef: "returned-cabinet", EvidenceIDs: []ids.ID{ev}}
		if _, err = f.l.OpenCase(admin(), input, "unapproved"); err == nil {
			t.Fatal("unreviewed return admitted")
		}
		if _, err = f.l.DecideManufacturingReturn(provider, d); err == nil {
			t.Fatal("provider authorized funds")
		}
		wrong := d
		wrong.Allocation = balance.ID
		if n == 1 {
			wrong.Allocation = advance.ID
		}
		if _, err = f.l.DecideManufacturingReturn(admin(), wrong); err == nil {
			t.Fatal("accepted other installment allocation")
		}
		wrong = d
		wrong.Supervisor = wrong.Reviewer
		if _, err = f.l.DecideManufacturingReturn(admin(), wrong); err == nil {
			t.Fatal("accepted self-review")
		}
		for range 2 {
			if got, e := f.l.DecideManufacturingReturn(admin(), d); e != nil || got != d {
				t.Fatal(got, e)
			}
		}
		wrong = d
		wrong.Decision = "DECLINED"
		if _, err = f.l.DecideManufacturingReturn(admin(), wrong); err == nil {
			t.Fatal("approval overwritten")
		}
		c, e := f.l.OpenCase(admin(), input, "inspection")
		if e != nil {
			t.Fatal(e)
		}
		f.decide(t, c, ev)
		in := lifecycle.RefundRequest{LineID: input.LineID, CaseID: c.ID, AmountMinor: 10000, Strategy: "ORIGINAL_INSTRUMENT", AuthorityRef: "unrelated", EvidenceIDs: []ids.ID{ev}, Approvers: []string{"a", "b"}}
		if _, err = f.l.RequestRefund(admin(), in, "wrong"); err == nil {
			t.Fatal("wrong review authority")
		}
		in.AuthorityRef = authority
		r, e := f.l.RequestRefund(admin(), in, "full")
		if e != nil {
			t.Fatal(e)
		}
		if _, e = f.l.SubmitRefund(admin(), r.ID); e != nil {
			t.Fatal(e)
		}
		b, e := f.l.ManufacturingBacking(provider, a.QuoteID)
		if e != nil || b.ReturnCase == nil || *b.ReturnCase != d.Case || b.ReturnOutcome != "APPROVED" || b.ReturnDigest != d.Digest || b.ReturnRefunded != 0 {
			t.Fatal("premature refund", b, e)
		}
		f.p.mu.Lock()
		observed := f.p.refunds[r.AttemptReference]
		observed.State = "CONFIRMED_REFUNDED"
		f.p.refunds[r.AttemptReference] = observed
		f.p.mu.Unlock()
		if _, e = f.l.ResolveRefund(system(), r.ID); e != nil {
			t.Fatal(e)
		}
		b, e = f.l.ManufacturingBacking(provider, a.QuoteID)
		if e != nil || b.ReturnRefunded != d.Amount || b.Refunded != d.Amount || b.Protected {
			t.Fatal("wrong confirmed amount", b, e)
		}
		b, e = f.l.ManufacturingBacking(f.user, a.QuoteID)
		if e != nil || b.ReturnCase != nil || b.ReturnDigest != "" || b.ReturnOutcome != "" || b.Refunded != d.Amount {
			t.Fatal("customer approval leakage", b, e)
		}
		if n == 0 {
			b, e = f.l.ManufacturingBacking(provider, balance.QuoteID)
			if e != nil || b.Refunded != 0 || !b.Protected || b.ReturnCase != nil {
				t.Fatal("balance affected by deposit", b, e)
			}
		}
	}
}
