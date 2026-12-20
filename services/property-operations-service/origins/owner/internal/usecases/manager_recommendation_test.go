package usecases

import (
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/schema"
)

// TestRecommendationResults: the delegated single-criterion recommendation
// (the PM registry and Business shape) becomes one valid screening result;
// an explicit results list is kept as sent.
func TestRecommendationResults(t *testing.T) {
	var in ScreeningInput
	recommendationResults(map[string]any{"criterion": "PETS_ALLOWED", "outcome": "MET", "note": "No pets declared"}, &in)
	if len(in.Results) != 1 || in.Results[0].Criterion != "PETS_ALLOWED" || in.Results[0].Outcome != "MET" || in.Results[0].Source != "OWNER_ASSESSED" ||
		in.Results[0].Note == nil || *in.Results[0].Note != "No pets declared" {
		t.Fatalf("single-criterion form: %+v", in.Results)
	}
	if err := schema.Validate(in); err != nil {
		t.Fatalf("mapped result must validate: %v", err)
	}

	var explicit ScreeningInput
	recommendationResults(map[string]any{"criterion": "PETS_ALLOWED", "outcome": "MET", "source": "EVIDENCE_REVIEWED"}, &explicit)
	if explicit.Results[0].Source != "EVIDENCE_REVIEWED" {
		t.Fatalf("explicit source: %+v", explicit.Results)
	}

	kept := ScreeningInput{}
	kept.Results = append(kept.Results, explicit.Results[0])
	recommendationResults(map[string]any{"criterion": "MAX_OCCUPANTS", "outcome": "NOT_MET"}, &kept)
	if len(kept.Results) != 1 || kept.Results[0].Criterion != "PETS_ALLOWED" {
		t.Fatalf("an explicit results list wins: %+v", kept.Results)
	}

	var bad ScreeningInput
	recommendationResults(map[string]any{"criterion": "FAVOURITE_COLOUR", "outcome": "MET"}, &bad)
	if schema.Validate(bad) == nil {
		t.Fatal("an unknown criterion must still be refused by validation")
	}

	var none ScreeningInput
	recommendationResults(map[string]any{"application_id": "x"}, &none)
	if len(none.Results) != 0 {
		t.Fatalf("nothing to map: %+v", none.Results)
	}
}
