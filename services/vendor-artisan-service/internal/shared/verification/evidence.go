// Package verification defines intake rules for both provider roles.
package verification

import (
	"slices"

	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
)

// Entity identifies which document labels apply to a workspace.
// Restricted Media retains the actual documents and personal details.
type Entity struct {
	LegalType, BusinessForm, Country, Registry string
}

// ProofTypes describes the intake checklist. Verification determines whether
// the documents suffice for the actual registry and jurisdiction.
func (e Entity) ProofTypes() (required, optional []string) {
	optional = []string{"TAX_REGISTRATION", "BUSINESS_LICENCE", "BANK_CONFIRMATION"}
	if e.BusinessForm == "" && e.LegalType != "BUSINESS" {
		return []string{"IDENTITY_DOCUMENT", "CONTACT_ADDRESS", "WORK_DETAILS"}, optional
	}
	required = []string{"BUSINESS_REGISTRATION_DOCUMENT", "REGISTERED_ADDRESS", "BENEFICIAL_OWNERS", "AUTHORIZED_REPRESENTATIVES", "SIGNATORY_AUTHORITY"}
	if e.BusinessForm == "" {
		return required, optional
	}
	switch e.BusinessForm {
	case "SOLE_PROPRIETORSHIP":
		required = append(required, "PROPRIETOR_IDENTITY")
	case "PARTNERSHIP":
		required = append(required, "PARTNERSHIP_AGREEMENT")
	case "OTHER":
		required = append(required, "CONSTITUTION_DOCUMENT")
	}
	if e.BusinessForm == "OTHER" || e.Country != "NG" || e.Registry != "CAC" {
		required = append(required, "JURISDICTION_AUTHORITY")
	}
	return required, optional
}

// ValidateProofTypes checks a classified legal dossier. Legacy combined
// dossiers and role-specific category evidence are handled separately.
func (e Entity) ValidateProofTypes(types []string) error {
	required, optional := e.ProofTypes()
	for _, kind := range types {
		if !slices.Contains(required, kind) && !slices.Contains(optional, kind) {
			return apperrors.InvalidRequest("Select an evidence type for the current legal entity.")
		}
	}
	for _, kind := range required {
		if !slices.Contains(types, kind) {
			return apperrors.Unprocessable("LEGAL_EVIDENCE_INCOMPLETE", "Missing legal evidence for "+kind+".")
		}
	}
	return nil
}
