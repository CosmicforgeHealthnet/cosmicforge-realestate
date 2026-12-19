package usecases

import (
	"encoding/json"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/catalogue"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

func TestTradePublicationAndRecurrence(t *testing.T) {
	seed, err := catalogue.Open()
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	cert, err := json.Marshal([]ids.ID{ids.New()})
	if err != nil {
		t.Fatal(err)
	}
	for _, leaf := range seed.Nodes {
		if leaf.Level != "SERVICE_TYPE" {
			continue
		}
		count++
		policy := domainkit.ProviderPolicy{TypeID: leaf.ID, Role: Role, SchemaVersion: 1, Regions: []string{"NG-LA"}, Modes: []string{"BOOKING", "RECURRING"}, RequiredProofs: []string{"LEGAL", "CATEGORY", "CERTIFICATION", "SAFETY"}, RiskTier: "RESTRICTED"}
		o := offering{}
		o.Type, o.Schema, o.Areas, o.Mode = leaf.ID, 1, []string{"NG-LA"}, "BOOKING"
		o.Attributes = map[string]json.RawMessage{"recurring_available": json.RawMessage("true"), "qualification_refs": cert}
		o.Safety = []ids.ID{ids.New()}
		if err := validateListingRestrictions(policy); err != nil || !servicePolicyAllows(o, policy) {
			t.Fatal(leaf.Key, err)
		}
		wrong := policy
		wrong.Regions = []string{"NG-RI"}
		if servicePolicyAllows(o, wrong) {
			t.Fatal("region", leaf.Key)
		}
		wrong = policy
		wrong.SchemaVersion++
		if servicePolicyAllows(o, wrong) {
			t.Fatal("schema", leaf.Key)
		}
		wrong = policy
		wrong.TypeID = ids.New()
		if servicePolicyAllows(o, wrong) {
			t.Fatal("trade", leaf.Key)
		}
		wrong = policy
		wrong.Modes = []string{"BOOKING"}
		if servicePolicyAllows(o, wrong) {
			t.Fatal("one-time permission enabled recurring work", leaf.Key)
		}
		o.Attributes["recurring_available"] = json.RawMessage("false")
		if !servicePolicyAllows(o, wrong) {
			t.Fatal("one-time service unavailable", leaf.Key)
		}
		o.Mode = "RECURRING"
		if servicePolicyAllows(o, policy) {
			t.Fatal("missing provider opt-in", leaf.Key)
		}
		o.Attributes["recurring_available"] = json.RawMessage("true")
		if !servicePolicyAllows(o, policy) {
			t.Fatal("approved recurring work denied", leaf.Key)
		}
		for _, v := range []string{"[]", "[null]", "null", "[1]"} {
			o.Attributes["qualification_refs"] = json.RawMessage(v)
			if servicePolicyAllows(o, policy) {
				t.Fatal("missing trade credential", leaf.Key)
			}
		}
		o.Attributes["qualification_refs"] = cert
		o.Safety = nil
		if servicePolicyAllows(o, policy) {
			t.Fatal("safety", leaf.Key)
		}
	}
	if count != 287 {
		t.Fatal("review changed service taxonomy", count)
	}
}
