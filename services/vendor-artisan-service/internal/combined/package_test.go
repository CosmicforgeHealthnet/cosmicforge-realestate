package combined

import (
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

func TestPackagePartyCompatibility(t *testing.T) {
	seller := Party{Workspace: ids.New(), LegalProof: ids.New()}
	partner := Party{Workspace: ids.New(), LegalProof: ids.New()}
	for _, tc := range []struct {
		installer        Party
		local, partnered bool
	}{
		{seller, true, false},
		{partner, false, true},
		{Party{Workspace: seller.Workspace, LegalProof: partner.LegalProof}, false, false},
		{Party{Workspace: partner.Workspace, LegalProof: seller.LegalProof}, false, false},
	} {
		if seller.CompatibleInstaller(tc.installer, false) != tc.local || seller.CompatibleInstaller(tc.installer, true) != tc.partnered {
			t.Fatalf("unexpected installer eligibility %+v", tc.installer)
		}
	}
}

func TestPackageFulfilment(t *testing.T) {
	equipment := ids.New()
	var invalid ids.ID
	for _, tc := range []struct {
		quantity, unit string
		maintenance    bool
		asset          *ids.ID
		dependency     string
	}{
		{"2", "PIECE", false, nil, "COLLECT_BEFORE_INSTALL"},
		{"2", "PIECE", true, nil, "COLLECT_BEFORE_MAINTENANCE"},
		{"1", "PIECE", false, &equipment, "OPERATOR_BEFORE_HIRE"},
		{"1", "PIECE", true, &equipment, ""},
		{"1", "PIECE", false, &invalid, ""},
		{"2", "PIECE", false, &equipment, ""},
		{"1", "KG", false, &equipment, ""},
	} {
		plan, ok := Plan(domainkit.CommerceLine{Quantity: tc.quantity, Unit: tc.unit}, tc.maintenance, tc.asset)
		if ok != (tc.dependency != "") || plan.Dependency != tc.dependency {
			t.Fatalf("%+v yielded %+v, %v", tc, plan, ok)
		}
		if ok && tc.asset != nil {
			if plan.Equipment == nil || plan.Equipment.Equipment != equipment {
				t.Fatal("package lost the chosen equipment")
			}
		} else if plan.Equipment != nil {
			t.Fatal("unexpected hire offer")
		}
	}
}
