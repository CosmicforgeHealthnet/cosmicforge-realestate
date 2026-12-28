package customer

import (
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/professionalclient"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// professionals offers Professional Services to customers. Discovery answers
// live from that service, so an expired or suspended professional disappears
// at once. A request needs no purchase or booking in Marketplace.
func (s *svc) professionals() professionalclient.Gateway {
	g := professionalclient.Gateway{Payment: s.deps.Payment, Now: s.rt.Now,
		Authorize: func(r *http.Request, k professionalclient.Kind) (professionalclient.Party, error) {
			p := professionalclient.Party{Domain: platform.DomainMarketplace, Account: domainkit.ActorID(r.Context())}
			if k != professionalclient.Pay {
				return p, nil
			}
			return p, s.rt.Pool.QueryRow(r.Context(), `SELECT email FROM domain_accounts WHERE id=$1 AND status='ACTIVE'`, p.Account).Scan(&p.Email)
		},
		Wallet: func(p professionalclient.Party) (professionalclient.Wallet, error) {
			return professionalclient.Wallet{Role: "CUSTOMER", PayerType: "BUYER", Kind: "PERSON", LegalEntity: s.deps.LegalEntity, Reference: "marketplace-account:" + p.Account.String(), Holder: p.Account}, nil
		}}
	if s.deps.Professionals != nil {
		g.Professionals = s.deps.Professionals
	}
	return g
}
