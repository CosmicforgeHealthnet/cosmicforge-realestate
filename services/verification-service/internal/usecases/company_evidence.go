package usecases

import (
	"context"
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/verification-service/internal/domain"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/verification-service/internal/integrations/media"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/verification-service/internal/repositories/db"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// Only the retained Business successor flow opts into this purpose. Other
// identity checks keep their existing contracts.
func representativeIdentity(c db.VerificationCase) bool {
	return c.VerificationType == string(domain.TypeIdentity) && c.CallerReference != nil &&
		strings.HasPrefix(*c.CallerReference, "representative:")
}

func businessEvidence(c db.VerificationCase) bool {
	return c.SubjectDomain == string(platform.DomainBusinessOperations) &&
		(representativeIdentity(c) || c.VerificationType == string(domain.TypeBusiness) ||
			c.VerificationType == string(domain.TypeOperatingCapacity) ||
			c.VerificationType == string(domain.TypePropertyAuthority))
}

// CheckEvidenceCaller runs before the command store. Its caller key binds
// a delegated actor but does not distinguish that actor's organisations.
func (s *Service) CheckEvidenceCaller(ctx context.Context, caller platform.Service, id ids.ID) error {
	c, err := s.visible(ctx, caller, id)
	if err != nil || !businessEvidence(c) {
		return err
	}
	_, _, err = businessEvidenceApplicant(ctx, c)
	return err
}

func businessEvidenceApplicant(ctx context.Context, c db.VerificationCase) (actor, org ids.ID, err error) {
	p, ok := serviceauth.PrincipalFrom(ctx)
	if !ok || p.Service != platform.BusinessOperationsService || c.RequestedByService != string(p.Service) {
		return ids.Nil, ids.Nil, apperrors.PermissionDenied("Business verification requires the authorized source.")
	}
	d := p.Delegation
	if representativeIdentity(c) {
		ref := strings.Split(*c.CallerReference, ":")
		if c.SubjectType != string(domain.SubjectUser) || c.SubjectID != d.ActorID ||
			c.RequestedByActorDomain == nil || *c.RequestedByActorDomain != string(platform.DomainBusinessOperations) ||
			c.RequestedByActorID == nil || *c.RequestedByActorID != d.ActorID ||
			c.OrganizationID == nil || len(ref) != 3 || ref[1] != c.OrganizationID.String() {
			return ids.Nil, ids.Nil, apperrors.PermissionDenied("Representative evidence requires its original applicant and company.")
		}
		if _, e := ids.ParseV7(ref[2]); e != nil {
			return ids.Nil, ids.Nil, apperrors.PermissionDenied("Representative evidence requires an exact company verification reference.")
		}
		org = *c.OrganizationID
	} else if c.VerificationType == string(domain.TypePropertyAuthority) {
		if c.SubjectType != string(domain.SubjectProperty) {
			return ids.Nil, ids.Nil, apperrors.PermissionDenied("Property verification requires the bound title subject.")
		}
		// An older service-created case can use evidence owned by the exact
		// property. It has no company or user authority to verify other owners.
		if c.OrganizationID == nil && d.ActorID.IsZero() && d.OrganizationID.IsZero() {
			return ids.Nil, ids.Nil, nil
		}
		if c.OrganizationID != nil {
			org = *c.OrganizationID
		}
	} else if c.SubjectType == string(domain.SubjectBusiness) &&
		(c.OrganizationID == nil || *c.OrganizationID == c.SubjectID) {
		org = c.SubjectID
	}
	if org.ValidateV7() != nil || d.ActorDomain != platform.DomainBusinessOperations ||
		d.ActorID.ValidateV7() != nil || d.OrganizationID != org {
		return ids.Nil, ids.Nil, apperrors.PermissionDenied("Business verification requires the account and company bound to the case.")
	}
	return d.ActorID, org, nil
}

// Verification can read restricted document metadata. The Business caller
// needs no new Media grant. Recheck all attached references at submission,
// including older drafts and documents submitted by a different employee.
func checkBusinessMedia(ctx context.Context, c db.VerificationCase, id ids.ID, info media.Info) error {
	if !businessEvidence(c) {
		return nil
	}
	actor, org, err := businessEvidenceApplicant(ctx, c)
	if err != nil {
		return err
	}
	permitted := !actor.IsZero() && info.OwnerType == "USER" && info.OwnerID == actor ||
		!representativeIdentity(c) && !org.IsZero() && (info.OwnerType == "BUSINESS" || info.OwnerType == "ORGANIZATION") && info.OwnerID == org ||
		c.SubjectType == string(domain.SubjectProperty) && info.OwnerType == "PROPERTY" && info.OwnerID == c.SubjectID
	if !permitted || info.MediaID != id || info.OwnerDomain != c.SubjectDomain ||
		(info.AccessClassification != "ADMIN_RESTRICTED" && info.AccessClassification != "DOMAIN_RESTRICTED" && info.AccessClassification != "PRIVATE") {
		return apperrors.Unprocessable(domain.CodeEvidenceOwnerMismatch, "Evidence does not match the authorized account, company or property.")
	}
	return nil
}
