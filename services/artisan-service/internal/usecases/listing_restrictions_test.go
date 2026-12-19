package usecases

import (
	"encoding/json"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

func TestEffectiveProductRestrictions(t *testing.T) {
	rule := domainkit.ProviderPolicy{TypeID: ids.MustParse("0b274e69-abc0-55ce-bb9f-bb9fee0863bf"), Role: "VENDOR", SchemaVersion: 1, Conditions: []string{"NEW"}, Modes: []string{"READY_STOCK"}, Grades: []string{"42.5"}, Regions: []string{"NG-LA"}, Units: []string{"BAG"}, RiskTier: "ELEVATED", RequiredProofs: []string{"LEGAL", "CATEGORY", "CERTIFICATION"}}
	if err := validateListingRestrictions(rule); err != nil {
		t.Fatal(err)
	}
	doc, _ := json.Marshal([]ids.ID{ids.New()})
	p := productView{productDraft: productDraft{Type: rule.TypeID, SchemaVersion: 1, Region: "NG-LA", Modes: rule.Modes, MediaIDs: []ids.ID{ids.New()}, Description: "Sealed bags", Delivery: "Pickup", Returns: "Return unopened", Warranty: "Manufacturer coverage", Attributes: map[string]json.RawMessage{
		"grade": json.RawMessage(`"42.5"`), "unit_of_sale": json.RawMessage(`"BAG"`), "condition": json.RawMessage(`"NEW"`), "certification_refs": doc,
	}}}
	if err := publicationRequirements(p, rule); err != nil {
		t.Fatal(err)
	}
	for key, value := range map[string]string{"grade": `"32.5"`, "unit_of_sale": `"L"`, "condition": `"USED"`, "certification_refs": `[]`} {
		before := p.Attributes[key]
		p.Attributes[key] = json.RawMessage(value)
		if publicationRequirements(p, rule) == nil {
			t.Fatalf("published restricted %s", key)
		}
		p.Attributes[key] = before
	}
	p.Region = "NG-AB"
	if publicationRequirements(p, rule) == nil {
		t.Fatal("region restriction ignored")
	}
	rule.TypeID = ids.MustParse("52fd35f7-ad93-5892-a992-6ec6b196baa0")
	if validateListingRestrictions(rule) == nil {
		t.Fatal("attached cement grade filter to sofa")
	}
	rule.Role = Role
	if validateListingRestrictions(rule) == nil {
		t.Fatal("service policy accepted product fields")
	}
}

func TestConditionInspectionEvidence(t *testing.T) {
	cert, other := ids.New(), ids.New()
	refs, _ := json.Marshal([]ids.ID{cert})
	attrs := map[string]json.RawMessage{"certification_refs": refs}
	policy := domainkit.ProviderPolicy{Role: vendorRole, RequiredProofs: []string{"LEGAL", "CATEGORY", "SAFETY"}, RiskTier: "ELEVATED", Conditions: []string{"NEW", "USED", "REFURBISHED", "OPEN_BOX"}}
	for _, risk := range []string{"STANDARD", "ELEVATED", "RESTRICTED"} {
		policy.RiskTier = risk
		for _, condition := range policy.Conditions {
			attrs["condition"], _ = json.Marshal(condition)
			item := productView{productDraft: productDraft{Attributes: attrs}}
			if need := risk != "STANDARD" && condition != "NEW"; (productRestrictions(item, policy) != nil) != need {
				t.Fatalf("%s condition %s has wrong inspection rule", risk, condition)
			}
			item.InspectionCertificate = &other
			if productRestrictions(item, policy) == nil {
				t.Fatal("unrelated certificate accepted")
			}
			item.InspectionCertificate = &cert
			if e := productRestrictions(item, policy); e != nil {
				t.Fatal(e)
			}
		}
	}
	policy.RiskTier = "STANDARD"
	policy.RequiredProofs = append(policy.RequiredProofs, "INSPECTION")
	attrs["condition"] = json.RawMessage(`"NEW"`)
	if inspectionEvidence(attrs, nil, &policy) == nil || validateListingRestrictions(policy) != nil {
		t.Fatal("explicit inspection requirement ignored")
	}
	policy.Role = Role
	if validateListingRestrictions(policy) == nil {
		t.Fatal("service inspection permission")
	}
	delete(attrs, "certification_refs")
	if inspectionEvidence(attrs, &cert, nil) == nil {
		t.Fatal("inspection of a missing file")
	}
}
