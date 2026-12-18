package core

import (
	"context"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// A delegated employee acts for the organisation on its approved goods
// invoice. This context never applies to wallet reads or withdrawals.
type companyPurchase struct{}

func CompanyPurchaseContext(ctx context.Context, wallet ids.ID) context.Context {
	return context.WithValue(ctx, companyPurchase{}, wallet)
}

func purchaseAccount(ctx context.Context, wallet ids.ID) (ids.ID, error) {
	p, e := Caller(ctx)
	if e != nil {
		return ids.Nil, e
	}
	if p.Service != platform.BusinessOperationsService || p.Delegation.ActorDomain != platform.DomainBusinessOperations || !p.Delegation.HasActor() || p.Delegation.OrganizationID.ValidateV7() != nil || ctx.Value(companyPurchase{}) != wallet {
		return ids.Nil, Fail(403, "ORGANISATION_PURCHASE_REQUIRED")
	}
	return p.Delegation.OrganizationID, nil
}
