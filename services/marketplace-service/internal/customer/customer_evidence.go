package customer

import (
	"context"
	"slices"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// Resolve only a private file belonging to this authenticated customer.
// Individual workflows still decide the permitted classes and recipients.
func (s *svc) customerEvidence(ctx context.Context, id ids.ID, classes ...string) error {
	actor := domainkit.ActorID(ctx)
	invalid := apperrors.Unprocessable("EVIDENCE_NOT_AVAILABLE", "Use a scanned private file from this account.")
	if actor.ValidateV7() != nil || id.ValidateV7() != nil || len(classes) == 0 {
		return invalid
	}
	f, err := s.rt.MediaMetadata(ctx, id)
	if err != nil {
		return err
	}
	if f.ID != id || f.OwnerID != actor || f.OwnerDomain != string(platform.DomainMarketplace) ||
		!slices.Contains([]string{"ACCOUNT", "USER"}, f.OwnerType) ||
		f.Status != "READY" || f.ScanStatus != "CLEAN" ||
		!slices.Contains([]string{"PRIVATE", "DOMAIN_RESTRICTED"}, f.Classification) ||
		!slices.Contains(classes, f.Class) {
		return invalid
	}
	return nil
}
