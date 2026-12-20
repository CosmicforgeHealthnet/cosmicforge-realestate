package integration

import (
	"context"
	"errors"
	businesshttp "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/integrations/payment"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/reservations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"sync"
	"time"
)

type reservationPaymentFake struct {
	mu                                sync.Mutex
	policy                            payment.Policy
	quote                             payment.Quote
	intent                            payment.Intent
	fundingConfirmed                  bool
	reversed                          int64
	remedyReviewRequired              bool
	receiptUnavailableAfterCollection bool
	unavailable                       bool
	loseCollectionResponse            bool
	collectionCalls                   int
	forgedReceipt                     bool
}

func (f *reservationPaymentFake) Policy(context.Context, ids.ID) (payment.Policy, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.unavailable {
		return payment.Policy{}, errors.New("disposable payment outage")
	}
	return f.policy, nil
}

func (f *reservationPaymentFake) Lock(_ context.Context, q payment.Quote, _ string) (payment.Quote, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.unavailable {
		return payment.Quote{}, errors.New("disposable payment outage")
	}
	if !f.quote.ID.IsZero() && f.quote.ID != q.ID {
		return payment.Quote{}, errors.New("another quote was submitted")
	}
	f.quote = q
	return q, nil
}

func (f *reservationPaymentFake) Collect(_ context.Context, in payment.IntentInput, _ string) (payment.Intent, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.collectionCalls++
	if f.unavailable {
		return payment.Intent{}, errors.New("disposable payment outage")
	}
	if in.LockedQuoteID == nil || *in.LockedQuoteID != f.quote.ID || in.EvidenceRef != f.quote.QuoteVersion || in.PolicyVersion != f.policy.Version {
		return payment.Intent{}, errors.New("locked quote/context mismatch")
	}
	if f.intent.ID.IsZero() {
		f.intent = payment.Intent{ID: ids.New(), WalletID: in.WalletID, AmountMinor: in.AmountMinor, Currency: in.Currency, State: "VERIFIED_SUCCESS", SettlementState: "PENDING", Reference: "disposable-provider-reference"}
	}
	if f.loseCollectionResponse {
		return payment.Intent{}, errors.New("collection committed but its response was lost")
	}
	return f.intent, nil
}

func (f *reservationPaymentFake) Intent(_ context.Context, id ids.ID) (payment.Intent, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.unavailable || f.intent.ID != id {
		return payment.Intent{}, errors.New("disposable intent unavailable")
	}
	return f.intent, nil
}

func (f *reservationPaymentFake) Receipt(_ context.Context, id ids.ID) (payment.Receipt, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.unavailable || id != f.quote.ID || f.receiptUnavailableAfterCollection && !f.intent.ID.IsZero() {
		return payment.Receipt{}, errors.New("disposable receipt unavailable")
	}
	r := payment.Receipt{FundingConfirmed: f.fundingConfirmed, RemedyVersion: 1, RemedyReviewRequired: f.remedyReviewRequired, Quote: f.quote, CollectionState: "NOT_INITIATED", SettlementState: "PENDING", ReversedMinor: f.reversed}
	r.PayerContext.WalletID = f.quote.PayerWalletID
	r.PayerContext.CanonicalPartyRef = f.quote.LegalPartyRef
	if f.forgedReceipt {
		r.Quote.BusinessRef = ids.New().String()
	}
	if !f.intent.ID.IsZero() {
		r.IntentID = &f.intent.ID
		r.CollectionState = f.intent.State
		r.SettlementState = f.intent.SettlementState
	}
	return r, nil
}

func reservationPaymentProvider(c *commercialHarness) *reservationPaymentFake {
	if existing, ok := c.domain.Payment.(*reservationPaymentFake); ok {
		return existing
	}
	f := &reservationPaymentFake{policy: payment.Policy{ID: ids.New(), Key: "HOTEL", Version: "fixture-v1", Currency: "NGN", Jurisdiction: "NG", ContractType: "HOTEL_STAY", Product: "ROOM", Active: true, EffectiveFrom: time.Now().Add(-time.Hour), Schedules: []string{"ONE_TIME"}}}
	c.domain.Payment = f
	return f
}

func reservationPaymentCommand(c *commercialHarness, v reservations.Detail) businesshttp.ReservationCollectionCommand {
	f := reservationPaymentProvider(c)
	c.domain.Payment = f
	group := v.FinancialGroups[0]

	return businesshttp.ReservationCollectionCommand{Version: v.Reservation.Version, FinancialGroupID: group.ID, PaymentPolicyID: f.policy.ID, PaymentPolicyVersion: f.policy.Version, PaymentPolicyFamily: "HOTEL", PayerWalletID: ids.New(), PayerType: "GUEST", ConsentReference: "explicit-test-payer-consent", LegalPartyReference: "canonical-test-guest-party", Email: "disposable-guest@example.invalid", Schedule: "ONE_TIME", Reason: "Collect the frozen accepted hotel obligation"}
}
