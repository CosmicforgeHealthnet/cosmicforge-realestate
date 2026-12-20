package integration

import (
	"context"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/integrations/verification"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

type capacityAuthorityFake struct {
	assertion verification.CapacityAssertion
}

func (f capacityAuthorityFake) SupportsCapacity(code string) bool { return code == f.assertion.Code }

func (f capacityAuthorityFake) Capacity(context.Context, ids.ID, string, ids.ID) (verification.CapacityAssertion, error) {
	return f.assertion, nil
}
