// Package combined defines the rules for bundling Vendor goods with Artisan work.
package combined

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// Party identifies a workspace and its legal verification from an approved grant.
type Party struct {
	Workspace  ids.ID
	LegalProof ids.ID
}

// CompatibleInstaller requires both roles to use the same verified workspace
// for in-house fulfilment. An independent partner must differ on both keys.
func (seller Party) CompatibleInstaller(installer Party, partnership bool) bool {
	if partnership {
		return installer.Workspace != seller.Workspace && installer.LegalProof != seller.LegalProof
	}
	return seller == installer
}

// Fulfilment determines the dependency recorded on the package and quote.
type Fulfilment struct {
	Dependency string
	Equipment  *domainkit.OperatorOffer
}

// Plan requires an individually identified piece for operator-assisted hire.
// Maintenance and hire use separate payment and acceptance flows.
func Plan(goods domainkit.CommerceLine, maintenance bool, equipment *ids.ID) (Fulfilment, bool) {
	if equipment != nil {
		if maintenance || equipment.ValidateV7() != nil || goods.Quantity != "1" || goods.Unit != "PIECE" {
			return Fulfilment{}, false
		}
		return Fulfilment{Dependency: "OPERATOR_BEFORE_HIRE", Equipment: &domainkit.OperatorOffer{Equipment: *equipment}}, true
	}
	if maintenance {
		return Fulfilment{Dependency: "COLLECT_BEFORE_MAINTENANCE"}, true
	}
	return Fulfilment{Dependency: "COLLECT_BEFORE_INSTALL"}, true
}
