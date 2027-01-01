package customer

import (
	"net/http"
	"slices"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/professionalclient"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// customerWork keeps a customer to work of their own. Marketplace knows no
// owner, so nobody claims from here to own, sell, let or manage a property or
// to run its project: that proof lives with the owner's own service. A buyer
// or tenant may name the property they are looking at.
func (s *svc) customerWork(r *http.Request, o professionalclient.Operation, body []byte) ([]byte, error) {
	c, err := professionalclient.Claimed(o, body)
	if err != nil {
		return nil, err
	}
	if c.Project != nil {
		// The customer's own building project may name its professionals: they
		// must be its sponsor, which only Property Operations can say.
		if err = s.places.OwnProject(r.Context(), domainkit.ActorID(r.Context()), *c.Project); err != nil {
			return nil, err
		}
	}
	if (c.Property != nil || c.Sale != nil) && !slices.Contains([]string{"BUYER", "TENANT", "OTHER"}, c.Role) {
		return nil, apperrors.PermissionDenied("Use the service that manages this property or project to ask for work on it.")
	}
	return body, nil
}

// professionals offers Professional Services to customers. Discovery answers
// live from that service, so an expired or suspended professional disappears
// at once. A request needs no purchase or booking in Marketplace.
func (s *svc) professionals() professionalclient.Gateway {
	g := professionalclient.Gateway{Payment: s.deps.Payment, Now: s.rt.Now, Bind: s.customerWork,
		Authorize: func(r *http.Request, k professionalclient.Kind) (professionalclient.Party, error) {
			p := professionalclient.Party{Domain: platform.DomainMarketplace, Account: domainkit.ActorID(r.Context())}
			if k == professionalclient.Commit {
				// A contract, an award or an amount binds the customer.
				return p, s.rt.Recent(r.Context(), p.Account)
			}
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
