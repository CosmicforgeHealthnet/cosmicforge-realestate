package providers

import (
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/verification-service/internal/domain"
)

type vague struct {
	*Sandbox
	basis domain.Basis
}

func (vague) Name() string                     { return "vague" }
func (v vague) Basis(domain.Type) domain.Basis { return v.basis }

// An adapter has to say what its decisions rest on, and may not call its
// answers the work of staff.
func TestAdapterMustNameItsBasis(t *testing.T) {
	for _, b := range []domain.Basis{"", domain.BasisDocumentReview} {
		if _, err := NewRegistry("vague", vague{NewSandbox("s"), b}); err == nil {
			t.Fatalf("accepted %q", b)
		}
	}
	if _, err := NewRegistry("vague", vague{NewSandbox("s"), domain.BasisAuthoritativeSource}); err != nil {
		t.Fatal(err)
	}
	if (Person{}).Supports(domain.TypeIdentity) || !(Person{AllTypes: true}).Supports(domain.TypeIdentity) {
		t.Fatal("staff take over all types only when set so")
	}
}
