package verification

import (
	"errors"
	"slices"
	"testing"

	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
)

func TestEntityProofTypes(t *testing.T) {
	base := []string{"BUSINESS_REGISTRATION_DOCUMENT", "REGISTERED_ADDRESS", "BENEFICIAL_OWNERS", "AUTHORIZED_REPRESENTATIVES", "SIGNATORY_AUTHORITY"}
	optional := []string{"TAX_REGISTRATION", "BUSINESS_LICENCE", "BANK_CONFIRMATION"}
	for _, tc := range []struct {
		name     string
		entity   Entity
		required []string
	}{
		{"individual", Entity{LegalType: "INDIVIDUAL"}, []string{"IDENTITY_DOCUMENT", "CONTACT_ADDRESS", "WORK_DETAILS"}},
		{"legacy business", Entity{LegalType: "BUSINESS"}, base},
		{"company", Entity{LegalType: "BUSINESS", BusinessForm: "COMPANY", Country: "NG", Registry: "CAC"}, base},
		{"proprietor", Entity{LegalType: "BUSINESS", BusinessForm: "SOLE_PROPRIETORSHIP", Country: "NG", Registry: "CAC"}, slices.Concat(base, []string{"PROPRIETOR_IDENTITY"})},
		{"partnership", Entity{LegalType: "BUSINESS", BusinessForm: "PARTNERSHIP", Country: "NG", Registry: "CAC"}, slices.Concat(base, []string{"PARTNERSHIP_AGREEMENT"})},
		{"other", Entity{LegalType: "BUSINESS", BusinessForm: "OTHER", Country: "NG", Registry: "CAC"}, slices.Concat(base, []string{"CONSTITUTION_DOCUMENT", "JURISDICTION_AUTHORITY"})},
		{"other registry", Entity{LegalType: "BUSINESS", BusinessForm: "COMPANY", Country: "NG", Registry: "LOCAL"}, slices.Concat(base, []string{"JURISDICTION_AUTHORITY"})},
		{"other country", Entity{LegalType: "BUSINESS", BusinessForm: "PARTNERSHIP", Country: "GH", Registry: "CAC"}, slices.Concat(base, []string{"PARTNERSHIP_AGREEMENT", "JURISDICTION_AUTHORITY"})},
	} {
		t.Run(tc.name, func(t *testing.T) {
			required, extra := tc.entity.ProofTypes()
			if !slices.Equal(required, tc.required) || !slices.Equal(extra, optional) {
				t.Fatalf("required %v, optional %v", required, extra)
			}
			if err := tc.entity.ValidateProofTypes(required); err != nil {
				t.Fatal(err)
			}
			if err := tc.entity.ValidateProofTypes(slices.Concat(optional, required)); err != nil {
				t.Fatal(err)
			}
			for i, kind := range required {
				err := tc.entity.ValidateProofTypes(slices.Concat(required[:i], required[i+1:], optional))
				var missing *apperrors.Error
				if !errors.As(err, &missing) || missing.Status != 422 || missing.Code != "LEGAL_EVIDENCE_INCOMPLETE" || missing.Message != "Missing legal evidence for "+kind+"." {
					t.Fatalf("omitting %s gave %v", kind, err)
				}
			}
		})
	}
}

func TestEntityRejectsUnrelatedProofFirst(t *testing.T) {
	business := Entity{LegalType: "BUSINESS", BusinessForm: "COMPANY", Country: "NG", Registry: "CAC"}
	for _, kind := range []string{"CONTACT_ADDRESS", "PRODUCT_PROVENANCE", "PARTNERSHIP_AGREEMENT", "JURISDICTION_AUTHORITY"} {
		var invalid *apperrors.Error
		err := business.ValidateProofTypes([]string{kind})
		if !errors.As(err, &invalid) || invalid.Status != 400 || invalid.Code != apperrors.CodeInvalidRequest || invalid.Message != "Select an evidence type for the current legal entity." {
			t.Fatalf("%s gave %v", kind, err)
		}
	}
}
