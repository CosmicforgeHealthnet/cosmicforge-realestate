package owner

import (
	"context"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// What a Marketplace customer owes an owner, and how they pay it.
type (
	CustomerBill     = usecases.CustomerBill
	CustomerCheckout = usecases.CustomerCheckoutInput
)

// CustomerBill shows one bill to the customer who has to pay it.
func (o *Origin) CustomerBill(ctx context.Context, customer ids.ID, kind string, id ids.ID) (CustomerBill, error) {
	return o.app.Service.CustomerBill(ctx, customer, kind, id)
}

// StartCustomerPayment opens the one payment of a bill, or finds it again.
func (o *Origin) StartCustomerPayment(ctx context.Context, customer ids.ID, kind string, id ids.ID, in CustomerCheckout) (CustomerBill, error) {
	s := o.app.Service
	proof, err := s.PrepareCustomerCheckout(ctx, customer, kind, id, in)
	if err != nil {
		return CustomerBill{}, err
	}
	if err = s.InTx(ctx, func(ctx context.Context) error { return s.RecordCustomerCheckout(ctx, kind, id, proof) }); err != nil {
		return CustomerBill{}, err
	}
	return s.CustomerBill(ctx, customer, kind, id)
}
