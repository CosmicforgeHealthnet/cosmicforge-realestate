package domainkit

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

// Evidence supplements the single-use code and never substitutes for it.
// Scope is the authenticated customer's checkout or delegate's permit.
func (in PickupInspection) EvidenceDigest(actor, scope ids.ID) (string, bool) {
	if in.Photo == nil && in.Signature == nil && !in.ConfirmSignature {
		return "", true
	}
	if !in.ConfirmSignature || in.Photo == nil || in.Signature == nil || *in.Photo == *in.Signature || in.Photo.ValidateV7() != nil || in.Signature.ValidateV7() != nil || actor.ValidateV7() != nil || scope.ValidateV7() != nil || in.Shipment.ValidateV7() != nil {
		return "", false
	}
	return security.SHA256Hex([]byte("inspection:v1:" + actor.String() + ":" + scope.String() + ":" + in.Shipment.String() + ":" + in.Outcome + ":" + in.Photo.String() + ":" + in.Signature.String())), true
}
