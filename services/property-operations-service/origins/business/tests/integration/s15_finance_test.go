package integration

import (
	"context"
	"errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/integrations/payment"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"sync"
	"testing"
)

type financePaymentFake struct {
	mu          sync.Mutex
	intents     map[ids.ID]payment.Intent
	authorities map[ids.ID]payment.AuthorityStatus
	unavailable bool
}

func (f *financePaymentFake) Policy(context.Context, ids.ID) (payment.Policy, error) {
	return payment.Policy{}, errors.New("unused")
}

func (f *financePaymentFake) Receipt(context.Context, ids.ID) (payment.Receipt, error) {
	return payment.Receipt{}, errors.New("unused")
}

func (f *financePaymentFake) Lock(context.Context, payment.Quote, string) (payment.Quote, error) {
	return payment.Quote{}, errors.New("unused")
}

func (f *financePaymentFake) Collect(context.Context, payment.IntentInput, string) (payment.Intent, error) {
	return payment.Intent{}, errors.New("unused")
}

func (f *financePaymentFake) Intent(_ context.Context, id ids.ID) (payment.Intent, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.unavailable {
		return payment.Intent{}, errors.New("payment-service timeout")
	}
	i, ok := f.intents[id]
	if !ok {
		return payment.Intent{}, errors.New("not found")
	}
	return i, nil
}

func (f *financePaymentFake) BeneficiaryAuthority(_ context.Context, id ids.ID) (payment.AuthorityStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	a, ok := f.authorities[id]
	if !ok {
		return payment.AuthorityStatus{}, errors.New("not found")
	}
	return a, nil
}

func newS15(t *testing.T) (*commercialHarness, *financePaymentFake) {
	c := newCommercialHTTP(t)
	fake := &financePaymentFake{intents: map[ids.ID]payment.Intent{}, authorities: map[ids.ID]payment.AuthorityStatus{}}
	c.domain.Payment = fake
	c.grant(c.approver, "finance:approve")
	return c, fake
}

func (c *commercialHarness) companyApproval(action, capability string, amount *int64, currency string, operation any) ids.ID {
	return c.approvalAt(action, capability, "", amount, currency, operation, "COMPANY", c.owner.registered.OrganisationID)
}
