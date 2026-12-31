package business

import (
	"context"

	businesshttp "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// What a Marketplace customer owes a company, and how they pay it.
type (
	CustomerBill     = businesshttp.CustomerBill
	CustomerCheckout = businesshttp.CustomerCheckout
)

// CustomerBill shows one bill to the customer who has to pay it.
func (a *API) CustomerBill(ctx context.Context, customer ids.ID, kind string, id ids.ID) (CustomerBill, error) {
	return a.bills.CustomerBill(ctx, customer, kind, id)
}

// StartCustomerPayment opens the one payment of a bill, or finds it again.
func (a *API) StartCustomerPayment(ctx context.Context, customer ids.ID, kind string, id ids.ID, in CustomerCheckout) (CustomerBill, error) {
	return a.bills.StartCustomerPayment(ctx, customer, kind, id, in)
}
