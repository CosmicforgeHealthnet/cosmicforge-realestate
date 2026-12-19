package usecases

import (
	"slices"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/shared/verification"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
)

// This list classifies documents for independent review. Category-specific
// licence, safety and insurance requirements still apply to actual work.
func categoryProofTypes(role string) (required, optional []string) {
	switch role {
	case vendorRole:
		return []string{"PRODUCT_PROVENANCE"}, []string{"COMMERCIAL_PERMIT", "FACILITY_DOCUMENT", "EQUIPMENT_DOCUMENT", "PRODUCT_CERTIFICATION", "PRODUCT_SAFETY"}
	case Role:
		return []string{"TRADE_QUALIFICATION", "WORK_EXPERIENCE"}, []string{"TRADE_REFERENCE", "PORTFOLIO", "TRADE_LICENCE", "CREW_CREDENTIAL", "TRADE_INSURANCE", "TRADE_CERTIFICATION", "TRADE_EQUIPMENT"}
	default:
		return nil, nil
	}
}

func (c workspaceVerification) validateProofTypes() error {
	// Existing clients send a single dossier with optional supporting files.
	if len(c.proofTypes) == 0 {
		if c.businessForm != "" && c.Requirement == "BUSINESS_REGISTRATION" {
			return apperrors.Unprocessable("LEGAL_EVIDENCE_INCOMPLETE", "Classify the documents for the declared business form.")
		}
		return nil
	}
	if len(c.proofTypes) != len(c.evidence) {
		return apperrors.InvalidRequest("Supply one evidence type per document.")
	}
	if c.Requirement == categoryEligibility {
		required, optional := categoryProofTypes(c.Role)
		for _, kind := range c.proofTypes {
			if !slices.Contains(required, kind) && !slices.Contains(optional, kind) {
				return apperrors.InvalidRequest("Select an evidence type for the requested role.")
			}
		}
		for _, kind := range required {
			if !slices.Contains(c.proofTypes, kind) {
				return apperrors.Unprocessable("CATEGORY_EVIDENCE_INCOMPLETE", "Missing category evidence for "+kind+".")
			}
		}
		return nil
	}
	entity := verification.Entity{LegalType: c.legalType, BusinessForm: c.businessForm, Country: c.country, Registry: c.registry}
	return entity.ValidateProofTypes(c.proofTypes)
}
