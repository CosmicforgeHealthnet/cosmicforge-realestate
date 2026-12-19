package usecases

import (
	"encoding/json"
	"slices"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/catalogue"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// Constrain the imported schema. A policy cannot add new fields or new
// sale units. Permission to sell used items always comes from Conditions.
func validateListingRestrictions(p domainkit.ProviderPolicy) error {
	if p.Role != vendorRole && slices.Contains(p.RequiredProofs, "INSPECTION") {
		return apperrors.InvalidRequest("Only product policies can require a condition inspection.")
	}
	safety := slices.Contains(p.RequiredProofs, "SAFETY")
	cert := slices.Contains(p.RequiredProofs, "CERTIFICATION")
	switch p.RiskTier {
	case "", "STANDARD":
	case "ELEVATED":
		if !safety && !cert {
			return apperrors.InvalidRequest("Choose a safety or certification requirement for elevated risk.")
		}
	case "RESTRICTED":
		if !safety || !cert {
			return apperrors.InvalidRequest("Restricted listings require both safety and certification evidence.")
		}
	default:
		return apperrors.InvalidRequest("Choose a supported risk tier.")
	}
	if !validLabels(p.Regions) || !validLabels(p.Grades) {
		return apperrors.InvalidRequest("Choose distinct regions and grade labels.")
	}
	for _, region := range p.Regions {
		if !regionRE.MatchString(region) {
			return apperrors.InvalidRequest("Use a supported region code.")
		}
	}
	if len(p.Units)+len(p.Grades) == 0 {
		return nil
	}
	if p.Role != vendorRole {
		return apperrors.InvalidRequest("Sale units and grades apply to products only.")
	}
	seed, err := catalogue.Open()
	if err != nil {
		return err
	}
	node, err := taxonomyNode(seed, p.TypeID.String(), p.Role)
	if err != nil {
		return err
	}
	var fields []catalogue.Attribute
	if err = json.Unmarshal(node.Attributes, &fields); err != nil {
		return err
	}
	units, grade := false, false
	for _, f := range fields {
		switch f.Key {
		case "unit_of_sale":
			units = f.Type == "enum" && policySelection(p.Units, f.Options)
		case "grade":
			grade = f.Type == "string" || f.Type == "enum" && policySelection(p.Grades, f.Options)
		}
	}
	if node.SchemaVersion != p.SchemaVersion || len(p.Units) > 0 && !units || len(p.Grades) > 0 && !grade {
		return apperrors.InvalidRequest("Use only sale units and grades supported by this product schema.")
	}
	return nil
}

func productRestrictions(p productView, rule domainkit.ProviderPolicy) error {
	if len(rule.Regions) > 0 && !slices.Contains(rule.Regions, p.Region) {
		return apperrors.Unprocessable("REGION_RESTRICTED", "This type cannot be published in the selected region.")
	}
	if err := productFieldRestrictions(p.Attributes, rule); err != nil {
		return err
	}
	return inspectionEvidence(p.Attributes, p.InspectionCertificate, &rule)
}

// The inspection file is one of the restricted certificates already
// checked for workspace, purpose, scan state and revocation. Including its
// ID in the draft pins the selection to the exact moderated revision.
func inspectionEvidence(attrs map[string]json.RawMessage, selected *ids.ID, policy *domainkit.ProviderPolicy) error {
	if selected != nil {
		var refs []ids.ID
		if selected.ValidateV7() != nil || json.Unmarshal(attrs["certification_refs"], &refs) != nil || !slices.Contains(refs, *selected) {
			return apperrors.Unprocessable("INSPECTION_MISMATCH", "Choose the inspection from this product's certification documents.")
		}
		return nil
	}
	if policy == nil {
		return nil
	}
	var condition string
	_ = json.Unmarshal(attrs["condition"], &condition)
	higherRisk := policy.RiskTier == "ELEVATED" || policy.RiskTier == "RESTRICTED"
	if slices.Contains(policy.RequiredProofs, "INSPECTION") || higherRisk && condition != "NEW" {
		return apperrors.Unprocessable("INSPECTION_REQUIRED", "Identify the condition inspection certificate for review.")
	}
	return nil
}

func productFieldRestrictions(attributes map[string]json.RawMessage, rule domainkit.ProviderPolicy) error {
	var condition, brand string
	if len(rule.Brands) > 0 && (json.Unmarshal(attributes["brand"], &brand) != nil || !slices.Contains(rule.Brands, brand)) {
		return apperrors.Unprocessable("BRAND_RESTRICTED", "Choose a permitted brand for this type.")
	}
	if json.Unmarshal(attributes["condition"], &condition) != nil || !slices.Contains(rule.Conditions, condition) {
		return apperrors.Unprocessable("PUBLICATION_RESTRICTED", "Check the permitted conditions for this type.")
	}
	for _, field := range []struct {
		key     string
		options []string
	}{{"unit_of_sale", rule.Units}, {"grade", rule.Grades}} {
		var value string
		if len(field.options) > 0 && (json.Unmarshal(attributes[field.key], &value) != nil || !slices.Contains(field.options, value)) {
			return apperrors.Unprocessable("PRODUCT_ATTRIBUTE_RESTRICTED", "Check the permitted "+field.key+" values for this product type.")
		}
	}
	return nil
}
