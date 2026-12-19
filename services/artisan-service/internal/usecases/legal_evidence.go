package usecases

import (
	"slices"

	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
)

// Store purpose labels only. The address, people, tax and bank details stay
// in restricted Media. Payment still owns beneficiary authentication.
func legalProofTypes(legal string) (required, optional []string) {
	optional = []string{"TAX_REGISTRATION", "BUSINESS_LICENCE", "BANK_CONFIRMATION"}
	if legal == "BUSINESS" {
		return []string{"BUSINESS_REGISTRATION_DOCUMENT", "REGISTERED_ADDRESS", "BENEFICIAL_OWNERS", "AUTHORIZED_REPRESENTATIVES", "SIGNATORY_AUTHORITY"}, optional
	}
	return []string{"IDENTITY_DOCUMENT", "CONTACT_ADDRESS", "WORK_DETAILS"}, optional
}

var businessForms = []string{"COMPANY", "SOLE_PROPRIETORSHIP", "PARTNERSHIP", "OTHER"}

func supportedBusinessForm(form string) bool { return slices.Contains(businessForms, form) }

// This is an intake checklist. Verification decides whether the supplied
// documents are sufficient for the actual registry and jurisdiction.
func businessProofTypes(form, country, registry string) (required, optional []string) {
	required, optional = legalProofTypes("BUSINESS")
	switch form {
	case "SOLE_PROPRIETORSHIP":
		required = append(required, "PROPRIETOR_IDENTITY")
	case "PARTNERSHIP":
		required = append(required, "PARTNERSHIP_AGREEMENT")
	case "OTHER":
		required = append(required, "CONSTITUTION_DOCUMENT")
	}
	if form == "OTHER" || country != "NG" || registry != "CAC" {
		required = append(required, "JURISDICTION_AUTHORITY")
	}
	return required, optional
}

// This list classifies documents for independent review. Category-specific
// licence, safety and insurance requirements still apply to actual work.
func categoryProofTypes(role string) (required, optional []string) {
	switch role {
	case vendorRole:
		return []string{"PRODUCT_PROVENANCE"}, []string{"COMMERCIAL_PERMIT", "FACILITY_DOCUMENT", "EQUIPMENT_DOCUMENT", "PRODUCT_CERTIFICATION", "PRODUCT_SAFETY"}
	case Role:
		return []string{"TRADE_QUALIFICATION", "WORK_EXPERIENCE"}, []string{"TRADE_REFERENCE", "PORTFOLIO", "TRADE_LICENCE", "CREW_CREDENTIAL", "TRADE_INSURANCE"}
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
	required, optional := legalProofTypes(c.legalType)
	if c.businessForm != "" {
		required, optional = businessProofTypes(c.businessForm, c.country, c.registry)
	}
	for _, kind := range c.proofTypes {
		if !slices.Contains(required, kind) && !slices.Contains(optional, kind) {
			return apperrors.InvalidRequest("Select an evidence type for the current legal entity.")
		}
	}
	for _, kind := range required {
		if !slices.Contains(c.proofTypes, kind) {
			return apperrors.Unprocessable("LEGAL_EVIDENCE_INCOMPLETE", "Missing legal evidence for "+kind+".")
		}
	}
	return nil
}
