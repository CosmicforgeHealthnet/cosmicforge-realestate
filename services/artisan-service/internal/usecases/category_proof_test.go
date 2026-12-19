package usecases

import (
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

func TestCategoryProofTypes(t *testing.T) {
	for _, role := range []string{vendorRole, Role} {
		required, extra := categoryProofTypes(role)
		combined := append(required, extra...)
		c := workspaceVerification{Requirement: categoryEligibility, Role: role, legalType: "BUSINESS", businessForm: "PARTNERSHIP", evidence: []ids.ID{ids.New()}}
		if err := c.validateProofTypes(); err != nil {
			t.Fatalf("combined dossier: %v", err)
		}
		c.proofTypes = combined
		if c.validateProofTypes() == nil {
			t.Fatal("unpaired documents accepted")
		}
		c.evidence = make([]ids.ID, len(combined))
		if err := c.validateProofTypes(); err != nil {
			t.Fatalf("%s evidence: %v", role, err)
		}
		c.evidence = c.evidence[1:]
		c.proofTypes = c.proofTypes[1:]
		if c.validateProofTypes() == nil {
			t.Fatal("required evidence absent")
		}
		c.proofTypes, c.evidence = required, make([]ids.ID, len(required))
		if err := c.validateProofTypes(); err != nil {
			t.Fatalf("%s baseline: %v", role, err)
		}
		c.Role = map[string]string{Role: vendorRole, vendorRole: Role}[role]
		if c.validateProofTypes() == nil {
			t.Fatal("accepted other role's proof")
		}
		c.Requirement = "BUSINESS_REGISTRATION"
		if c.validateProofTypes() == nil {
			t.Fatal("accepted category proof as KYB")
		}
	}
}
