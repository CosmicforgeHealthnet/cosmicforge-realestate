package integration

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

const internal = "/internal/v1/owner"

func customer() *serviceauth.Delegation {
	return &serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: ids.New()}
}

func (h *harness) asCustomer(c *serviceauth.Delegation, method, path string, body any) result {
	h.t.Helper()
	return h.do(call{method: method, path: internal + path, as: platform.MarketplaceService, delegate: c, key: key(), body: body})
}
