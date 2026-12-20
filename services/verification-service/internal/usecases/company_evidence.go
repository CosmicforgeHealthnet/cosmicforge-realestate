package usecases

import (
	"context"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/verification-service/internal/domain"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/verification-service/internal/integrations/media"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/verification-service/internal/repositories/db"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func companyEvidence(c db.VerificationCase) bool {
	return c.SubjectDomain == string(platform.DomainBusinessOperations) &&
		(c.VerificationType == string(domain.TypeBusiness) || c.VerificationType == string(domain.TypeOperatingCapacity))
}

// CheckEvidenceCaller runs before the command store. Its caller key binds
// a delegated actor but does not distinguish that actor's organisations.
func (s *Service) CheckEvidenceCaller(ctx context.Context, caller platform.Service, id ids.ID) error {
	c, err := s.visible(ctx, caller, id)
	if err != nil || !companyEvidence(c) {
		return err
	}
	_, err = companyApplicant(ctx, c)
	return err
}

func companyApplicant(ctx context.Context, c db.VerificationCase) (ids.ID, error) {
	p, ok := serviceauth.PrincipalFrom(ctx)
	d := p.Delegation
	if !ok || p.Service != platform.BusinessOperationsService || c.RequestedByService != string(p.Service) ||
		c.SubjectType != string(domain.SubjectBusiness) || d.ActorDomain != platform.DomainBusinessOperations ||
		d.ActorID.ValidateV7() != nil || d.OrganizationID.ValidateV7() != nil || d.OrganizationID != c.SubjectID ||
		c.OrganizationID != nil && *c.OrganizationID != c.SubjectID {
		return ids.Nil, apperrors.PermissionDenied("Business verification requires the authorized company representative.")
	}
	return d.ActorID, nil
}

// Verification can read restricted document metadata. The Business caller
// needs no new Media grant. Recheck all attached references at submission,
// including older drafts and documents submitted by a different employee.
func checkCompanyMedia(ctx context.Context, c db.VerificationCase, id ids.ID, info media.Info) error {
	if !companyEvidence(c) {
		return nil
	}
	actor, err := companyApplicant(ctx, c)
	if err != nil {
		return err
	}
	permitted := info.OwnerType == "USER" && info.OwnerID == actor ||
		(info.OwnerType == "BUSINESS" || info.OwnerType == "ORGANIZATION") && info.OwnerID == c.SubjectID
	if !permitted || info.MediaID != id || info.OwnerDomain != c.SubjectDomain ||
		(info.AccessClassification != "ADMIN_RESTRICTED" && info.AccessClassification != "DOMAIN_RESTRICTED" && info.AccessClassification != "PRIVATE") {
		return apperrors.Unprocessable(domain.CodeEvidenceOwnerMismatch, "Evidence does not match this company or submitting representative.")
	}
	return nil
}
