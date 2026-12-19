package usecases

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"testing"
)

func TestDistinctProductConfigurations(t *testing.T) {
	a := domainkit.ProductOptions{Kind: "STANDARD", Colour: "Ivory", Size: "3 seat", Finish: "Cotton"}
	b := a
	b.Size = "2 seat"
	if optionCombination(a) == optionCombination(b) {
		t.Fatal("different sizes matched")
	}
	b = a
	b.Colour = "Blue"
	if optionCombination(a) == optionCombination(b) {
		t.Fatal("different colours matched")
	}
	b = a
	b.Size = "3    SEAT"
	b.GTIN = "4006381333931"
	if optionCombination(a) != optionCombination(b) {
		t.Fatal("duplicate sofa configuration")
	}
	a.Kind = "BUNDLE"
	a.Contents = []string{"Sofa", "Cushion", "Cushion"}
	b = a
	b.Contents = []string{"Cushion", "Cushion", "Sofa"}
	if optionCombination(a) != optionCombination(b) || a.Contents[0] != "Sofa" {
		t.Fatal("bundle order affected identity or stored options")
	}
	b.Contents = []string{"Cushion", "Sofa"}
	if optionCombination(a) == optionCombination(b) {
		t.Fatal("bundle quantity lost")
	}
}
